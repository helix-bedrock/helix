// Package loose_test tests how dropped items move.
package loose_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/loose"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/world/cube"
)

// flowWorld is a few blocks for the flow to read; the rest is air.
type flowWorld struct {
	air    uint32
	blocks map[cube.Pos]uint32
}

func (w flowWorld) Block(pos cube.Pos, layer uint8) (uint32, bool) {
	if b, ok := w.blocks[pos]; ok && layer == 0 {
		return b, true
	}
	return w.air, true
}

// TestLiquidFlow checks water runs from the deep side to the shallow side, and
// an item is pushed that way.
func TestLiquidFlow(t *testing.T) {
	t.Parallel()
	reg := regtest.Vanilla(t)
	water := func(depth int32) uint32 {
		id, ok := reg.Blocks.StateID(blockname.Water, map[string]any{statename.LiquidDepth: depth})
		if !ok {
			t.Fatalf("no water of depth %d", depth)
		}
		return id
	}
	stone, _ := reg.Blocks.Block(blockname.Stone)
	w := flowWorld{air: reg.Blocks.Air(), blocks: map[cube.Pos]uint32{}}
	for x := -3; x <= 3; x++ {
		for z := -3; z <= 3; z++ {
			w.blocks[cube.Pos{x, 63, z}] = stone
		}
	}
	w.blocks[cube.Pos{-1, 64, 0}] = water(1)
	w.blocks[cube.Pos{0, 64, 0}] = water(2)
	w.blocks[cube.Pos{1, 64, 0}] = water(3)
	f := liquid.Flow(reg.Blocks, w, cube.Pos{0, 64, 0}, 5)
	if f[0] <= 0 || f[1] != 0 {
		t.Fatalf("flow %v, want towards +x", f)
	}
	b := &loose.Body{}
	b.Flow(reg.Blocks, w, mgl32.Vec3{0.5, 64.5, 0.5})
	if b.Vel[0] <= 0 {
		t.Fatalf("velocity %v, want towards +x", b.Vel)
	}
}

// TestLiquidFlowOverEdge checks water beside a drop flows towards the falling water
// below that side, as BDS counts falling liquid there as depth 0.
func TestLiquidFlowOverEdge(t *testing.T) {
	t.Parallel()
	reg := regtest.Vanilla(t)
	water := func(depth int32) uint32 {
		id, ok := reg.Blocks.StateID(blockname.Water, map[string]any{statename.LiquidDepth: depth})
		if !ok {
			t.Fatalf("no water of depth %d", depth)
		}
		return id
	}
	stone, _ := reg.Blocks.Block(blockname.Stone)
	w := flowWorld{air: reg.Blocks.Air(), blocks: map[cube.Pos]uint32{}}
	for x := -3; x <= 0; x++ {
		for z := -3; z <= 3; z++ {
			w.blocks[cube.Pos{x, 63, z}] = stone
		}
	}
	w.blocks[cube.Pos{0, 64, 0}] = water(3)
	w.blocks[cube.Pos{1, 63, 0}] = water(9)
	f := liquid.Flow(reg.Blocks, w, cube.Pos{0, 64, 0}, 5)
	if f[0] <= 0 {
		t.Fatalf("flow %v, want towards the drop at +x", f)
	}
}

// TestLiquidStillAboveFlow checks a source over moving water pushes nothing: only moving
// liquid at its sides sets off its current.
func TestLiquidStillAboveFlow(t *testing.T) {
	t.Parallel()
	reg := regtest.Vanilla(t)
	water := func(depth int32) uint32 {
		id, ok := reg.Blocks.StateID(blockname.Water, map[string]any{statename.LiquidDepth: depth})
		if !ok {
			t.Fatalf("no water of depth %d", depth)
		}
		return id
	}
	w := flowWorld{air: reg.Blocks.Air(), blocks: map[cube.Pos]uint32{
		{0, 64, 0}: water(0), {0, 63, 0}: water(8), {1, 63, 0}: water(1),
	}}
	b := &loose.Body{}
	b.Flow(reg.Blocks, w, mgl32.Vec3{0.5, 64.5, 0.5})
	if b.Vel != (mgl32.Vec3{}) {
		t.Fatalf("velocity %v over moving water, want none", b.Vel)
	}
	w.blocks[cube.Pos{0, 64, 1}] = water(1)
	if b.Flow(reg.Blocks, w, mgl32.Vec3{0.5, 64.5, 0.5}); b.Vel == (mgl32.Vec3{}) {
		t.Fatal("no velocity beside moving water")
	}
}

// TestPushDirection checks the way out of a block: the nearest open side.
func TestPushDirection(t *testing.T) {
	at := cube.Pos{0, 0, 0}
	var open, top [loose.PushNowhere]bool
	for _, n := range []int{loose.PushDown, loose.PushNorth, loose.PushSouth, loose.PushWest, loose.PushEast} {
		top[n] = true
	}
	var all [loose.PushNowhere]bool
	for n := range all {
		all[n] = true
	}
	var eastOnly = all
	eastOnly[loose.PushEast] = false
	for _, c := range []struct {
		name   string
		pos    mgl32.Vec3
		closed *[loose.PushNowhere]bool
		want   int
	}{
		{"nearest is down", mgl32.Vec3{0.5, 0.1, 0.5}, &open, loose.PushDown},
		{"nearest is up", mgl32.Vec3{0.5, 0.9, 0.5}, &open, loose.PushUp},
		{"nearest is west", mgl32.Vec3{0.1, 0.5, 0.5}, &open, loose.PushWest},
		{"nearest is north", mgl32.Vec3{0.5, 0.5, 0.1}, &open, loose.PushNorth},
		{"nearest is south", mgl32.Vec3{0.5, 0.5, 0.9}, &open, loose.PushSouth},
		// Measured on BDS 1.26.70: an item on a stair's slab at x 0.625 goes east.
		{"nearest is east", mgl32.Vec3{0.625, 0.5, 0.5}, &open, loose.PushEast},
		{"a tie goes west", mgl32.Vec3{0.5, 0.5, 0.5}, &open, loose.PushWest},
		{"only the top is open", mgl32.Vec3{0.1, 0.1, 0.1}, &top, loose.PushUp},
		{"only east is open", mgl32.Vec3{0.1, 0.1, 0.1}, &eastOnly, loose.PushEast},
		{"nothing is open", mgl32.Vec3{0.5, 0.5, 0.5}, &all, loose.PushNowhere},
	} {
		if got := loose.PushDirection(at, c.pos, c.closed); got != c.want {
			t.Errorf("%s: went %d, want %d", c.name, got, c.want)
		}
	}
}
