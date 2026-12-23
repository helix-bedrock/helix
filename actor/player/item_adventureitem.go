package player

import (
	"slices"
	"strings"

	"github.com/helix-bedrock/world/nbtkey"
)

// CanPlaceOn is the blocks an adventure player may use the item on.
func (s ItemStack) CanPlaceOn() []string { return s.blockList(nbtkey.CanPlaceOn) }

// CanDestroy is the blocks an adventure player may break holding the item.
func (s ItemStack) CanDestroy() []string { return s.blockList(nbtkey.CanDestroy) }

// WithCanPlaceOn returns the stack with its can_place_on list set to blocks; none removes it.
func (s ItemStack) WithCanPlaceOn(blocks []string) ItemStack {
	return s.withBlockList(nbtkey.CanPlaceOn, blocks)
}

// WithCanDestroy returns the stack with its can_destroy list set to blocks; none removes it.
func (s ItemStack) WithCanDestroy(blocks []string) ItemStack {
	return s.withBlockList(nbtkey.CanDestroy, blocks)
}

// blockList reads a saved list of block names.
func (s ItemStack) blockList(key string) []string {
	switch v := s.saved[key].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if name, ok := e.(string); ok {
				out = append(out, name)
			}
		}
		return out
	}
	return nil
}

// withBlockList sets a saved list of block names. saved is replaced, never changed in place:
// copies of the stack share it.
func (s ItemStack) withBlockList(key string, blocks []string) ItemStack {
	saved := make(map[string]any, len(s.saved)+1)
	for k, v := range s.saved {
		saved[k] = v
	}
	if len(blocks) == 0 {
		delete(saved, key)
	} else {
		list := make([]any, len(blocks))
		for i, b := range blocks {
			list[i] = b
		}
		saved[key] = list
	}
	s.saved = saved
	return s
}

// listsBlock reports whether list names the block called name; names without a namespace
// are minecraft's.
func listsBlock(list []string, name string) bool {
	return slices.ContainsFunc(list, func(b string) bool {
		if !strings.Contains(b, ":") {
			b = "minecraft:" + b
		}
		return b == name
	})
}

// ItemLock is how an item is locked (BDS's item_lock component, kept in the item's
// "minecraft:item_lock" tag).
type ItemLock uint8

// The item locks.
const (
	// ItemUnlocked is no lock.
	ItemUnlocked ItemLock = 0
	// ItemLockedInSlot keeps the item in its slot.
	ItemLockedInSlot ItemLock = itemLockInSlot
	// ItemLockedInInventory keeps the item in the player's own slots.
	ItemLockedInInventory ItemLock = itemLockInInventory
)

// Lock is how the item is locked.
func (s ItemStack) Lock() ItemLock {
	switch v := s.Tag[nbtkey.ItemLock].(type) {
	case uint8:
		return ItemLock(v)
	case int32:
		return ItemLock(v) //nolint:gosec // only ever a byte's value
	}
	return ItemUnlocked
}

// WithLock returns the stack locked as l; ItemUnlocked removes the lock.
func (s ItemStack) WithLock(l ItemLock) ItemStack {
	if l == ItemUnlocked {
		return withTag(s, nbtkey.ItemLock, nil)
	}
	return withTag(s, nbtkey.ItemLock, uint8(l))
}

// KeptOnDeath reports whether the item stays with a player who dies (BDS's keep_on_death): its
// tag is a byte other than 0.
func (s ItemStack) KeptOnDeath() bool {
	keep, _ := s.Tag[nbtkey.KeepOnDeath].(uint8)
	return keep != 0
}

// WithKeepOnDeath returns the stack kept on death or not.
func (s ItemStack) WithKeepOnDeath(keep bool) ItemStack {
	if !keep {
		return withTag(s, nbtkey.KeepOnDeath, nil)
	}
	return withTag(s, nbtkey.KeepOnDeath, uint8(1))
}
