package container_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// viewer is a player who looks at slots: what it was sent, and the window it has open.
type viewer struct {
	open    *inventory
	sent    []packet.Packet
	flushed int
}

// shown is the event of items about to be shown.
type shown struct{ items []item.Stack }

type inventory = container.Inventory[*viewer, shown]

// server numbers stacks one after the other and notes what it is told.
type server struct {
	reg      *registry.Registry
	last     int32
	equipped []int
	listen   func(e *shown)
}

func (s *server) Registry() *registry.Registry { return s.reg }

func (s *server) Fresh(it item.Stack) item.Stack {
	if it.Empty() {
		return item.Stack{}
	}
	s.last++
	it.NetID = s.last
	return it
}
func (*server) NumberStorage(*item.Stack) bool                  { return false }
func (*server) NumberOwnStorage(*viewer)                        {}
func (*server) SyncStorage(*viewer)                             {}
func (s *server) Equipped(_ *viewer, slot int, _ item.Stack)    { s.equipped = append(s.equipped, slot) }
func (*server) Window(p *viewer, inv *inventory) (uint32, bool) { return 7, p.open == inv }
func (*server) Send(p *viewer, pk packet.Packet)                { p.sent = append(p.sent, pk) }
func (*server) Flush(p *viewer)                                 { p.flushed++ }
func (s *server) Viewed() bool                                  { return s.listen != nil }
func (s *server) View(_ *inventory, _ *viewer, _ []int, items []item.Stack, own func(*shown)) []item.Stack {
	e := shown{items: items}
	if s.listen != nil {
		s.listen(&e)
	}
	if own != nil {
		own(&e)
	}
	return e.items
}

// holder has a fixed list of viewers and notes the slots it was told to save.
type holder struct {
	viewers []*viewer
	saved   []int
}

func (h *holder) Viewers() []*viewer { return h.viewers }
func (h *holder) Changed(slot int)   { h.saved = append(h.saved, slot) }

func stack(name string, count uint8) item.Stack { return item.Stack{Name: name, Count: count} }

// double is an inventory of two parts, as a double chest's, with v looking at it.
func double(t *testing.T) (*inventory, *server, *holder, *viewer) {
	t.Helper()
	s, v := &server{reg: regtest.Vanilla(t)}, &viewer{}
	h := &holder{viewers: []*viewer{v}}
	inv := container.New(container.Config[*viewer, shown]{
		Server: s, Kind: container.KindChest, Slots: [2][]item.Stack{make([]item.Stack, 2), make([]item.Stack, 2)}, Holder: h,
	})
	v.open = inv
	return inv, s, h, v
}

// TestAddAndRemove checks that no item is lost or made: matching stacks fill first, over both
// halves, and what has no room comes back.
func TestAddAndRemove(t *testing.T) {
	t.Parallel()
	inv, _, _, _ := double(t)
	inv.SetItem(3, stack(itemname.IronIngot, 60))
	inv.SetItem(0, stack(itemname.Bucket, 1))
	if left := inv.AddItem(stack(itemname.IronIngot, 10)); !left.Empty() || inv.Item(3).Count != 64 || inv.Item(1).Count != 6 {
		t.Errorf("left %v, slots %v", left, inv.Items())
	}
	inv.SetItem(2, stack(itemname.IronIngot, 63))
	if left := inv.AddItem(stack(itemname.IronIngot, 64)); left.Count != 64-58-1 {
		t.Errorf("left %d, slots %v", left.Count, inv.Items())
	}
	if inv.RoomForOne(stack(itemname.IronIngot, 1)) || inv.RoomForOne(item.Stack{}) {
		t.Error("room in full slots")
	}
	if n := inv.RemoveItem(itemname.IronIngot, 100); n != 100 {
		t.Errorf("took %d", n)
	}
	left := 0
	for _, it := range inv.Items() {
		if it.Name == itemname.IronIngot {
			left += int(it.Count)
		}
	}
	if left != 3*64-100 {
		t.Errorf("%d left", left)
	}
	inv.Clear()
	if slices.ContainsFunc(inv.Items(), func(it item.Stack) bool { return !it.Empty() }) {
		t.Errorf("not empty: %v", inv.Items())
	}
}

