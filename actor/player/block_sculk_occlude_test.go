package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestWoolHidesVibrations checks what BDS 1.26.70 was measured to do with a block broken four
// blocks from a sculk sensor: which blocks make no vibration when they break, and which ones
// halfway hide a stone's from a sensor at the same height and from one below.
func TestWoolHidesVibrations(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	freeze(d)
	blocks := p.s.reg.Blocks
	top := map[string]any{statename.VerticalHalf: statename.ValueTop}
	for _, c := range []struct {
		block                string
		states               map[string]any
		silent, level, above bool
	}{
		{blockname.Stone, nil, false, false, false},
		{blockname.WhiteWool, nil, true, true, true},
		{blockname.WhiteWoolSlab, nil, true, false, true},
		{blockname.WhiteWoolSlab, top, true, false, true},
		{blockname.WhiteWoolDoubleSlab, nil, true, true, true},
		{blockname.WhiteWoolStairs, nil, true, true, true},
		{blockname.WhiteCarpet, nil, true, false, false},
		{blockname.MossCarpet, nil, false, false, false},
	} {
		id, ok := blocks.Block(c.block)
		if c.states != nil {
			id, ok = blocks.StateID(c.block, c.states)
		}
		if !ok {
			t.Fatalf("no block %s %v", c.block, c.states)
		}
		if got := p.s.dampsVibrations(id); got != c.silent {
			t.Errorf("%s breaks silently: %v, want %v", c.block, got, c.silent)
		}
		onRegion(d, func(r *world.Region) {
			sensor := cube.Pos{8, y + 3, 8}
			r.SetBlock(cube.Pos{6, y + 3, 8}, 0, id)
			r.SetBlock(cube.Pos{8, y + 5, 8}, 0, id)
			if got := p.s.vibrationOccluded(r, cube.Pos{4, y + 3, 8}, sensor); got != c.level {
				t.Errorf("%s %v hides a vibration level with the sensor: %v, want %v", c.block, c.states, got, c.level)
			}
			if got := p.s.vibrationOccluded(r, cube.Pos{8, y + 7, 8}, sensor); got != c.above {
				t.Errorf("%s %v hides a vibration above the sensor: %v, want %v", c.block, c.states, got, c.above)
			}
		})
	}
}
