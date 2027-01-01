package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// stepOrb ticks an orb on its own, without the region ticking it, and returns each position.
func stepOrb(o *XPOrb, n int) []mgl32.Vec3 {
	at := make([]mgl32.Vec3, 0, n)
	for range n {
		o.think(o.entity)
		o.tick(o.entity)
		at = append(at, o.entity.Position())
	}
	return at
}

// TestOrbFlowsOverButtonGap checks an orb in a water stream moves with the current as an item
// does and falls through the button gap at the end of the channel, as on BDS 1.26.70 (helix#84).
func TestOrbFlowsOverButtonGap(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	runIn(t, d, func(r *world.Region) {
		blocks := p.s.reg.Blocks
		water := func(depth int32) uint32 {
			id, ok := blocks.StateID(blockname.Water, map[string]any{statename.LiquidDepth: depth})
			if !ok {
				t.Fatalf("no water of depth %d", depth)
			}
			return id
		}
		const y, z = 0, 14
		for x := 8; x <= 12; x++ {
			setNamed(t, p, r, cube.Pos{x, y, z}, blockname.Stone, nil)
		}
		// The second-to-last floor cell is a button, which has no collision; water falls
		// through it in the liquid layer.
		gap := cube.Pos{13, y, z}
		setNamed(t, p, r, gap, blockname.StoneButton, nil)
		if !r.SetBlock(gap, 1, water(8)) {
			t.Fatal("could not put falling water in the gap")
		}
		// A source at x=8 flowing east to the gap.
		for i := range 5 {
			setNamed(t, p, r, cube.Pos{8 + i, y + 1, z}, blockname.Water, map[string]any{statename.LiquidDepth: int32(i)})
		}
		o := oneOrb(t, p, r, mgl32.Vec3{8.5, float32(y) + 1, 14.5})
		defer o.remove(o.entity)
		at := stepOrb(o, 80)
		if at[len(at)-1][1] > 0.5 {
			t.Errorf("orb ended at %v, still on top of the floor rather than through the button gap", at[len(at)-1])
		}
		if at[len(at)-1][0] < 12 {
			t.Errorf("orb ended at %v, did not move with the current to the gap", at[len(at)-1])
		}
	})
}

// TestOrbBubbleColumns checks bubble columns push an orb as they do an item: up in a soul sand
// column, down in a magma one, on BDS 1.26.70 (helix#84).
func TestOrbBubbleColumns(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	runIn(t, d, func(r *world.Region) {
		blocks := p.s.reg.Blocks
		water, _ := blocks.Block(blockname.Water)
		for _, c := range []struct {
			name string
			x    int
			down bool
		}{
			{"up", 8, false},
			{"down", 10, true},
			{"plain water", 12, false},
		} {
			x, z := c.x, 14
			setNamed(t, p, r, cube.Pos{x, -1, z}, blockname.Stone, nil)
			for y := 0; y <= 6; y++ {
				cell := cube.Pos{x, y, z}
				if c.name == "plain water" {
					r.SetBlock(cell, 0, water)
					continue
				}
				drag := uint8(0)
				if c.down {
					drag = 1
				}
				setNamed(t, p, r, cell, blockname.BubbleColumn, map[string]any{statename.DragDown: drag})
				r.SetBlock(cell, 1, water)
			}
			o := oneOrb(t, p, r, mgl32.Vec3{float32(x) + 0.5, 0, float32(z) + 0.5})
			at := stepOrb(o, 12)
			end := at[len(at)-1][1]
			switch c.name {
			case "up":
				if end < 2 {
					t.Errorf("up column: orb rose from 0 to %v in 12 ticks, want over 2", end)
				}
			case "down":
				if end > 0.05 {
					t.Errorf("down column: orb rose from 0 to %v in 12 ticks, want held down", end)
				}
			case "plain water":
				if end >= 2 {
					t.Errorf("plain water: orb rose from 0 to %v in 12 ticks without a column", end)
				}
			}
			o.remove(o.entity)
		}
	})
}
