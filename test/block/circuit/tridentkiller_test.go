package circuit_test

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// tridentKiller is one trident killer with the creepers in it.
type tridentKiller struct {
	// at is its lowest corner.
	at cube.Pos
	// spawnAfter is how many ticks after it is built its creepers come.
	spawnAfter int64
	// count is how many creepers come at once.
	count int
	// trident is its trident, once seen, and moved whether a piston moved it.
	trident *world.Entity
	moved   bool
	mobs    []*player.Mob
	health  []float32
	// hits are the ticks since it was built in which a creeper lost health.
	hits []int64
}

// runTridentKillers builds killers and runs them till every creeper is dead, looking in every
// tick, for limit ticks at most.
func runTridentKillers(t *testing.T, killers []*tridentKiller, limit int64) {
	t.Helper()
	raw, err := os.ReadFile("testdata/trident_killer.mcstructure")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := mcdb.DecodeStructureTemplate(raw)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(48, 48, 64), true)
	defer ticket.Release()
	servertest.WaitFor(t, "chunks", func() (ok bool) {
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) { ok = servertest.SquareLoaded(r, 6) })
		return ok
	})
	var built int64
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
		if built == 0 {
			built = r.CurrentTick()
			for _, k := range killers {
				s.Host().LoadStructureAt(r, tpl, k.at, player.StructureLoad{IncludeEntities: true, IncludeBlocks: true, Integrity: 100})
			}
			return false
		}
		age, alive := r.CurrentTick()-built, false
		for _, k := range killers {
			alive = k.look(t, s.Host(), r, age) || alive
		}
		if alive && age >= limit {
			for _, k := range killers {
				t.Logf("killer at %v, creepers after %d ticks: health %v, hits %v", k.at, k.spawnAfter, k.health, k.hits)
			}
			t.Fatalf("creepers alive after %d ticks", age)
		}
		return !alive
	})
	for _, k := range killers {
		if !k.moved {
			t.Errorf("the pistons at %v never moved the trident", k.at)
		}
	}
}

// look is one tick's look at the killer, age ticks after it was built. It reports whether
// creepers are still to come or to die.
func (k *tridentKiller) look(t *testing.T, host *player.Host, r *world.Region, age int64) bool {
	middle := mgl32.Vec3{float32(k.at[0]) + 2, float32(k.at[1]) + 1, float32(k.at[2]) + 2}
	if k.trident == nil {
		for _, e := range r.AppendEntities(nil) {
			if _, ok := e.Owner().(*player.Projectile); ok && e.Position().Sub(middle).Len() < 2 {
				k.trident = e
			}
		}
	} else if k.trident.Position().Sub(middle.Add(mgl32.Vec3{0.125, 0, -0.125})).Len() > 0.1 {
		k.moved = true
	}
	if age < k.spawnAfter {
		return true
	}
	for len(k.mobs) < k.count {
		cr, _ := host.SpawnMob(r.Dimension(), entityname.Creeper, middle, 0)
		// BDS builds a mob's components as it is made: its health is its own at once.
		if h := cr.Health(); h != 20 {
			t.Errorf("new creeper's health %v, want 20", h)
		}
		k.mobs, k.health = append(k.mobs, cr), append(k.health, 20)
	}
	alive := false
	for n, cr := range k.mobs {
		if h := cr.Health(); h < k.health[n] {
			k.health[n], k.hits = h, append(k.hits, age)
		}
		alive = alive || k.health[n] > 0
	}
	return alive
}

// TestTridentKiller loads a player-built trident killer, exported from BDS 1.26.70 (a
// compressed .mcstructure): an observer clock drives four pistons around a 2x2 chamber with
// a trident lying on its floor. As on BDS, the arms push the trident about the floor, and
// each piston that starts to retract knocks it loose for a tick, so it hits a creeper in
// the chamber for 8 at a time. On BDS a creeper died after three hits, within 200 ticks in
// each of 136 killers, whatever tick of the clock it came in: the arms squeeze it, but never
// out through the wall.
func TestTridentKiller(t *testing.T) {
	killers := make([]*tridentKiller, 25)
	for n := range killers {
		killers[n] = &tridentKiller{at: cube.Pos{16*(n%5) + 8, 100, 16*(n/5) + 8}, spawnAfter: 20 + int64(n), count: 1}
	}
	runTridentKillers(t, killers, 400)
	for _, k := range killers {
		if len(k.hits) != 3 {
			t.Errorf("creeper that came after %d ticks died after %d hits, want three of 8", k.spawnAfter, len(k.hits))
		}
	}
}

// TestTridentKillerManyMobs has four creepers in one trident killer. The trident hits one entity
// in a flight, but every tick a piston knocks it loose is a new flight: on BDS 1.26.70 the twelve
// hits came one or two pulses of the clock (8 ticks) apart, the last 88 ticks after the first.
func TestTridentKillerManyMobs(t *testing.T) {
	k := &tridentKiller{at: cube.Pos{24, 100, 24}, spawnAfter: 20, count: 4}
	runTridentKillers(t, []*tridentKiller{k}, 400)
	if len(k.hits) != 12 {
		t.Fatalf("hits %v, want three of 8 on each of four", k.hits)
	}
	if took := k.hits[11] - k.hits[0]; took > 120 {
		t.Errorf("the hits took %d ticks, want about 88: %v", took, k.hits)
	}
}
