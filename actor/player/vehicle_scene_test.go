package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
)

// cartWorld is a world with a straight run of rails along z at x=10, on the ground, out of reach of the
// test's player (regiontest.LayLine), and the rails' height.
func cartWorld(t testing.TB, name string, states map[string]any) (*Player, *world.Dimension, int) {
	t.Helper()
	p, d := machineWorld(t)
	p.s.ruleSet.Load().TNTExplodes = true
	return p, d, regiontest.LayLine(t, d, p.s.reg.Blocks, name, states)
}

// railStates is a rail along z.
func railStates(dir int32) map[string]any {
	return map[string]any{statename.RailDirection: dir}
}

// poolWorld is a world with a pool of still water (regiontest.DigPool), and the height of its floor.
func poolWorld(t testing.TB) (*Player, *world.Dimension, int) {
	t.Helper()
	p, d := machineWorld(t)
	return p, d, regiontest.DigPool(t, d, p.s.reg.Blocks)
}

// loadSavedBoat loads a boat from saved data, as a world or structure load brings it back (HostInside.LoadBoat).
func loadSavedBoat(t testing.TB, p *Player, d *world.Dimension, feet mgl32.Vec3, extra map[string]any) *Boat {
	t.Helper()
	var b *Boat
	onRegion(d, func(r *world.Region) { b = p.s.loadBoatForTest(r, feet, extra) })
	if b == nil {
		t.Fatal("boat not loaded")
	}
	return b
}
