package player

import (
	"maps"
	"reflect"
	"slices"
	"sync"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"
)

// ItemStack is a stack of items the server holds. The client only ever
// sees copies; what it says it holds is never read back.
type ItemStack struct {
	// Name is the item's name, such as "minecraft:stick"; empty for no item.
	Name string
	// Meta is the item's aux value (BDS's "Damage").
	Meta int16
	// Count is how many items are in the stack.
	Count uint8
	// Block is a block item's block, as BDS saves it ({name, states,
	// version}); nil for other items.
	Block map[string]any
	// Tag is the item's user data (BDS's "tag").
	Tag map[string]any

	// saved keeps the other fields of the saved item (CanPlaceOn,
	// CanDestroy, WasPickedUp, ...), written back as they were.
	saved map[string]any
	// netID is the stack's network ID, which the client names it by.
	netID int32
	// stored is what a storage item (a bundle) holds, one entry a slot. It is never
	// changed in place: a change makes a new slice, so copies of the stack (a request's
	// work copy) keep what they had.
	stored []ItemStack
	// storedWeight is what stored weighs, saved as BDS's "bundle_weight".
	storedWeight int32
	// storageID is the item's dynamic container ID plus one (BDS's runtime "bundle_id"
	// tag); 0 until the server gives it one.
	storageID int32
}

// Empty reports whether the slot holds nothing.
func (s ItemStack) Empty() bool { return s.Count == 0 || s.Name == "" }

// stacksWith reports whether o can join s in one slot, as BDS matches
// stacks: same item, aux value, block, data and blocks it may be placed on and break in adventure.
func (s ItemStack) stacksWith(o ItemStack) bool {
	return s.Name == o.Name && s.Meta == o.Meta && sameBlock(s.Block, o.Block) && tagsEqual(s.Tag, o.Tag) &&
		slices.Equal(s.CanPlaceOn(), o.CanPlaceOn()) && slices.Equal(s.CanDestroy(), o.CanDestroy())
}

// sameBlock reports whether two saved blocks are the same block in the same state. The
// version they were saved by does not count: an item from an older or a BDS world is the
// same as one made today.
func sameBlock(a, b map[string]any) bool {
	return (a == nil) == (b == nil) && a[nbtkey.BlockName] == b[nbtkey.BlockName] &&
		reflect.DeepEqual(a[nbtkey.States], b[nbtkey.States])
}

// tagsEqual reports whether two tags are the same. Held items (player_helditems.go) are the same
// only as the same holder, which is changed from another goroutine and never compared deeply.
func tagsEqual(a, b map[string]any) bool {
	ha, hb := tagHolder(a), tagHolder(b)
	pa, pb := pagesHolder(a), pagesHolder(b)
	if ha == nil && hb == nil && pa == nil && pb == nil {
		return reflect.DeepEqual(a, b)
	}
	if !sameHeld(ha, hb) || !sameHeld(pa, pb) || len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if k == nbtkey.Items && ha != nil || k == nbtkey.Pages && pa != nil {
			continue
		}
		if w, ok := b[k]; !ok || !reflect.DeepEqual(v, w) {
			return false
		}
	}
	return true
}

// itemFromNBT reads an item as BDS saves it. An empty compound or a zero
// count is an empty slot.
func itemFromNBT(m map[string]any) ItemStack {
	name := savedItemName(m)
	count, _ := m[nbtkey.Count].(uint8)
	if name == "" || count == 0 {
		return ItemStack{}
	}
	s := ItemStack{Name: name, Count: count, saved: map[string]any{}}
	s.Meta, _ = m[nbtkey.Damage].(int16)
	s.Block, _ = m[nbtkey.Block].(map[string]any)
	s.Tag, _ = m[nbtkey.Tag].(map[string]any)
	s.Tag = packItems(s.Tag)
	s.upgrade(m)
	s.fixAux()
	s.readStored()
	for k, v := range m {
		switch k {
		case nbtkey.Name, nbtkey.Count, nbtkey.Damage, nbtkey.Block, nbtkey.Tag, nbtkey.Slot, oldItemID, oldEggIdentifier:
		default:
			s.saved[k] = v
		}
	}
	return s
}

// savedDurability is every item's durability, for items that are read without a Host.
var savedDurability = sync.OnceValue(func() map[string]data.Durability {
	b, err := data.BreakPlaceData()
	if err != nil {
		return nil // a server does not start without the table (setUpGameplay)
	}
	return b.Items
})

// fixAux corrects the aux value of an item just read, as BDS does on load. Old worlds keep
// the wear of a tool or a piece of armour in its aux value: it moves to the Damage tag,
// unless the item has one. An aux value that stands for any becomes 0.
func (s *ItemStack) fixAux() {
	if s.Meta == 0 {
		return
	}
	if s.Meta == anyAux {
		s.Meta = 0
		return
	}
	if _, ok := s.Tag[nbtkey.Damage]; ok {
		return
	}
	if most := int32(savedDurability()[s.Name].MaxDamage); most > 0 { //nolint:gosec // a durability is small
		if s.Meta > 0 {
			*s = withDamage(*s, min(int32(s.Meta), most))
		}
		s.Meta = 0
	}
}

// bare returns the stack without a network ID and without the saved fields Helix does not
// use, as an item made anew.
func (s ItemStack) bare() ItemStack {
	s.netID, s.saved = 0, nil
	return s
}

