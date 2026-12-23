package farm_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/world/cube"
)

// TestCoveredGround checks what turns mycelium and nylium back, as measured on BDS under every block.
func TestCoveredGround(t *testing.T) {
	inWood(t, func(w wood) {
		pos := cube.Pos{8, 30, 8}
		for _, c := range []struct {
			ground, over string
			states       map[string]any
			want         string
		}{
			{blockname.Mycelium, blockname.Stone, nil, blockname.Dirt},
			{blockname.Mycelium, blockname.Glowstone, nil, blockname.Dirt},
			{blockname.Mycelium, blockname.BrownMushroomBlock, nil, blockname.Mycelium},
			{blockname.Mycelium, blockname.OakStairs, nil, blockname.Mycelium},
			{blockname.CrimsonNylium, blockname.Stone, nil, blockname.Netherrack},
			{blockname.WarpedNylium, blockname.OakStairs, nil, blockname.Netherrack},
			{blockname.WarpedNylium, blockname.OakStairs, map[string]any{statename.UpsideDownBit: uint8(1)}, blockname.WarpedNylium},
			{blockname.CrimsonNylium, blockname.StoneBrickSlab, nil, blockname.Netherrack},
			{blockname.CrimsonNylium, blockname.WhiteWool, nil, blockname.CrimsonNylium},
			{blockname.CrimsonNylium, blockname.Glass, nil, blockname.CrimsonNylium},
		} {
			regiontest.SetNamed(t, w.blocks, w.r, pos, c.ground, nil)
			regiontest.SetNamed(t, w.blocks, w.r, pos.Side(cube.FaceUp), c.over, c.states)
			if got := w.tick(pos); got != c.want {
				t.Errorf("%s under %s became %s, want %s", c.ground, c.over, got, c.want)
			}
		}
	})
}