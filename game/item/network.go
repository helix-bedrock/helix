package item

import (
	"maps"
	"math"
	"sync/atomic"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/hx"
	"github.com/helix-bedrock/world/nbtkey"
)

// Network returns the stack as the client gets it in the player's own slots. An item
// the registry no longer has is sent as nothing.
func (s Stack) Network(reg *registry.Registry) protocol.ItemInstance {
	return s.NetworkAs(reg, true)
}

// NetworkShown returns the stack as a client gets it anywhere but its own slots (a
// chest's window, another player's hand, an item on the ground): without book pages,
// which only a book in the player's own slots can be read from (networkTag).
func (s Stack) NetworkShown(reg *registry.Registry) protocol.ItemInstance {
	return s.NetworkAs(reg, false)
}

// NetworkAs is network or NetworkShown, by own. A stack whose data is over ClientDataLimit
// is sent without it (standIn): the server's stack keeps it.
func (s Stack) NetworkAs(reg *registry.Registry, own bool) protocol.ItemInstance {
	if s.Empty() {
		return protocol.ItemInstance{}
	}
	t, ok := reg.Items.ByName(s.Name)
	if !ok {
		return protocol.ItemInstance{}
	}
	tag, place, breaks := s.networkTag(own), s.CanPlaceOn(), s.CanDestroy()
	if !fitsLimit(tag, ClientDataLimit, place, breaks) {
		tag, place, breaks = nil, nil, nil
	}
	st := protocol.ItemStack{
		ItemType: protocol.ItemType{NetworkID: int32(t.ID), MetadataValue: uint32(uint16(s.Meta))},
		Count:    uint16(s.Count), NBTData: tag,
		CanBePlacedOn: place, CanBreak: breaks,
	}
	if s.Block != nil {
		name, _ := s.Block[nbtkey.BlockName].(string)
		states, _ := s.Block[nbtkey.States].(map[string]any)
		if id, ok := reg.Blocks.StateID(name, states); ok {
			st.BlockRuntimeID = int32(reg.Blocks.Hash(id)) //nolint:gosec // hashes are sent as int32
		}
	}
	return protocol.ItemInstance{StackNetworkID: s.NetID, Stack: st}
}

// networkTag is the tag as the client gets it: a storage item's ID added, what it holds
// sent apart, in its own window. Book pages go only with a book in the player's own
// slots (own), never with items inside another item (a shulker box's or a bundle's): the client
// reads a book only from its own slots, and its tooltips show titles, not pages. A box
// of full books is about a megabyte with them, so a chest of such boxes would be one
// packet of 28 MB. Helix's own rule, beyond BDS: the server's items keep everything.
func (s Stack) networkTag(own bool) map[string]any {
	if s.StorageID == 0 && (own && PagesIn(s.Tag) == nil || !HasPages(s.Tag)) && !holdsItems(s.Tag) {
		return s.Tag
	}
	tag := maps.Clone(s.Tag)
	if tag == nil {
		tag = map[string]any{}
	}
	if s.StorageID != 0 {
		tag[nbtkey.BundleID] = s.StorageID - 1
	}
	if own {
		tag = WithPages(tag)
	} else {
		delete(tag, nbtkey.Pages)
	}
	showHeld(tag)
	return tag
}

// FromNetwork reads a stack the server itself sent (the creative
// inventory), never one a client sent.
func FromNetwork(reg *registry.Registry, st protocol.ItemStack) Stack {
	t, ok := reg.Items.ByID(int16(st.NetworkID)) //nolint:gosec // network IDs are int16
	if !ok || st.Count == 0 {
		return Stack{}
	}
	s := Stack{Name: t.Name, Meta: int16(st.MetadataValue), Count: uint8(min(st.Count, 255))} //nolint:gosec // aux values are int16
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

// ShownNBT is the item in its saved form as a client is shown it in a block entity's data
// (a frame, shelf, pot...): without book pages, and what it holds (a box's items, a bundle's)
// without pages at any depth, as NetworkShown sends it. Helix's own rule, beyond BDS, which
// sends the saved item whole: a frame holding a box of books would be a megabyte in every
// chunk sent. Over ClientDataLimit it is the stand-in's (ClientNBT).
func (s Stack) ShownNBT() map[string]any {
	m := s.NBT(0, false)
	if s.Empty() {
		return m
	}
	tag := maps.Clone(s.networkTag(false))
	delete(tag, nbtkey.BundleID)
	if !s.StoredEmpty() {
		if tag == nil {
			tag = map[string]any{}
		}
		list := make([]any, 0, len(s.Holds))
		for i, it := range s.Holds {
			if !it.Empty() {
				shown := it.ShownNBT()
				shown[nbtkey.Slot] = uint8(i) //nolint:gosec // bundle slots are few
				list = append(list, shown)
			}
		}
		tag[nbtkey.StorageContent], tag[nbtkey.BundleWeight] = list, s.HoldsWeight
	}
	if len(tag) == 0 {
		delete(m, nbtkey.Tag)
	} else {
		m[nbtkey.Tag] = tag
	}
	return clientNBT(s, m)
}

// ShownList is items as a block entity's data shows them, slot by slot (ShownNBT).
func ShownList(items []Stack) []any {
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it.ShownNBT()
	}
	return out
}

