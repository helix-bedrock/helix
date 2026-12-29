package item

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/nbtkey"
)

// storageFullWeight is what a full stack of any item weighs: one item weighs this
// divided by its stack size.
const storageFullWeight = 64

// readStored takes a loaded item's saved contents out of its tag.
func (s *Stack) readStored() {
	list, hasList := s.Tag[nbtkey.StorageContent].([]any)
	weight, hasWeight := s.Tag[nbtkey.BundleWeight]
	_, hasID := s.Tag[nbtkey.BundleID]
	if !hasList && !hasWeight && !hasID {
		return
	}
	tag := maps.Clone(s.Tag)
	delete(tag, nbtkey.StorageContent)
	delete(tag, nbtkey.BundleWeight)
	delete(tag, nbtkey.BundleID)
	if len(tag) == 0 {
		tag = nil
	}
	s.Tag = tag
	s.HoldsWeight, _ = weight.(int32)
	for i, e := range list {
		m, _ := e.(map[string]any)
		it := FromNBT(m)
		slot := i
		if v, ok := m[nbtkey.Slot].(uint8); ok {
			slot = int(v)
		}
		for len(s.Holds) <= slot {
			s.Holds = append(s.Holds, Stack{})
		}
		s.Holds[slot] = it
	}
}

// StoredEmpty reports whether the stack holds no items.
func (s Stack) StoredEmpty() bool {
	for _, it := range s.Holds {
		if !it.Empty() {
			return false
		}
	}
	return true
}

// Stored returns a copy of what a storage item holds, one entry a slot, empty slots
// included. Nil for an item that holds nothing.
func (s Stack) Stored() []Stack { return slices.Clone(s.Holds) }

// WithStored returns the stack holding items, its saved weight worked out.
func (s Stack) WithStored(reg *registry.Registry, items []Stack) Stack {
	s.Holds = items
	s.HoldsWeight = int32(StoredWeight(reg, items)) //nolint:gosec // at most a few hundred
	return s
}

// Weight is what a stack weighs in a storage item, as BDS does: a storage
// item weighs its StorageWeight plus what it holds, any other item its count times
// 64 / its stack size (whole numbers).
func (s Stack) Weight(reg *registry.Registry) int {
	if s.Empty() {
		return 0
	}
	t, ok := reg.Items.ByName(s.Name)
	if !ok {
		return 0
	}
	if t.Storage != nil {
		return t.StorageWeight + StoredWeight(reg, s.Holds)
	}
	if t.MaxStack == 0 {
		return 0
	}
	return int(s.Count) * (storageFullWeight / int(t.MaxStack))
}

// StoredWeight is what a storage item's slots weigh together.
func StoredWeight(reg *registry.Registry, items []Stack) int {
	w := 0
	for _, it := range items {
		w += it.Weight(reg)
	}
	return w
}

// ShulkerBox reports whether a block or item is a shulker box of any colour. As BDS, these
// are kept out of a shulker box and out of every storage item.
func ShulkerBox(name string) bool {
	return name == blockname.UndyedShulkerBox || blockfamily.ShulkerBox.Has(name)
}

// StoreLimit is how many of s may go in a storage slot holding inSlot when the storage
// item already holds current weight, as BDS's DynamicContainerValidation: none of an
// empty, banned or not allowed item or a shulker box, nor of a storage item unless nesting is allowed and
// it has a weight, nor more than the weight left (the weight of one each); at most the
// slot's room.
func StoreLimit(reg *registry.Registry, rules *registry.ItemStorage, inSlot, s Stack, current int) int {
	if rules == nil || s.Empty() || ShulkerBox(s.Name) || slices.Contains(rules.Banned, s.Name) {
		return 0
	}
	if len(rules.Allowed) > 0 && !slices.Contains(rules.Allowed, s.Name) {
		return 0
	}
	t, ok := reg.Items.ByName(s.Name)
	if !ok {
		return 0
	}
	if t.Storage != nil && (!rules.Nested || t.StorageWeight == 0) {
		return 0
	}
	one := s
	one.Count = 1
	w := one.Weight(reg)
	left := rules.WeightLimit - current
	if w > left {
		return 0
	}
	room := int(t.MaxStack)
	if !inSlot.Empty() {
		if !inSlot.StacksWith(s) {
			return 0
		}
		room -= int(inSlot.Count)
	}
	if w == 0 {
		return max(room, 0)
	}
	return max(min(room, left/w), 0)
}
