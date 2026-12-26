package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// machineWorld is an apiWorld where blocks make their block entities.
func machineWorld(t testing.TB) (*Player, *world.Dimension) {
	t.Helper()
	return machineWorldOf(t, func(*Setup) {})
}

// machineWorldOf is machineWorld with the listeners register adds.
func machineWorldOf(t testing.TB, register func(*Setup)) (*Player, *world.Dimension) {
	t.Helper()
	return startWorld(t, Start{Register: register, Machines: true})
}

// onRegion runs fn on the region owning chunk 0,0 and waits for it.
func onRegion(d *world.Dimension, fn func(r *world.Region)) {
	regiontest.Run(d, mcdb.ChunkPos{}, fn)
}

// freeze stops the world's ticks but for those a wait runs, so a test does its next step at the
// same tick however late the machine gives it its turn. Freeze before what must not go on
// unseen: a mob that walks off or burns in the sun, a shot in flight, an item on its way.
func freeze(d *world.Dimension) { d.Scheduler().Freeze() }

// waitRegion runs cond on the region owning chunk 0,0 in every one of its ticks until it holds,
// with the world sprinting (regiontest.Wait). cond may end the test (Fatal).
func waitRegion(t testing.TB, d *world.Dimension, cond func(r *world.Region) bool) {
	t.Helper()
	regiontest.Wait(t, d, mcdb.ChunkPos{}, cond)
}

// waitPlayer waits until p is in the region owning chunk 0,0, where onRegion runs. A player starts in
// a region of its own, which merges with that one a moment later: until then both tick at once.
func waitPlayer(t *testing.T, d *world.Dimension, p *Player) {
	t.Helper()
	waitRegion(t, d, func(r *world.Region) bool { return p.entity.Region() == r })
}

// waitTicks waits until the region has ticked n more times.
func waitTicks(t *testing.T, d *world.Dimension, n uint64) {
	t.Helper()
	regiontest.WaitTicks(t, d, mcdb.ChunkPos{}, n)
}

// waitZone waits until the zone of v is loaded: an entity put in a chunk nothing holds yet goes
// with it as it unloads.
func waitZone(t *testing.T, v *world.Viewer) {
	t.Helper()
	regiontest.WaitZone(t, v)
}

// setNamed places the block with these states.
func setNamed(t testing.TB, p *Player, r *world.Region, pos cube.Pos, name string, states map[string]any) {
	t.Helper()
	regiontest.SetNamed(t, p.s.reg.Blocks, r, pos, name, states)
}

func TestHopperDoesNotCollectThroughContainer(t *testing.T) {
	if !containerBlock("minecraft:trapped_chest") || !containerBlock("minecraft:red_shulker_box") || !containerBlock("minecraft:oxidized_copper_chest") {
		t.Error("a container was not seen as one")
	}
	if containerBlock("minecraft:stone") || containerBlock("minecraft:crafting_table") {
		t.Error("a plain block was seen as a container")
	}
}

// TestEntityBoxFollowsPose checks that plates and pistons see a player in its pose: a swimming player lies under what
// passes over it, a sneaking one is lower than one standing, and all touch the floor they are on.
func TestEntityBoxFollowsPose(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	freeze(d)
	runIn(t, d, func(*world.Region) {
		p.entity = d.NewEntity(world.EntityConfig{UniqueID: 1 << 30, RuntimeID: 1 << 30, Pos: positionIn(cube.Pos{10, y, 10}), Owner: p})
		for flags, height := range map[uint8]float32{0: playerHeight, 1 << MoveSneaking: sneakHeight, 1 << MoveSwimming: lowHeight} {
			p.move.flags = flags
			for name, box := range map[string]func(*world.Entity) (lo, hi mgl32.Vec3, mob, ok bool){"plate": p.s.PlateBox, "piston": p.s.PistonBox} {
				lo, hi, _, ok := box(p.entity)
				if !ok || mgl32.Abs(lo[1]-float32(y)) > 1e-4 || mgl32.Abs(hi[1]-lo[1]-height) > 1e-4 {
					t.Errorf("%s, flags %b: %v to %v, want %v high", name, flags, lo, hi, height)
				}
			}
		}
	})
}
