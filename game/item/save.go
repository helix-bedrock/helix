package item

import (
	"maps"
	"sync"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/world/nbtkey"
)

// FromNBT reads an item as BDS saves it. An empty compound or a zero
// count is an empty slot.
func FromNBT(m map[string]any) Stack {
	name := savedItemName(m)
	count, _ := m[nbtkey.Count].(uint8)
	if name == "" || count == 0 {
		return Stack{}
	}
	s := Stack{Name: name, Count: count, saved: map[string]any{}}
	s.Meta, _ = m[nbtkey.Damage].(int16)
	s.Block, _ = m[nbtkey.Block].(map[string]any)
	s.Tag, _ = m[nbtkey.Tag].(map[string]any)
	s.Tag = packItems(s.Tag)
	s.upgrade(m)
	s.fixAux()
	s.addLoadedTag()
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

// AnyAux is an item descriptor's aux when it names none.
const AnyAux int16 = 0x7FFF

// fixAux corrects the aux value of an item just read, as BDS does on load: the wear it gives is at
// most the item's durability.
func (s *Stack) fixAux() {
	if s.WearFromAux() {
		*s = s.WithDamage(min(s.Damage(), int32(savedDurability()[s.Name].MaxDamage))) //nolint:gosec // a durability is small
	}
}

// WearFromAux corrects the aux value of an item just read or made by a command. Old worlds and
// commands give the wear of a tool or a piece of armour as its aux value: it moves to the Damage tag,
// unless the item has one, and true is returned. An aux value that stands for any becomes 0.
func (s *Stack) WearFromAux() bool {
	if s.Meta == 0 {
		return false
	}
	if s.Meta == AnyAux {
		s.Meta = 0
		return false
	}
	if _, ok := s.Tag[nbtkey.Damage]; ok || savedDurability()[s.Name].MaxDamage <= 0 {
		return false
	}
	worn := s.Meta > 0
	if worn {
		*s = s.WithDamage(int32(s.Meta))
	}
	s.Meta = 0
	return worn
}

// NBT returns the item as BDS saves it: an empty slot in a list with slot
// numbers is BDS's empty item, elsewhere an empty compound.
func (s Stack) NBT(slot int, withSlot bool) map[string]any {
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

// savedTag is the tag as BDS saves it: a storage item's contents and weight added, its
// runtime ID left out.
func (s Stack) savedTag() map[string]any {
	if s.StoredEmpty() {
		return savedTagOf(s.Tag)
	}
	tag := maps.Clone(savedTagOf(s.Tag))
	if tag == nil {
		tag = map[string]any{}
	}
	list := make([]any, 0, len(s.Holds))
	for i, it := range s.Holds {
		if !it.Empty() {
			list = append(list, it.NBT(i, true))
		}
	}
	tag[nbtkey.StorageContent] = list
	tag[nbtkey.BundleWeight] = s.HoldsWeight
	return tag
}

// savedTagOf is tag as saved: every holder in it turned into its list or its reference.
// The tag passed is not changed.
func savedTagOf(tag map[string]any) map[string]any {
	items, pages := ContentsIn(tag), PagesIn(tag)
	if items == nil && pages == nil {
		return tag
	}
	tag = maps.Clone(tag)
	for _, h := range [...]*Contents{items, pages} {
		if h == nil {
			continue
		}
		delete(tag, h.listTag())
		if key, v := h.Saved(); key != "" {
			tag[key] = v
		}
	}
	return tag
}

// Compounds reads an NBT list of compounds, decoding one kept as a Raw (packItems).
func Compounds(v any) []map[string]any {
	l, _ := Unpacked(v).([]any)
	out := make([]map[string]any, 0, len(l))
	for _, x := range l {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
