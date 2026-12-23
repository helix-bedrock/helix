package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/world/cube"
)

// slotScene puts a block with slots of its own between a hopper that feeds it from above and
// one that empties it from below, both outside the world's own ticks.
type slotScene struct {
	*machineScene
	// in feeds the block, out takes from it.
	in, out *Chest
	// block is what stands between them.
	block slotBlock
	// pos is where it stands.
	pos cube.Pos
}

// slotSceneOf builds the scene for a block with items in the feeding hopper.
func slotSceneOf(t *testing.T, m *machineScene, block string, states map[string]any, items ...ItemStack) *slotScene {
	t.Helper()
	s := &slotScene{machineScene: m, pos: m.at}
	top, low := m.at.Side(cube.FaceUp), m.at.Side(cube.FaceDown)
	for _, at := range []cube.Pos{top, m.at, low} {
		setNamed(t, m.p, m.r, at, blockname.Air, nil)
	}
	setNamed(t, m.p, m.r, m.at, block, states)
	setNamed(t, m.p, m.r, top, blockname.Hopper, map[string]any{statename.FacingDirection: int32(cube.FaceDown)})
	setNamed(t, m.p, m.r, low, blockname.Hopper, map[string]any{statename.FacingDirection: int32(cube.FaceDown)})
	s.in, s.out, s.block = m.p.s.chestAt(m.r, top), m.p.s.chestAt(m.r, low), slotBlockAt(m.r, m.at)
	if s.block == nil {
		t.Fatalf("%s has no slots", block)
	}
	for i, it := range items {
		s.in.Inventory(m.r).SetItem(i, it)
	}
	return s
}

// push and pull are one item moved into the block and one taken from it.
func (s *slotScene) push() bool { return s.in.pushTo(s.r, s.pos) }
func (s *slotScene) pull() bool { return s.out.pullFrom(s.r, s.pos) }

// TestHopperFillsBookshelf checks books go in slot by slot, nothing else does, the shelf shows them, and a hopper under it
// takes them out again.
func TestHopperFillsBookshelf(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		s := slotSceneOf(t, m, blockname.ChiseledBookshelf, nil, ItemStack{Name: itemname.Emerald, Count: 3}, ItemStack{Name: itemname.Book, Count: 8})
		for i := range bookshelfSlots {
			if !s.push() {
				t.Fatalf("book %d refused", i)
			}
		}
		b := s.block.(*Bookshelf)
		if s.push() || s.in.items[0].Count != 3 || s.in.items[1].Count != 2 || b.LastSlot() != bookshelfSlots {
			t.Errorf("hopper keeps %+v, last slot %d", s.in.items[:2], b.LastSlot())
		}
		stored := func() any {
			id, _ := m.r.Block(s.pos, 0)
			return m.p.s.reg.Blocks.States(id)[statename.BooksStored]
		}
		if got := stored(); got != int32(1<<bookshelfSlots-1) {
			t.Errorf("shows books %v", got)
		}
		if !s.pull() || !b.Item(0).Empty() || b.LastSlot() != 1 || s.out.items[0].Count != 1 || stored() != int32(1<<bookshelfSlots-2) {
			t.Errorf("after a pull: slot 0 %+v, last %d, hopper %+v, shows %v", b.Item(0), b.LastSlot(), s.out.items[0], stored())
		}
	})
}

// TestHopperPlaysJukebox checks a disc from a hopper plays and stays in until its song is over, and only discs go in.
func TestHopperPlaysJukebox(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		var err error
		if m.p.s.discs, err = loadDiscs(); err != nil {
			t.Fatal(err)
		}
		disc := ItemStack{Name: itemname.MusicDiscCat, Count: 1}
		s := slotSceneOf(t, m, blockname.Jukebox, nil, ItemStack{Name: itemname.Emerald, Count: 1}, disc, disc)
		e := s.block.(*jukeboxEntity)
		if !s.push() || e.record.Name != disc.Name || e.finished || e.handle == 0 || s.push() {
			t.Fatalf("jukebox holds %+v, finished %t", e.record, e.finished)
		}
		if s.pull() {
			t.Error("a hopper took a disc that plays")
		}
		for !e.finished {
			e.songTick(m.r, s.pos)
		}
		if !s.pull() || !e.record.Empty() || s.out.items[0].Name != disc.Name {
			t.Errorf("after the song: jukebox %+v, hopper %+v", e.record, s.out.items[0])
		}
		if !s.push() || e.finished {
			t.Error("the next disc does not play")
		}
	})
}

// TestHopperFillsShelf checks a shelf takes whole stacks of anything, and gives them back from its first slot on.
func TestHopperFillsShelf(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		s := slotSceneOf(t, m, blockname.OakShelf, nil, ItemStack{Name: itemname.Emerald, Count: 2}, ItemStack{Name: itemname.Stick, Count: 1})
		for range 3 {
			if !s.push() {
				t.Fatal("refused")
			}
		}
		if a, b := s.block.slotItem(0), s.block.slotItem(1); a.Count != 2 || b.Name != itemname.Stick {
			t.Fatalf("shelf holds %+v, %+v", a, b)
		}
		if !s.pull() || s.block.slotItem(0).Count != 1 || s.out.items[0].Name != itemname.Emerald {
			t.Errorf("shelf keeps %+v, hopper has %+v", s.block.slotItem(0), s.out.items[0])
		}
	})
}

// TestDropperFillsSlotBlocks checks a dropper puts a book in a bookshelf and keeps what the shelf refuses.
func TestDropperFillsSlotBlocks(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		east := map[string]any{statename.FacingDirection: int32(cube.FaceEast)}
		front := m.at.Side(cube.FaceEast)
		setNamed(t, m.p, m.r, front, blockname.ChiseledBookshelf, nil)
		m.fire(t, blockname.Dropper, east, ItemStack{Name: itemname.Book, Count: 1})
		if b, _ := BookshelfAt(m.r, front); b.Item(0).Empty() || m.thrown != 0 {
			t.Errorf("shelf %+v, thrown %d", b.Item(0), m.thrown)
		}
		m.fire(t, blockname.Dropper, east, ItemStack{Name: itemname.Emerald, Count: 1})
		if m.thrown != 0 || m.c.items[0].Count != 1 {
			t.Errorf("a refused item left: %d thrown, dropper %+v", m.thrown, m.c.items[0])
		}
	})
}
