package circuit_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestObserverClockThroughClockSlips runs the clocks of player-built trident killers, rings of
// four pistons and four observers that each watch the next piston, while the world's clock is
// set a tick back or ahead between the region's ticks, as a tick that starts late makes it look.
// No clock may stop: when a region gave a tick number twice it ran its circuits without its block
// ticks, and after a few of those a ring lost its pulse and stood still for good.
func TestObserverClockThroughClockSlips(t *testing.T) {
	t.Parallel()
	for name, slip := range map[string]int64{"none": 0, "back": -1, "ahead": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := openWorld(t)
			observer := func(face string) uint32 {
				return w.state(t, "minecraft:observer", map[string]any{"minecraft:facing_direction": face})
			}
			piston := func(face int32) uint32 {
				return w.state(t, "minecraft:piston", map[string]any{"facing_direction": face})
			}
			block := w.state(t, "minecraft:white_concrete", nil)
			ring := []struct {
				at    cube.Pos
				block uint32
			}{
				{cube.Pos{1, 0, 0}, piston(2)}, {cube.Pos{0, 0, 2}, piston(4)}, {cube.Pos{2, 0, 3}, piston(3)}, {cube.Pos{3, 0, 1}, piston(5)},
				{cube.Pos{2, 0, 0}, observer("west")}, {cube.Pos{0, 0, 1}, observer("south")}, {cube.Pos{1, 0, 3}, observer("east")}, {cube.Pos{3, 0, 2}, observer("north")},
				// The observers' pulses go through the corners.
				{cube.Pos{0, 0, 0}, block}, {cube.Pos{3, 0, 0}, block}, {cube.Pos{0, 0, 3}, block}, {cube.Pos{3, 0, 3}, block},
			}
			// Each ring starts a tick after the one before, so the slips hit every phase.
			const rings = 6
			var last [rings]uint32
			var still [rings]int
			rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a repeatable test
			for n := range 200 {
				var tick int64
				w.run(func(r *world.Region) {
					tick = r.CurrentTick()
					for i := range min(rings, n+1) {
						from := cube.Pos{2, surfaceY + 2*i, 6}
						if n == i {
							for _, b := range ring {
								r.SetBlock(from.Add(b.at), 0, b.block)
							}
							r.ScheduleTick(from.Add(ring[4].at), ring[4].block, 2, 0)
						}
						watched, _ := r.Block(from.Add(ring[4].at), 0)
						if still[i]++; watched != last[i] {
							last[i], still[i] = watched, 0
						}
					}
				})
				if longest := slices.Max(still[:]); longest > 40 {
					t.Fatalf("ring %d stood still from look %d on", slices.Index(still[:], longest), n-longest)
				}
				// Between two ticks, so the next one finds the number set here.
				time.Sleep(20 * time.Millisecond)
				next := tick + 1
				if rnd.IntN(10) < 3 {
					next += slip
				}
				w.d.Scheduler().SetCurrentTick(next)
			}
		})
	}
}