// nbt returns the item as BDS saves it: an empty slot in a list with slot
// numbers is BDS's empty item, elsewhere an empty compound.
func (s ItemStack) nbt(slot int, withSlot bool) map[string]any {
	if s.Empty() {
		if !withSlot {
			return map[string]any{}
		}
		return map[string]any{nbtkey.Count: uint8(0), nbtkey.Damage: int16(0), nbtkey.Name: "", nbtkey.Slot: uint8(slot), nbtkey.WasPickedUp: uint8(0)} //nolint:gosec // slots are small
	}
	m := maps.Clone(s.saved)
	if m == nil {
		m = map[string]any{nbtkey.WasPickedUp: uint8(0)}
	}
	m[nbtkey.Name], m[nbtkey.Count], m[nbtkey.Damage] = s.Name, s.Count, s.Meta
	if s.Block != nil {
		m[nbtkey.Block] = s.Block
	}
	if tag := s.savedTag(); tag != nil {
		m[nbtkey.Tag] = tag
	}
	if withSlot {
		m[nbtkey.Slot] = uint8(slot) //nolint:gosec // slots are small
	}
	return m
}

// shownNBT is the item in its saved form as a client is shown it in a block entity's data
// (a frame, shelf, pot...): without book pages, and what it holds (a box's items, a bundle's)
// without pages at any depth, as networkShown sends it. Helix's own rule, beyond BDS, which
// sends the saved item whole: a frame holding a box of books would be a megabyte in every
// chunk sent.
func (s ItemStack) shownNBT() map[string]any {
	m := s.nbt(0, false)
	if s.Empty() {
		return m
	}
	tag := maps.Clone(s.networkTag(false))
	delete(tag, nbtkey.BundleID)
	if !s.storedEmpty() {
		if tag == nil {
			tag = map[string]any{}
		}
		list := make([]any, 0, len(s.stored))
		for i, it := range s.stored {
			if !it.Empty() {
				shown := it.shownNBT()
				shown[nbtkey.Slot] = uint8(i) //nolint:gosec // bundle slots are few
				list = append(list, shown)
			}
		}
		tag[nbtkey.StorageContent], tag[nbtkey.BundleWeight] = list, s.storedWeight
	}
	if len(tag) == 0 {
		delete(m, nbtkey.Tag)
	} else {
		m[nbtkey.Tag] = tag
	}
	return m
}

// network returns the stack as the client gets it in the player's own slots. An item
// the registry no longer has is sent as nothing.
func (s ItemStack) network(reg *registry.Registry) protocol.ItemInstance {
	return s.networkAs(reg, true)
}

// networkShown returns the stack as a client gets it anywhere but its own slots (a
// chest's window, another player's hand, an item on the ground): without book pages,
// which only a book in the player's own slots can be read from (networkTag).
func (s ItemStack) networkShown(reg *registry.Registry) protocol.ItemInstance {
	return s.networkAs(reg, false)
}

// networkAs is network or networkShown, by own.
func (s ItemStack) networkAs(reg *registry.Registry, own bool) protocol.ItemInstance {
	if s.Empty() {
		return protocol.ItemInstance{}
	}
	t, ok := reg.Items.ByName(s.Name)
	if !ok {
		return protocol.ItemInstance{}
	}
	st := protocol.ItemStack{
		ItemType: protocol.ItemType{NetworkID: int32(t.ID), MetadataValue: uint32(uint16(s.Meta))},
		Count:    uint16(s.Count), NBTData: s.networkTag(own),
		CanBePlacedOn: s.CanPlaceOn(), CanBreak: s.CanDestroy(),
	}
	if s.Block != nil {
		name, _ := s.Block[nbtkey.BlockName].(string)
		states, _ := s.Block[nbtkey.States].(map[string]any)
		if id, ok := reg.Blocks.StateID(name, states); ok {
			st.BlockRuntimeID = int32(reg.Blocks.Hash(id)) //nolint:gosec // hashes are sent as int32
		}
	}
	return protocol.ItemInstance{StackNetworkID: s.netID, Stack: st}
}

// itemFromNetwork reads a stack the server itself sent (the creative
// inventory), never one a client sent.
func itemFromNetwork(reg *registry.Registry, st protocol.ItemStack) ItemStack {
	t, ok := reg.Items.ByID(int16(st.NetworkID)) //nolint:gosec // network IDs are int16
	if !ok || st.Count == 0 {
		return ItemStack{}
	}
	s := ItemStack{Name: t.Name, Meta: int16(st.MetadataValue), Count: uint8(min(st.Count, 255))} //nolint:gosec // aux values are int16
	// An empty tag is no tag: items are told apart by their tags.
	if len(st.NBTData) != 0 {
		s.Tag = maps.Clone(st.NBTData)
	}
	if st.BlockRuntimeID != 0 {
		if id, ok := reg.Blocks.HashToRuntimeID(uint32(st.BlockRuntimeID)); ok { //nolint:gosec // hashes are sent as int32
			s.Block = map[string]any{nbtkey.BlockName: reg.Blocks.Name(id), nbtkey.States: reg.Blocks.States(id), nbtkey.Version: reg.Blocks.Version(id)}
		}
	}
	return s
}

// maxStack returns how many of the stack's item fit in one slot.
func (s ItemStack) maxStack(reg *registry.Registry) uint8 {
	if t, ok := reg.Items.ByName(s.Name); ok {
		return t.MaxStack
	}
	return 0
}

// shownList is items as a block entity's data shows them, slot by slot (shownNBT).
func shownList(items []ItemStack) []any {
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it.shownNBT()
	}
	return out
}
