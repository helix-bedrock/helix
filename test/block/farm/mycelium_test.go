package farm_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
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
			{blockname.CrimsonNylium, blockname.GrassPath, nil, blockname.Netherrack},
			{blockname.GrassBlock, blockname.GrassPath, nil, blockname.Dirt},
			{blockname.Mycelium, blockname.GrassPath, nil, blockname.Mycelium},
		} {
			regiontest.SetNamed(t, w.blocks, w.r, pos, c.ground, nil)
			regiontest.SetNamed(t, w.blocks, w.r, pos.Side(cube.FaceUp), c.over, c.states)
			if got := w.tick(pos); got != c.want {
				t.Errorf("%s under %s became %s, want %s", c.ground, c.over, got, c.want)
			}
		}
	})
}

// TestBuddingAmethystGrows checks that every side goes through the stages to a cluster that faces away,
// and that water a bud grows in stays.
func TestBuddingAmethystGrows(t *testing.T) {
	inWood(t, func(w wood) {
		pos := cube.Pos{8, 30, 8}
		regiontest.SetNamed(t, w.blocks, w.r, pos, blockname.BuddingAmethyst, nil)
		regiontest.SetNamed(t, w.blocks, w.r, pos.Side(cube.FaceUp), blockname.Water, nil)
		seen := map[string]bool{}
		for range 2000 {
			w.tick(pos)
			b, _ := w.r.Block(pos.Side(cube.FaceEast), 0)
			seen[w.blocks.Name(b)] = true
		}
		for face := cube.FaceDown; face <= cube.FaceEast; face++ {
			b, _ := w.r.Block(pos.Side(face), 0)
			if states := w.blocks.States(b); w.blocks.Name(b) != blockname.AmethystCluster || states[statename.BlockFace] != face.String() {
				t.Errorf("side %v is %s %v", face, w.blocks.Name(b), states)
			}
		}
		if len(seen) != 5 {
			t.Errorf("stages seen: %v", seen)
		}
		if b, _ := w.r.Block(pos.Side(cube.FaceUp), 1); w.blocks.Name(b) != blockname.Water {
			t.Errorf("the water went: %s", w.blocks.Name(b))
		}
	})
}

// TestMushroomsSpread checks that a mushroom spreads until 5 of its kind are near.
func TestMushroomsSpread(t *testing.T) {
	inWood(t, func(w wood) {
		mycelium, _ := w.blocks.Block(blockname.Mycelium)
		w.plants.SetSupport(func(block uint32, _ cube.Face) bool { return block == mycelium })
		count := func() (n int) {
			for x := range 16 {
				for z := range 16 {
					if b, _ := w.r.Block(cube.Pos{x, 31, z}, 0); w.blocks.Name(b) == blockname.RedMushroom {
						n++
					}
				}
			}
			return n
		}
		for x := range 16 {
			for z := range 16 {
				regiontest.SetNamed(t, w.blocks, w.r, cube.Pos{x, 30, z}, blockname.Mycelium, nil)
			}
		}
		pos := cube.Pos{8, 31, 8}
		regiontest.SetNamed(t, w.blocks, w.r, pos, blockname.RedMushroom, nil)
		for range 5000 {
			w.tick(pos)
		}
		if n := count(); n < 5 {
			t.Errorf("%d mushrooms, want at least 5", n)
		}
		before := count()
		near := 0
		for x := 4; x <= 12; x++ {
			for z := 4; z <= 12; z++ {
				if b, _ := w.r.Block(cube.Pos{x, 31, z}, 0); w.blocks.Name(b) == blockname.RedMushroom {
					near++
				}
			}
		}
		for range 5000 {
			w.tick(pos)
		}
		if near >= 5 && count() != before {
			t.Errorf("a crowded mushroom spread: %d to %d", before, count())
		}
	})
}

// TestMushroomFloors checks what a mushroom stands on, as measured on BDS in daylight, at night and in
// the dark alike: the light does not matter.
func TestMushroomFloors(t *testing.T) {
	inWood(t, func(w wood) {
		table, err := attach.New(w.blocks)
		if err != nil {
			t.Fatal(err)
		}
		w.plants.SetSupport(table.Supports)
		mushroom, _ := w.blocks.Block(blockname.BrownMushroom)
		pos := cube.Pos{8, 31, 8}
		half := func(v string) map[string]any { return map[string]any{statename.VerticalHalf: v} }
		for _, c := range []struct {
			floor  string
			states map[string]any
			holds  bool
		}{
			{blockname.Stone, nil, true}, {blockname.Dirt, nil, true}, {blockname.GrassBlock, nil, true},
			{blockname.Podzol, nil, true}, {blockname.Mycelium, nil, true}, {blockname.CrimsonNylium, nil, true},
			{blockname.WarpedNylium, nil, true}, {blockname.Glass, nil, true}, {blockname.SoulSand, nil, true},
			{blockname.Ice, nil, true}, {blockname.OakSlab, half("top"), true}, {blockname.OakSlab, half("bottom"), false},
			{blockname.OakLeaves, nil, false}, {blockname.Farmland, nil, false},
		} {
			regiontest.SetNamed(t, w.blocks, w.r, pos.Side(cube.FaceDown), c.floor, c.states)
			if holds := w.plants.MayPlace(w.r, pos, mushroom); holds != c.holds {
				t.Errorf("%s %v holds a mushroom: %v, want %v", c.floor, c.states, holds, c.holds)
			}
		}
	})
}
