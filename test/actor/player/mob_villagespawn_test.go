package player_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// ironFarm is a village built as an iron farm: a floor golems can spawn on, a hall of clerics
// under it and beds all round.
type ironFarm struct {
	*playertest.World
}

// The farm's middle, floor and time of day, in which villagers work.
const (
	farmX, farmY, farmZ = 8, 100, 8
	farmTime            = 2000
)

// farmBed is a bed's foot from the farm's middle, and where its head lies from there.
type farmBed struct {
	x, z, outX, outZ int
	facing           int32
}

// farmBeds are the 20 beds, all round the floor and close enough to each other for one village, the
// farthest out first.
func farmBeds() (l []farmBed) {
	for side := -1; side <= 1; side += 2 {
		for a := -5; a <= 5; a += 2 {
			l = append(l, farmBed{x: 16 * side, z: a, outX: side, facing: int32(2 + side)})
		}
		for a := -6; a <= 6; a += 4 {
			l = append(l, farmBed{x: a, z: 13 * side, outZ: side, facing: int32(1 - side)})
		}
	}
	slices.SortStableFunc(l, func(a, b farmBed) int { return b.out() - a.out() })
	return l
}

// out is how far out the bed is.
func (b farmBed) out() int { return max(b.x, -b.x) + max(b.z, -b.z) }

// openFarm builds a farm with so many beds, villagers and tables.
func openFarm(t *testing.T, beds, villagers, tables int) *ironFarm {
	t.Helper()
	w := &ironFarm{World: playertest.Open(t, player.Start{Owned: true})}
	held := w.Dim.KeepLoaded(world.Radius(farmX, farmZ, 64), true)
	t.Cleanup(held.Release)
	w.Freeze()
	w.HostIn.SetUpMobs()
	w.StartGlobal(t)
	*w.In.Flush = func() {}
	*w.HostIn.Overworld = w.Dim
	w.HostIn.Rules().DoMobSpawning = true
	w.Host.SetClock(daytime.NewClock(func() int64 { return 0 }, farmTime, false))
	w.Wait(t, func(r *world.Region) bool {
		for c := range world.Radius(farmX, farmZ, 40) {
			if _, ok := r.Block(cube.Pos{int(c[0]) * 16, 0, int(c[1]) * 16}, 0); !ok {
				return false
			}
		}
		return true
	})
	var homes []mgl32.Vec3
	w.Run(func(r *world.Region) {
		set := func(x, y, z int, name string, states map[string]any) {
			w.Set(t, r, cube.Pos{farmX + x, farmY + y, farmZ + z}, name, states)
		}
		for x := -20; x <= 20; x++ {
			for z := -16; z <= 16; z++ {
				set(x, -2, z, blockname.Stone, nil)
				set(x, -1, z, blockname.Stone, nil)
			}
		}
		// One hall for all villagers under the floor, tables along its walls.
		const wall, deep = 7, 3
		for x := -wall - 1; x <= wall+1; x++ {
			for z := -wall - 1; z <= wall+1; z++ {
				set(x, -deep-1, z, blockname.Stone, nil)
				name := blockname.Stone
				if max(x, -x, z, -z) <= wall {
					name = blockname.Air
				}
				for y := -deep; y < -1; y++ {
					set(x, y, z, name, nil)
				}
			}
		}
		n := 0
		for side := -wall; side <= wall; side += 2 * wall {
			for a := -6; a <= 6; a += 3 {
				for _, at := range [...][2]int{{side, a}, {a, side}} {
					if n < tables {
						set(at[0], -deep, at[1], blockname.BrewingStand, nil)
					}
					if n < villagers {
						homes = append(homes, mgl32.Vec3{farmX + float32(at[0])*0.7 + 0.5, farmY - deep, farmZ + float32(at[1])*0.7 + 0.5})
					}
					n++
				}
			}
		}
		for i, b := range farmBeds() {
			for part := 0; part < 2 && i < beds; part++ {
				set(b.x+b.outX*part, 0, b.z+b.outZ*part, blockname.Bed, map[string]any{statename.Direction: b.facing, statename.HeadPieceBit: byte(part), statename.OccupiedBit: byte(0)})
			}
		}
		if !w.In.Place(mgl32.Vec3{farmX, farmY, farmZ}) {
			t.Error("player not placed")
		}
		w.In.PublishState()
	})
	w.Run(func(r *world.Region) { w.HostIn.Villages(r).SetRoll(certain) })
	for _, at := range homes {
		if _, ok := w.Host.SpawnMobEvent(w.Dim, entityname.VillagerV2, at, 0, "minecraft:spawn_cleric"); !ok {
			t.Fatal("no villager")
		}
	}
	return w
}

// run ticks the farm and its village n times and gives each new golem to came.
func (w *ironFarm) run(t *testing.T, n int, came func(r *world.Region, tick int, golem *player.Mob)) {
	t.Helper()
	seen, tick := map[*player.Mob]bool{}, 0
	regiontest.Ticks(t, w.Dim, mcdb.ChunkPos{}, n, func(r *world.Region) {
		tick++
		for c := range world.Radius(farmX, farmZ, 32) {
			w.HostIn.TickVillages(r, c)
		}
		for _, g := range mobsOf(r, entityname.IronGolem) {
			if !seen[g] {
				seen[g] = true
				came(r, tick, g)
			}
		}
	})
}

