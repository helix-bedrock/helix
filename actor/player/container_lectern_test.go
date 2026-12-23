package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// TestLecternUpdateChecked checks a page turn is taken only from a player near a lectern
// with a book, and never changes the page count the server read from the book.
func TestLecternUpdateChecked(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	onRegion(d, func(r *world.Region) {
		// The player stands at (4, 0, 5).
		near := cube.Pos{4, 0, 7}
		far := cube.Pos{4, chestViewRange + 1, 5}
		for _, pos := range []cube.Pos{near, far} {
			setNamed(t, p, r, pos, blockname.Lectern, nil)
		}
		ln, ok := LecternAt(r, near)
		lf, ok2 := LecternAt(r, far)
		if !ok || !ok2 {
			t.Fatal("no lectern block entity")
		}
		turn := func(pos cube.Pos, page, count byte) {
			handleLecternUpdate(p, &packet.LecternUpdate{Page: page, PageCount: count, Position: protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}})
		}
		turn(near, 1, 50)
		if pg, n := ln.Page(); pg != 0 || n != 0 {
			t.Errorf("no book: page %d of %d, want unchanged", pg, n)
		}
		book := ItemStack{Name: "minecraft:writable_book", Count: 1, Tag: map[string]any{"pages": []any{map[string]any{}, map[string]any{}, map[string]any{}, map[string]any{}}}}
		ln.SetBook(r, near, book)
		lf.SetBook(r, far, book)
		turn(near, 1, 200)
		if pg, n := ln.Page(); pg != 1 || n != 4 {
			t.Errorf("near: page %d of %d, want 1 of 4", pg, n)
		}
		turn(far, 1, 4)
		if pg, _ := lf.Page(); pg != 0 {
			t.Errorf("far lectern turned to page %d", pg)
		}
	})
}
