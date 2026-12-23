package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/world/cube"
)

// slotScene puts a block with slots of its own between a hopper that feeds it from above and
// one that empties it from below, both outside the world's own ticks.
type slotScene struct {
	*machineScene
	// in feeds the block, out takes from it.
	in, out *player.Chest
	// pos is where it stands.
	pos cube.Pos
}

// slotSceneOf builds the scene for a block with items in the feeding hopper.
func slotSceneOf(t *testing.T, m *machineScene, block string, states map[string]any, items ...player.ItemStack) *slotScene {
	t.Helper()
	s := &slotScene{machineScene: m, pos: m.at}
	top, low := m.at.Side(cube.FaceUp), m.at.Side(cube.FaceDown)
	for _, at := range []cube.Pos{top, m.at, low} {
		m.Set(t, m.r, at, blockname.Air, nil)
	}
	m.Set(t, m.r, m.at, block, states)
	m.Set(t, m.r, top, blockname.Hopper, map[string]any{statename.FacingDirection: int32(cube.FaceDown)})
	m.Set(t, m.r, low, blockname.Hopper, map[string]any{statename.FacingDirection: int32(cube.FaceDown)})
	s.in, s.out = m.Host.ChestAt(m.r, top), m.Host.ChestAt(m.r, low)
	for i, it := range items {
		s.in.Inventory(m.r).SetItem(i, it)
	}
	return s
}

// push and pull are one item moved into the block and one taken from it.
func (s *slotScene) push() bool { return s.HostIn.HopperPush(s.in, s.r, s.pos) }
func (s *slotScene) pull() bool { return s.HostIn.HopperPull(s.out, s.r, s.pos) }

// bookshelfSlots is how many books a chiseled bookshelf holds.
const bookshelfSlots = 6

// TestHopperFillsBookshelf checks books go in slot by slot, nothing else does, the shelf shows them, and a hopper under it
// takes them out again.
func TestHopperFillsBookshelf(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		s := slotSceneOf(t, m, blockname.ChiseledBookshelf, nil, player.ItemStack{Name: itemname.Emerald, Count: 3}, player.ItemStack{Name: itemname.Book, Count: 8})
		for i := range bookshelfSlots {
			if !s.push() {
				t.Fatalf("book %d refused", i)
			}
		}
		b, ok := player.BookshelfAt(m.r, s.pos)
		if !ok {
			t.Fatal("no bookshelf")
		}
		if s.push() || s.in.Inventory(m.r).Item(0).Count != 3 || s.in.Inventory(m.r).Item(1).Count != 2 || b.LastSlot() != bookshelfSlots {
			t.Errorf("hopper keeps %+v, last slot %d", s.in.Inventory(m.r).Items()[:2], b.LastSlot())
		}
		stored := func() any {
			id, _ := m.r.Block(s.pos, 0)
			return m.Blocks.States(id)[statename.BooksStored]
		}
		if got := stored(); got != int32(1<<bookshelfSlots-1) {
			t.Errorf("shows books %v", got)
		}
		if !s.pull() || !b.Item(0).Empty() || b.LastSlot() != 1 || s.out.Inventory(m.r).Item(0).Count != 1 || stored() != int32(1<<bookshelfSlots-2) {
			t.Errorf("after a pull: slot 0 %+v, last %d, hopper %+v, shows %v", b.Item(0), b.LastSlot(), s.out.Inventory(m.r).Item(0), stored())
		}
	})
}

// TestHopperPlaysJukebox checks a disc from a hopper plays and stays in until its song is over, and only discs go in.
func TestHopperPlaysJukebox(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		if err := m.HostIn.LoadDiscs(); err != nil {
			t.Fatal(err)
		}
		disc := player.ItemStack{Name: itemname.MusicDiscCat, Count: 1}
		s := slotSceneOf(t, m, blockname.Jukebox, nil, player.ItemStack{Name: itemname.Emerald, Count: 1}, disc, disc)
		e := playertest.Jukebox(m.r, s.pos)
		if e == nil {
			t.Fatal("no jukebox")
		}
		if !s.push() || e.Record().Name != disc.Name || e.Finished() || !e.Playing() || s.push() {
			t.Fatalf("jukebox holds %+v, finished %t", e.Record(), e.Finished())
		}
		if s.pull() {
			t.Error("a hopper took a disc that plays")
		}
		for !e.Finished() {
			e.SongTick()
		}
		if !s.pull() || !e.Record().Empty() || s.out.Inventory(m.r).Item(0).Name != disc.Name {
			t.Errorf("after the song: jukebox %+v, hopper %+v", e.Record(), s.out.Inventory(m.r).Item(0))
		}
		if !s.push() || e.Finished() {
			t.Error("the next disc does not play")
		}
	})
}

// TestHopperFillsShelf checks a shelf takes whole stacks of anything, and gives them back from its first slot on.
func TestHopperFillsShelf(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		s := slotSceneOf(t, m, blockname.OakShelf, nil, player.ItemStack{Name: itemname.Emerald, Count: 2}, player.ItemStack{Name: itemname.Stick, Count: 1})
		b, ok := player.ShelfAt(m.r, s.pos)
		if !ok {
			t.Fatal("no shelf")
		}
		for range 3 {
			if !s.push() {
				t.Fatal("refused")
			}
		}
		if first, next := b.Item(0), b.Item(1); first.Count != 2 || next.Name != itemname.Stick {
			t.Fatalf("shelf holds %+v, %+v", first, next)
		}
		if !s.pull() || b.Item(0).Count != 1 || s.out.Inventory(m.r).Item(0).Name != itemname.Emerald {
			t.Errorf("shelf keeps %+v, hopper has %+v", b.Item(0), s.out.Inventory(m.r).Item(0))
		}
	})
}

// TestDropperFillsSlotBlocks checks a dropper puts a book in a bookshelf and keeps what the shelf refuses.
func TestDropperFillsSlotBlocks(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		east := map[string]any{statename.FacingDirection: int32(cube.FaceEast)}
		front := m.at.Side(cube.FaceEast)
		m.Set(t, m.r, front, blockname.ChiseledBookshelf, nil)
		m.fire(t, blockname.Dropper, east, player.ItemStack{Name: itemname.Book, Count: 1})
		if b, _ := player.BookshelfAt(m.r, front); b.Item(0).Empty() || m.thrown != 0 {
			t.Errorf("shelf %+v, thrown %d", b.Item(0), m.thrown)
		}
		m.fire(t, blockname.Dropper, east, player.ItemStack{Name: itemname.Emerald, Count: 1})
		if m.thrown != 0 || m.c.Inventory(m.r).Item(0).Count != 1 {
			t.Errorf("a refused item left: %d thrown, dropper %+v", m.thrown, m.c.Inventory(m.r).Item(0))
		}
	})
}