// certain is a roll that always takes a one in many chance, so a golem comes in the first tick it may;
// where it comes stays chance.
func certain(n int32) int32 {
	if n > longOdds {
		return 0
	}
	return rand.Int32N(max(n, 1)) //nolint:gosec // a test's place
}

// never is a roll that takes no one in many chance.
func never(n int32) int32 {
	if n > longOdds {
		return n - 1
	}
	return certain(n)
}

// The farm's times, in ticks. By farmBusy every villager of a full farm has its bed and has worked, and
// farmRest is long for a roll that always hits. longOdds are the odds from which a roll is certain.
const (
	farmBusy = 600
	farmRest = 200
	longOdds = 100
)

// TestIronFarm checks a village with enough beds and workers gets iron golems of its own, near the
// middle of its box, up to one for every ten villagers, and another once one is gone.
func TestIronFarm(t *testing.T) {
	t.Parallel()
	w := openFarm(t, 20, 20, 20)
	const reach, limit = 8, 20 / 10
	golems := map[*player.Mob]bool{}
	var last *player.Mob
	came := func(r *world.Region, _ int, g *player.Mob) {
		if golems[g] { // it came in an earlier run and walked off since
			return
		}
		golems[g], last = true, g
		v, ok := w.HostIn.Villages(r).NearestView(behavior.Vec3{X: farmX, Y: farmY, Z: farmZ}, -1)
		if !ok {
			t.Fatal("no village")
		}
		b, p := v.Bounds(), g.Entity().Position()
		if dx, dz := p[0]-(b.Min.X+b.Max.X)/2, p[2]-(b.Min.Z+b.Max.Z)/2; max(dx, -dx, dz, -dz) > reach+1 {
			t.Errorf("golem %.1f %.1f from the middle", dx, dz)
		}
		if wide, high := b.Max.X-b.Min.X, b.Max.Y-b.Min.Y; wide < 64 || high < 24 {
			t.Errorf("village box %.0f wide and %.0f high", wide, high)
		}
		if !playertest.Mob(g).Brain.IsDweller() {
			t.Error("golem of no village")
		}
	}
	// The box moves while beds are claimed, so the first golem waits until all are.
	roll := func(rnd func(n int32) int32) {
		w.Run(func(r *world.Region) { w.HostIn.Villages(r).SetRoll(rnd) })
	}
	roll(never)
	w.run(t, farmBusy, came)
	if len(golems) != 0 {
		t.Fatalf("%d golems without luck", len(golems))
	}
	roll(certain)
	w.run(t, farmRest, came)
	if len(golems) != limit {
		t.Fatalf("%d golems, want %d", len(golems), limit)
	}
	w.Run(func(*world.Region) { playertest.Mob(last).Brain.Remove() })
	w.run(t, farmRest, came)
	if len(golems) != limit+1 {
		t.Errorf("%d golems after one was gone, want %d", len(golems), limit+1)
	}
}

// TestIronFarmNeeds checks no golem comes with a bed or a worker too few, or with nobody near, as
// measured on BDS. The farms run one at a time: each is much work for a small machine.
func TestIronFarmNeeds(t *testing.T) {
	t.Parallel()
	for _, one := range []struct {
		what         string
		beds, tables int
		away         bool
	}{
		{"19 beds", 19, 20, false},
		{"14 of 20 work", 20, 14, false},
		{"nobody near", 20, 20, true},
	} {
		t.Run(one.what, func(t *testing.T) {
			w := openFarm(t, one.beds, 20, one.tables)
			if one.away {
				w.HostIn.SetOnline()
			}
			w.run(t, farmBusy, func(*world.Region, int, *player.Mob) { t.Error("a golem came") })
		})
	}
}

// TestVillageFooting checks the blocks a village's mobs come on against those they came on on BDS.
func TestVillageFooting(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Owned: true})
	w.HostIn.SetUpMobs()
	half := func(v string) map[string]any { return map[string]any{statename.VerticalHalf: v} }
	w.Run(func(r *world.Region) {
		at := cube.Pos{farmX, farmY, farmZ}
		for _, one := range []struct {
			below, in string
			states    map[string]any
			ok        bool
		}{
			{below: blockname.Stone, ok: true},
			{below: blockname.NormalStoneSlab, states: half(statename.ValueTop), ok: true},
			{below: blockname.NormalStoneSlab, states: half(statename.ValueBottom)},
			{below: blockname.Trapdoor, states: map[string]any{statename.UpsideDownBit: byte(1)}, ok: true},
			{below: blockname.Farmland},
			{below: blockname.Glass},
			{below: blockname.OakLeaves},
			{below: blockname.Stone, in: blockname.Water, ok: true},
			{below: blockname.Stone, in: blockname.WhiteCarpet},
			{below: blockname.Stone, in: blockname.SnowLayer},
			{below: blockname.GrassBlock, in: blockname.ShortGrass},
		} {
			w.Set(t, r, at.Side(cube.FaceDown), one.below, one.states)
			in := blockname.Air
			if one.in != "" {
				in = one.in
			}
			w.Set(t, r, at, in, nil)
			if got := w.HostIn.VillageEnv().Footing(r, at); got != one.ok {
				t.Errorf("%s %v with %q on it: %v", one.below, one.states, one.in, got)
			}
		}
	})
}