// HasPages reports whether a tag holds book pages.
func HasPages(tag map[string]any) bool {
	_, ok := tag[nbtkey.Pages]
	_, ref := tag[hx.PagesRefTag]
	return ok || ref
}

// holdsItems reports whether a tag holds saved items: a shulker box item's Items, or a
// storage item's (a bundle's) contents as saved inside another item.
func holdsItems(tag map[string]any) bool {
	for _, key := range heldItemTags {
		switch tag[key].(type) {
		case []any, nbt.Raw, *Contents:
			return true
		}
	}
	return false
}

// heldItemTags are the tags saved items are held under.
var heldItemTags = [...]string{nbtkey.Items, nbtkey.StorageContent}

// showHeld replaces the saved items a tag holds with what the client gets of them
// (ShownItems). The tag must be the caller's own copy.
func showHeld(tag map[string]any) {
	for _, key := range heldItemTags {
		if list, ok := ShownItems(tag[key]); ok {
			tag[key] = list
		}
	}
}

// shownItems is a list of saved items as the client gets it inside another item: each
// without book pages, and so on down, through shulker boxes and bundles alike.
func shownItems(list []any) []any {
	out := make([]any, len(list))
	for i, v := range list {
		if m, ok := v.(map[string]any); ok {
			out[i] = shownCompound(m)
			continue
		}
		out[i] = v
	}
	return out
}

// shownCompound is one saved item without its book pages, the rest shared.
func shownCompound(m map[string]any) map[string]any {
	t, ok := m[nbtkey.Tag].(map[string]any)
	if !ok || !HasPages(t) && !holdsItems(t) {
		return m
	}
	tag := maps.Clone(t)
	delete(tag, nbtkey.Pages)
	delete(tag, hx.PagesRefTag)
	showHeld(tag)
	out := maps.Clone(m)
	out[nbtkey.Tag] = tag
	return out
}

// ShownItems is an item list of a tag as the client gets it: without book pages at any depth.
func ShownItems(v any) (any, bool) {
	switch l := v.(type) {
	case []any:
		return shownItems(l), true
	case nbt.Raw:
		out, err := l.ValueWithout(isPagesTag)
		if err != nil {
			return []any{}, true
		}
		return out, true
	case *Contents:
		if l.shown.IsZero() {
			return []any{}, true
		}
		out, err := l.shown.Value()
		if err != nil {
			return []any{}, true
		}
		return out, true
	}
	return nil, false
}

// isPagesTag reports whether a tag name is a book's pages.
func isPagesTag(name string) bool { return name == nbtkey.Pages || name == hx.PagesRefTag }

// NetIDs hands out the numbers clients name stacks, offers and the like by. They are always above
// zero, since 0 names nothing and a client's own requests are the numbers below it: after the
// largest number it goes on at 1 again. A number is only ever compared with what is in the slot it
// was given for, so one that comes round again elsewhere names nothing wrong. The zero value starts
// at 1. Safe for use by several goroutines.
type NetIDs struct {
	// last counts the numbers handed out; the ID is its lower 31 bits.
	last atomic.Uint32
}

// Next is the next ID.
func (n *NetIDs) Next() int32 {
	for {
		if id := int32(n.last.Add(1) & math.MaxInt32); id != 0 { //nolint:gosec // 31 bits
			return id
		}
	}
}

// Last is the ID handed out last, 0 if there was none.
func (n *NetIDs) Last() int32 { return int32(n.last.Load() & math.MaxInt32) } //nolint:gosec // 31 bits

// StartAfter has the IDs go on after id.
func (n *NetIDs) StartAfter(id int32) { n.last.Store(uint32(id)) } //nolint:gosec // the ID's bits
