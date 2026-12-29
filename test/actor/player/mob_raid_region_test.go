package player_test

import (
	"slices"
	"sync/atomic"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// firstWave is how many raiders the first wave has at the tests' difficulty.
const firstWave = 4

// fightingRaid starts a raid on the village the player is in and waits until its first wave
// of want raiders fights.
func (w *raidWorld) fightingRaid(t *testing.T, want int) {
	t.Helper()
	w.Run(func(r *world.Region) {
		w.startRaid(r)
	})
	w.waitVillage(t, func(r *world.Region) bool {
		l := w.villages.Raids()
		return len(l) == 1 && l[0].State == raid.Fight && l[0].Raiders == want && len(raiders(r)) == want
	})
}

// TestRaiderInOtherRegion has a raider get far away, into another region: it fights on, sounds
// the horn there, and its death there ends the wave and makes a hero.
func TestRaiderInOtherRegion(t *testing.T) {
	t.Parallel()
	var end *player.RaidEndEvent
	w := openRaid(t, func(s *player.Setup) {
		if err := player.OnRaidEnd(s, func(e *player.RaidEndEvent) { end = &player.RaidEndEvent{Raid: e.Raid, Heroes: slices.Clone(e.Heroes)} }, player.Normal); err != nil {
			t.Error(err)
		}
	})
	far := mcdb.ChunkPos{200, 0}
	ticket := w.Dim.KeepLoaded(world.Chunks(far), true)
	t.Cleanup(ticket.Release)
	w.fightingRaid(t, firstWave)
	var away *player.Mob
	w.Run(func(r *world.Region) {
		l := raiders(r)
		away = l[0]
		away.Teleport(mgl32.Vec3{float32(far[0])*16 + 8, away.Entity().Position()[1], 8})
		for _, m := range l[1:] {
			playertest.Mob(m).LeaveVillage(r, nil)
			m.Remove()
		}
	})
	regiontest.Wait(t, w.Dim, far, func(o *world.Region) bool { return away.Entity().Region() == o })
	w.waitVillage(t, func(r *world.Region) bool {
		if away.Entity().Region() == r {
			t.Error("one region has both")
		}
		return w.villages.Raids()[0].Raiders == 1
	})
	log := &regiontest.PacketLog{}
	v := w.Dim.AddViewer(log.Add, func() {})
	t.Cleanup(v.Close)
	v.Move(far, 2)
	regiontest.WaitZone(t, v)
	// The horn is waited for in the village's region; the raider's chunk is read in its own
	// region once the frozen world stands still.
	var horns []mcdb.ChunkPos
	w.waitVillage(t, func(*world.Region) bool {
		horns = horns[:0]
		for _, s := range regiontest.Sent[*packet.LevelSoundEvent](log) {
			if s.SoundType == "raid.horn" {
				horns = append(horns, world.ChunkPos(int32(s.Position[0]), int32(s.Position[2])))
			}
		}
		return len(horns) > 0
	})
	regiontest.Run(w.Dim, far, func(*world.Region) {
		if !slices.Contains(horns, away.Entity().Chunk()) {
			t.Errorf("horn heard in %v, raider in %v", horns, away.Entity().Chunk())
		}
	})
	regiontest.Run(w.Dim, far, func(*world.Region) {
		away.TakeDamage(1000, player.DamageSource{Cause: player.DamageEntityAttack, Attacker: w.Player})
		if !playertest.Mob(away).Brain.Dead() {
			t.Error("not killed")
		}
	})
	w.waitVillage(t, func(*world.Region) bool {
		l := w.villages.Raids()
		return len(l) == 1 && l[0].Wave == 1
	})
	w.Run(func(*world.Region) { w.HostIn.Difficulty(player.DifficultyPeaceful) })
	w.waitVillage(t, func(*world.Region) bool { return w.villages.Raids() == nil })
	w.Run(func(*world.Region) {
		if end == nil || !slices.Equal(end.Heroes, []int64{*w.In.UniqueID}) {
			t.Errorf("ended as %+v", end)
		}
	})
}

// TestRaidOutlivesUnloading unloads the chunks the raiders are in during a wave: they are still
// awaited, and come back as the raiders they were.
func TestRaidOutlivesUnloading(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	w.Dim.SetEntityLoader(w.HostIn.LoadEntity)
	w.fightingRaid(t, firstWave)
	// Out of the chunks kept loaded around the village's own.
	at := mgl32.Vec3{raidWorldReach - 8, 0, 8}
	chunk := world.ChunkPos(int32(at[0]), int32(at[2]))
	ids := map[int64]bool{}
	w.Wait(t, func(r *world.Region) bool {
		there := true
		for _, m := range raiders(r) {
			ids[m.Entity().UniqueID()] = true
			if m.Entity().Chunk() != chunk {
				there = false
				m.Teleport(mgl32.Vec3{at[0], m.Entity().Position()[1], at[2]})
			}
		}
		if there {
			w.held.Release() // in the same tick, before one walks to the village
		}
		return there
	})
	w.waitVillage(t, func(r *world.Region) bool { return len(raiders(r)) == 0 })
	var ticks atomic.Int32
	w.waitVillage(t, func(*world.Region) bool {
		if l := w.villages.Raids(); len(l) != 1 || l[0].State != raid.Fight || l[0].Raiders != len(ids) {
			t.Fatalf("with the raiders unloaded: %+v", l)
		}
		return ticks.Add(1) > 100
	})
	again := w.Dim.KeepLoaded(world.Radius(8, 8, raidWorldReach), true)
	t.Cleanup(again.Release)
	w.waitVillage(t, func(r *world.Region) bool { return len(raiders(r)) == len(ids) })
	w.Run(func(r *world.Region) {
		for _, m := range raiders(r) {
			if !ids[m.Entity().UniqueID()] {
				t.Error("a raider came back as another")
			}
			m.TakeDamage(1000, player.DamageSource{Cause: player.DamageEntityAttack, Attacker: w.Player})
		}
	})
	w.waitVillage(t, func(*world.Region) bool {
		l := w.villages.Raids()
		return len(l) == 1 && l[0].Wave == 1 && l[0].State != raid.Fight
	})
}
