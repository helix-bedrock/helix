package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// TestLecternPagePastEnd turns a lectern's book to its last spread, then to a page it does not
// have: that is not taken, and the comparator signal stays at most 15.
func TestLecternPagePastEnd(t *testing.T) {
	p, d := machineWorld(t)
	at := cube.Pos{3, 0, 3}
	runIn(t, d, func(r *world.Region) {
		l := &Lectern{s: p.s, book: ItemStack{Name: "minecraft:written_book", Count: 1}, pages: 20}
		block, ok := p.s.reg.Blocks.Block("minecraft:lectern")
		if !ok || !r.SetBlock(at, 0, block) {
			t.Fatal("no lectern")
		}
		r.SetBlockEntity(at, l)
		for _, page := range []byte{9, 20, 200} {
			handleLecternUpdate(p, &packet.LecternUpdate{Position: protocol.BlockPos{3, 0, 3}, Page: page, PageCount: 20})
			if got := l.ComparatorSignal(r, at); l.page != 9 || got != 15 {
				t.Errorf("after page %d: page %d, signal %d, want 9 and 15", page, l.page, got)
			}
		}
	})
}
