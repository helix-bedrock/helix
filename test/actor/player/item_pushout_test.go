package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

func TestPushDirection(t *testing.T) {
	at := cube.Pos{0, 0, 0}
	var open, top [player.PushNowhere]bool
	for _, n := range []int{player.PushDown, player.PushNorth, player.PushSouth, player.PushWest, player.PushEast} {
		top[n] = true
	}
	var all [player.PushNowhere]bool
	for n := range all {
		all[n] = true
	}
	var eastOnly = all
	eastOnly[player.PushEast] = false
	for _, c := range []struct {
		name   string
		pos    mgl32.Vec3
		closed *[player.PushNowhere]bool
		want   int
	}{
		{"nearest is down", mgl32.Vec3{0.5, 0.1, 0.5}, &open, player.PushDown},
		{"nearest is up", mgl32.Vec3{0.5, 0.9, 0.5}, &open, player.PushUp},
		{"nearest is west", mgl32.Vec3{0.1, 0.5, 0.5}, &open, player.PushWest},
		{"nearest is north", mgl32.Vec3{0.5, 0.5, 0.1}, &open, player.PushNorth},
		{"nearest is south", mgl32.Vec3{0.5, 0.5, 0.9}, &open, player.PushSouth},
		// Measured on BDS 1.26.70: an item on a stair's slab at x 0.625 goes east.
		{"nearest is east", mgl32.Vec3{0.625, 0.5, 0.5}, &open, player.PushEast},
		{"a tie goes west", mgl32.Vec3{0.5, 0.5, 0.5}, &open, player.PushWest},
		{"only the top is open", mgl32.Vec3{0.1, 0.1, 0.1}, &top, player.PushUp},
		{"only east is open", mgl32.Vec3{0.1, 0.1, 0.1}, &eastOnly, player.PushEast},
		{"nothing is open", mgl32.Vec3{0.5, 0.5, 0.5}, &all, player.PushNowhere},
	} {
		if got := player.PushDirection(at, c.pos, c.closed); got != c.want {
			t.Errorf("%s: went %d, want %d", c.name, got, c.want)
		}
	}
}

// inStone reports whether the item's box is in the block at its bottom.
func inStone(i *player.ItemActor, r *world.Region, stone uint32) bool {
	pos := i.Entity().Position()
	b, ok := r.Block(world.BlockAt(mgl32.Vec3{pos[0], pos[1] - player.ItemHalfSize, pos[2]}), 0)
	return ok && b == stone
}

func TestItemPushedOutOfBlockPlacedOnIt(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Air, nil)
	stone, _ := w.Blocks.StateID(blockname.Stone, nil)
	var i *player.ItemActor
	w.Run(func(r *world.Region) {
		i = w.Host.SpawnItem(r.Dimension(), player.ItemStack{Name: itemname.Emerald, Count: 1},
			mgl32.Vec3{4.3, float32(y) + player.ItemHalfSize, 4.5}, mgl32.Vec3{})
	})
	w.Wait(t, func(*world.Region) bool { return i.Entity().Region() != nil })
	at := cube.Pos{4, y, 4}
	w.Run(func(r *world.Region) { r.SetBlock(at, 0, stone) })
	w.Wait(t, func(r *world.Region) bool { return !inStone(i, r, stone) })
	w.Run(func(r *world.Region) {
		if got := world.BlockAt(i.Entity().Position()); got == at {
			t.Errorf("still at %v", got)
		}
	})
}

// With every side closed it rises through the blocks with its collision off.
func TestItemWalledInRisesOut(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Air, nil)
	stone, _ := w.Blocks.StateID(blockname.Stone, nil)
	at := cube.Pos{4, y + 1, 4}
	w.Freeze()
	var i *player.ItemActor
	w.Run(func(r *world.Region) {
		for _, f := range []cube.Face{cube.FaceDown, cube.FaceUp, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
			r.SetBlock(at.Side(f), 0, stone)
		}
		i = w.Host.SpawnItem(r.Dimension(), player.ItemStack{Name: itemname.Emerald, Count: 1},
			mgl32.Vec3{4.5, float32(at[1]) + 0.5, 4.5}, mgl32.Vec3{})
	})
	w.Wait(t, func(*world.Region) bool { return i.Entity().Region() != nil })
	w.Run(func(r *world.Region) { r.SetBlock(at, 0, stone) })
	w.Wait(t, func(*world.Region) bool { return playertest.Item(i).NoClip() })
	w.Wait(t, func(r *world.Region) bool { return !inStone(i, r, stone) && !playertest.Item(i).NoClip() })
	w.Run(func(r *world.Region) {
		if got := i.Entity().Position()[1]; got <= float32(at[1])+1 {
			t.Errorf("came out at y %v, under the block over it at %d", got, at[1]+1)
		}
	})
}