// TestSetItemShows checks that a slot set is saved, numbered anew and sent to who has the
// window open, and to nobody else.
func TestSetItemShows(t *testing.T) {
	t.Parallel()
	inv, _, h, v := double(t)
	away := &viewer{}
	h.viewers = append(h.viewers, away)
	if !inv.SetItem(2, stack(itemname.Bucket, 1)) || inv.SetItem(4, stack(itemname.Bucket, 1)) || inv.SetItem(-1, item.Stack{}) {
		t.Error("wrong slots taken")
	}
	if !slices.Equal(h.saved, []int{2}) || inv.Item(2).NetID != 1 || v.flushed != 1 || len(away.sent) != 0 {
		t.Errorf("saved %v, ID %d, flushed %d, away got %v", h.saved, inv.Item(2).NetID, v.flushed, away.sent)
	}
	if pk, ok := v.sent[0].(*packet.InventorySlot); !ok || pk.WindowID != 7 || pk.Slot != 2 {
		t.Errorf("sent %+v", v.sent)
	}
}

// TestRecountKeepsID checks that a stack keeps the ID clients know it by while only its count
// changes, and that another item, another tag or a stack put in an emptied slot gets a new one.
func TestRecountKeepsID(t *testing.T) {
	t.Parallel()
	inv, _, _, _ := double(t)
	inv.SetItem(0, stack(itemname.Stick, 64))
	id := inv.Item(0).NetID
	for _, count := range []uint8{63, 20, 64} {
		inv.SetItem(0, stack(itemname.Stick, count))
		if got := inv.Item(0); got.NetID != id || got.Count != count {
			t.Errorf("recounted to %d: ID %d count %d, want ID %d", count, got.NetID, got.Count, id)
		}
	}
	inv.AddItem(stack(itemname.Stick, 10))
	if got := inv.Item(1); got.NetID == id {
		t.Errorf("a second stack has the first one's ID %d", id)
	}
	seen := append(make([]int32, 0, 5), id)
	tagged := stack(itemname.Bucket, 1)
	tagged.Tag = map[string]any{"a": int32(1)}
	for _, s := range []item.Stack{stack(itemname.Bucket, 1), tagged, {}, tagged} {
		inv.SetItem(0, s)
		got := inv.Item(0).NetID
		if s.Empty() != (got == 0) || !s.Empty() && slices.Contains(seen, got) {
			t.Errorf("%v put in: ID %d, used before %v", s, got, seen)
		}
		seen = append(seen, got)
	}
}

// TestViewsKeepItems checks that what players see changes with the listeners and the inventory's
// own view, and what the inventory holds does not.
func TestViewsKeepItems(t *testing.T) {
	t.Parallel()
	inv, s, _, v := double(t)
	inv.SetItem(0, stack(itemname.Bucket, 1))
	s.listen = func(e *shown) { e.items[0] = e.items[0].WithLore("a price") }
	inv.SetView(func(e *shown) { e.items[0] = e.items[0].WithName("Shiny") })
	seen := inv.Seen(v, []int{0}, []item.Stack{inv.Item(0)})
	if seen[0].CustomName() != "Shiny" || len(seen[0].Lore()) != 1 {
		t.Errorf("seen %+v", seen[0])
	}
	if it := inv.Item(0); it.CustomName() != "" || len(it.Lore()) != 0 {
		t.Errorf("the item changed: %+v", it)
	}
}

// TestOwnSlots checks a player's own slots: shown in their fixed window with no window open, and
// a sound for armour only.
func TestOwnSlots(t *testing.T) {
	t.Parallel()
	_, s, h, v := double(t)
	v.open = nil
	for _, kind := range []container.Kind{container.KindInventory, container.KindArmour} {
		inv := container.New(container.Config[*viewer, shown]{
			Server: s, Kind: kind, Slots: [2][]item.Stack{make([]item.Stack, 1)}, Holder: h, Owner: v, Window: protocol.WindowIDArmour,
		})
		v.sent = nil
		inv.SetItem(0, stack(itemname.IronHelmet, 1))
		if pk, ok := v.sent[0].(*packet.InventorySlot); !ok || pk.WindowID != protocol.WindowIDArmour || !inv.Own() {
			t.Errorf("sent %+v", v.sent)
		}
	}
	if len(s.equipped) != 1 {
		t.Errorf("%d equip sounds", len(s.equipped))
	}
}

// TestNilInventory checks that no inventory, as an ender chest's block has, holds nothing.
func TestNilInventory(t *testing.T) {
	t.Parallel()
	var inv *inventory
	inv.Clear()
	inv.Refresh()
	if inv.Size() != 0 || inv.Items() != nil || inv.Kind() != container.KindNone || inv.Own() || inv.Viewed() || inv.SetItem(0, item.Stack{}) {
		t.Error("a nil inventory is not empty")
	}
	if left := inv.AddItem(stack(itemname.Bucket, 1)); left.Count != 1 {
		t.Error("a nil inventory took an item")
	}
}
