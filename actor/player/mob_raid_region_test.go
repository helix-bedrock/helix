package player

import (
	"slices"
	"sync/atomic"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// firstWave is how many raiders the first wave has at the tests' difficulty.
const firstWave = 4

// fightingRaid starts a raid on the village the player is in and waits until its first wave
// of want raiders fights.
func fightingRaid(t *testing.T, p *Player, d *world.Dimension, mgr *village.Manager, want int) {
	t.Helper()
	onRegion(d, func(r *world.Region) {
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		mgr.StartRaid(r, v.Bounds().Min)
	})
	waitVillage(t, p, d, func(r *world.Region) bool {
		l := mgr.Raids()
		return len(l) == 1 && l[0].State == raid.Fight && l[0].Raiders == want && len(raiders(r)) == want
	})
}

// TestRaiderInOtherRegion has a raider get far away, into another region: it fights on, sounds
// the horn there, and its death there ends the wave and makes a hero.
func TestRaiderInOtherRegion(t *testing.T) {
	t.Parallel()
	var end *RaidEndEvent
	p, d, mgr := raidWorld(t, func(s *Setup) {
		if err := OnRaidEnd(s, func(e *RaidEndEvent) { end = &RaidEndEvent{Raid: e.Raid, Heroes: slices.Clone(e.Heroes)} }, Normal); err != nil {
			t.Error(err)
		}
	})
	far := mcdb.ChunkPos{200, 0}
	ticket := d.KeepLoaded(world.Chunks(far), true)
	t.Cleanup(ticket.Release)
	fightingRaid(t, p, d, mgr, firstWave)
	var away *Mob
	onRegion(d, func(r *world.Region) {
		l := raiders(r)
		away = l[0]
		away.Teleport(mgl32.Vec3{float32(far[0])*16 + 8, away.entity.Position()[1], 8})
		for _, m := range l[1:] {
			m.leaveVillage(r, nil)
			m.remove(m.entity)
		}
	})
	regiontest.Wait(t, d, far, func(o *world.Region) bool { return away.entity.Region() == o })
	waitVillage(t, p, d, func(r *world.Region) bool {
		if away.entity.Region() == r {
			t.Error("one region has both")
		}
		return mgr.Raids()[0].Raiders == 1
	})
	log := &packetLog{}
	v := d.AddViewer(log.add, func() {})
	t.Cleanup(v.Close)
	v.Move(far, 2)
	waitZone(t, v)
	waitVillage(t, p, d, func(*world.Region) bool {
		for _, s := range log.soundsIn() {
			if s.SoundType == "raid.horn" && world.ChunkPos(int32(s.Position[0]), int32(s.Position[2])) == away.entity.Chunk() {
				return true
			}
		}
		return false
	})
	regiontest.Run(d, far, func(*world.Region) {
		away.hurt(1000, p, DamageEntityAttack)
		if !away.m.Dead() {
			t.Error("not killed")
		}
	})
	waitVillage(t, p, d, func(*world.Region) bool {
		l := mgr.Raids()
		return len(l) == 1 && l[0].Wave == 1
	})
	onRegion(d, func(*world.Region) { p.s.difficulty.Store(difficultyPeaceful) })
	waitVillage(t, p, d, func(*world.Region) bool { return mgr.Raids() == nil })
	onRegion(d, func(*world.Region) {
		if end == nil || !slices.Equal(end.Heroes, []int64{p.uniqueID}) {
			t.Errorf("ended as %+v", end)
		}
	})
}

// TestRaidOutlivesUnloading unloads the chunks the raiders are in during a wave: they are still
// awaited, and come back as the raiders they were.
func TestRaidOutlivesUnloading(t *testing.T) {
	t.Parallel()
	p, d, mgr, ticket := raidWorldHeld(t, func(*Setup) {})
	d.SetEntityLoader(p.s.loadEntity)
	fightingRaid(t, p, d, mgr, firstWave)
	// Out of the chunks kept loaded around the village's own.
	at := mgl32.Vec3{raidWorldReach - 8, 0, 8}
	chunk := world.ChunkPos(int32(at[0]), int32(at[2]))
	ids := map[int64]bool{}
	waitRegion(t, d, func(r *world.Region) bool {
		there := true
		for _, m := range raiders(r) {
			ids[m.entity.UniqueID()] = true
			if m.entity.Chunk() != chunk {
				there = false
				m.Teleport(mgl32.Vec3{at[0], m.entity.Position()[1], at[2]})
			}
		}
		if there {
			ticket.Release() // in the same tick, before one walks to the village
		}
		return there
	})
	waitVillage(t, p, d, func(r *world.Region) bool { return len(raiders(r)) == 0 })
	var ticks atomic.Int32
	waitVillage(t, p, d, func(*world.Region) bool {
		if l := mgr.Raids(); len(l) != 1 || l[0].State != raid.Fight || l[0].Raiders != len(ids) {
			t.Fatalf("with the raiders unloaded: %+v", l)
		}
		return ticks.Add(1) > 100
	})
	again := d.KeepLoaded(world.Radius(8, 8, raidWorldReach), true)
	t.Cleanup(again.Release)
	waitVillage(t, p, d, func(r *world.Region) bool { return len(raiders(r)) == len(ids) })
	onRegion(d, func(r *world.Region) {
		for _, m := range raiders(r) {
			if !ids[m.entity.UniqueID()] {
				t.Error("a raider came back as another")
			}
			m.hurt(1000, p, DamageEntityAttack)
		}
	})
	waitVillage(t, p, d, func(*world.Region) bool {
		l := mgr.Raids()
		return len(l) == 1 && l[0].Wave == 1 && l[0].State != raid.Fight
	})
}
