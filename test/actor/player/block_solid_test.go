package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// A closed door has its panel for whatever is thrown at it, and an open one moves it.
func TestDoorStopsWhatMoves(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Air, nil)
	blocks := w.Blocks
	door, ok := blocks.StateID(blockname.WoodenDoor, map[string]any{
		statename.CardinalDirection: "west", statename.OpenBit: uint8(0), statename.UpperBlockBit: uint8(0), statename.DoorHingeBit: uint8(0),
	})
	if !ok {
		t.Fatal("no door state")
	}
	at := cube.Pos{4, y, 4}
	w.Run(func(r *world.Region) {
		if !blockuse.PlaceDoor(blocks, r, at, door) {
			t.Fatal("door not placed")
		}
		lower, _ := r.Block(at, 0)
		upper, _ := r.Block(at.Side(cube.FaceUp), 0)
		// A door turned west closes along the north side, for both its halves.
		want := registry.Box{0, 0, 0, 1, 1, 0.1825}
		for _, half := range []struct {
			pos cube.Pos
			b   uint32
		}{{at, lower}, {at.Side(cube.FaceUp), upper}} {
			got := w.HostIn.Shapes().At(r, half.pos, half.b)
			if len(got) != 1 || got[0] != want {
				t.Errorf("closed door at %v: %v", half.pos, got)
			}
		}
		// From the north, moving south, the panel stops the box.
		lo, hi := mgl32.Vec3{4.4, float32(y) + 0.3, 3.8}, mgl32.Vec3{4.6, float32(y) + 0.5, 3.95}
		if got := w.HostIn.Shapes().Sweep(r, lo, hi, 2, 0.5); got > 0.051 {
			t.Errorf("box went %v through the closed door", got)
		}
		// Once open the panel is out of its way.
		opened, _ := blocks.StateID(blockname.WoodenDoor, map[string]any{
			statename.CardinalDirection: "west", statename.OpenBit: uint8(1), statename.UpperBlockBit: uint8(0), statename.DoorHingeBit: uint8(0),
		})
		r.SetBlock(at, 0, opened)
		if got := w.HostIn.Shapes().Sweep(r, lo, hi, 2, 0.5); got != 0.5 {
			t.Errorf("open door stopped the box at %v", got)
		}
	})
}

// A door half left alone reads as BDS's door with everything at zero.
func TestLoneDoorHalf(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Air, nil)
	blocks := w.Blocks
	lone, _ := blocks.StateID(blockname.WoodenDoor, map[string]any{
		statename.CardinalDirection: "north", statename.OpenBit: uint8(1), statename.UpperBlockBit: uint8(1), statename.DoorHingeBit: uint8(1),
	})
	at := cube.Pos{4, y + 2, 4}
	w.Run(func(r *world.Region) {
		r.SetBlock(at, 0, lone)
		got := w.HostIn.Shapes().At(r, at, lone)
		if len(got) != 1 || got[0] != (registry.Box{0, 0, 0, 0.1825, 1, 1}) {
			t.Errorf("lone half: %v", got)
		}
	})
}

// An item really stops at a closed door, and does so without going through.
func TestItemStopsAtClosedDoor(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Air, nil)
	blocks := w.Blocks
	door, _ := blocks.StateID(blockname.WoodenDoor, map[string]any{
		statename.CardinalDirection: "west", statename.OpenBit: uint8(0), statename.UpperBlockBit: uint8(0), statename.DoorHingeBit: uint8(0),
	})
	at := cube.Pos{4, y, 4}
	var i *player.ItemActor
	w.Run(func(r *world.Region) {
		blockuse.PlaceDoor(blocks, r, at, door)
		i = w.Host.SpawnItem(r.Dimension(), player.ItemStack{Name: itemname.Emerald, Count: 1},
			mgl32.Vec3{4.5, float32(y) + 0.6, 3.5}, mgl32.Vec3{0, 0.1, 0.6})
	})
	w.Wait(t, func(*world.Region) bool { return i.Entity().Region() != nil && i.Entity().OnGround() })
	w.Run(func(*world.Region) {
		if z := i.Entity().Position()[2]; z > 4 {
			t.Errorf("item went through the closed door, to z %v", z)
		}
	})
}

