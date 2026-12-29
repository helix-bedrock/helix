// Package place_test tests the states blocks are placed in.
package place_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/place"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/world/cube"
)

// TestState places blocks without a world around them and looks at one state of each.
func TestState(t *testing.T) {
	blocks := regtest.Vanilla(t).Blocks
	holders, err := attach.New(blocks)
	if err != nil {
		t.Fatal(err)
	}
	table, err := place.New(blocks, holders)
	if err != nil {
		t.Fatal(err)
	}
	at := cube.Pos{8, 100, 8}
	const height, eyes = 1.8, 1.62
	// from is a placer with its feet up above the block's bottom, one block north of it, looking south.
	from := func(up float32) place.Placer {
		feet := float32(at[1]) + up
		return place.Placer{Pos: mgl32.Vec3{8.5, feet + eyes, 7.5}, Feet: feet, Height: height}
	}
	far := from(3)
	far.Pos[2] -= 2
	for _, c := range []struct {
		what, block string
		by          place.Placer
		face        cube.Face
		state       string
		want        any
	}{
		{"against a side", blockname.Grindstone, from(0), cube.FaceEast, statename.Attachment, statename.ValueSide},
		{"against a side", blockname.Grindstone, from(0), cube.FaceEast, statename.Direction, int32(direction.East)},
		{"on a floor", blockname.Grindstone, from(0), cube.FaceUp, statename.Attachment, statename.ValueStanding},
		{"under a ceiling", blockname.Grindstone, from(0), cube.FaceDown, statename.Attachment, statename.ValueHanging},
		{"level", blockname.Dispenser, from(0), cube.FaceUp, statename.FacingDirection, int32(cube.FaceNorth)},
		{"from above", blockname.Dispenser, from(1), cube.FaceUp, statename.FacingDirection, int32(cube.FaceUp)},
		{"from below", blockname.Dispenser, from(-2), cube.FaceUp, statename.FacingDirection, int32(cube.FaceDown)},
		{"from above, far away", blockname.Dispenser, far, cube.FaceUp, statename.FacingDirection, int32(cube.FaceNorth)},
		{"from above", blockname.Observer, from(1), cube.FaceUp, statename.MinecraftFacingDirection, statename.ValueDown},
		{"from above", blockname.Crafter, from(1), cube.FaceUp, statename.Orientation, container.CrafterOrientation(cube.FaceNorth, container.CrafterUp)},
		{"from below", blockname.Crafter, from(-2), cube.FaceUp, statename.Orientation, container.CrafterOrientation(cube.FaceNorth, container.CrafterDown)},
	} {
		block, ok := blocks.Block(c.block)
		if !ok {
			t.Fatal(c.block)
		}
		id := table.State(nil, c.by, place.Click{Pos: at, Face: c.face}, block)
		if got := blocks.States(id)[c.state]; got != c.want {
			t.Errorf("%s %s: %s is %v, want %v", c.block, c.what, c.state, got, c.want)
		}
	}
}