// Scaffolding is solid only to a box wholly above it.
func TestScaffoldingOnlyHoldsFromAbove(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Air, nil)
	blocks := w.Blocks
	held, _ := blocks.StateID(blockname.Scaffolding, map[string]any{statename.Stability: int32(0), statename.StabilityCheck: uint8(0), statename.Bottom: uint8(0)})
	// Stability 7 is loose scaffolding.
	loose, _ := blocks.StateID(blockname.Scaffolding, map[string]any{statename.Stability: int32(7), statename.StabilityCheck: uint8(0), statename.Bottom: uint8(0)})
	at := cube.Pos{4, y, 4}
	top := float32(y) + 1
	w.Run(func(r *world.Region) {
		above := w.HostIn.Shapes().ForBox(r, at, held, mgl32.Vec3{4.4, top, 4.4}, mgl32.Vec3{4.6, top + 0.25, 4.6})
		if len(above) != 1 {
			t.Errorf("above: %v", above)
		}
		if in := w.HostIn.Shapes().ForBox(r, at, held, mgl32.Vec3{4.4, top - 0.5, 4.4}, mgl32.Vec3{4.6, top - 0.25, 4.6}); len(in) != 0 {
			t.Errorf("inside: %v", in)
		}
		if side := w.HostIn.Shapes().ForBox(r, at, held, mgl32.Vec3{6, top, 4.4}, mgl32.Vec3{6.2, top + 0.25, 4.6}); len(side) != 0 {
			t.Errorf("to the side: %v", side)
		}
		if l := w.HostIn.Shapes().ForBox(r, at, loose, mgl32.Vec3{4.4, top, 4.4}, mgl32.Vec3{4.6, top + 0.25, 4.6}); len(l) != 0 {
			t.Errorf("loose: %v", l)
		}
		if ray := w.HostIn.Shapes().At(r, at, held); len(ray) != 0 {
			t.Errorf("no entity: %v", ray)
		}
	})
}

// A shulker box is a whole block now, so an item stops on it.
func TestShulkerBoxIsSolid(t *testing.T) {
	t.Parallel()
	w, _ := playertest.OpenLine(t, blockname.Air, nil)
	box, _ := w.Blocks.Block(blockname.UndyedShulkerBox)
	got := w.Blocks.Properties(box)
	if got.CollisionComputed || len(got.Collision) != 1 || got.Collision[0] != (registry.Box{0, 0, 0, 1, 1, 1}) {
		t.Errorf("shulker box: %+v", got.Collision)
	}
}

// A scaffolding placed on the ground or hanging off another gets a real state, with bottom
// set only when nothing under it holds it up (BDS 1.26.70).
func TestScaffoldingPlacementState(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Air, nil)
	blocks := w.Blocks
	// Everything holds scaffolding up in this test, but scaffolding itself.
	f, err := fall.New(blocks, func(b uint32, _ cube.Face) bool { return blocks.Name(b) != blockname.Scaffolding && b != blocks.Air() })
	if err != nil {
		t.Fatal(err)
	}
	var on, hang uint32
	w.Run(func(r *world.Region) {
		ground := cube.Pos{4, y, 4}
		on = f.ScaffoldState(r, ground)
		if blocks.Name(on) != blockname.Scaffolding {
			return
		}
		r.SetBlock(ground, 0, on)
		r.SetBlock(ground.Side(cube.FaceUp), 0, on)
		hang = f.ScaffoldState(r, cube.Pos{5, y + 1, 4})
	})
	if blocks.Name(on) != blockname.Scaffolding || blocks.States(on)[statename.Bottom] != uint8(0) {
		t.Fatalf("on the ground: %s %v", blocks.Name(on), blocks.States(on))
	}
	if blocks.Name(hang) != blockname.Scaffolding || blocks.States(hang)[statename.Bottom] != uint8(1) || blocks.States(hang)[statename.Stability] != int32(1) {
		t.Fatalf("hanging: %s %v", blocks.Name(hang), blocks.States(hang))
	}
}
