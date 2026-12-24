package item

import (
	"slices"

	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/world/nbtkey"
)

// CanPlaceOn is the blocks an adventure player may use the item on.
func (s Stack) CanPlaceOn() []string { return s.blockList(nbtkey.CanPlaceOn) }

// CanDestroy is the blocks an adventure player may break holding the item.
func (s Stack) CanDestroy() []string { return s.blockList(nbtkey.CanDestroy) }

// WithCanPlaceOn returns the stack with its can_place_on list set to blocks; none removes it.
func (s Stack) WithCanPlaceOn(blocks []string) Stack {
	return s.withBlockList(nbtkey.CanPlaceOn, blocks)
}

// WithCanDestroy returns the stack with its can_destroy list set to blocks; none removes it.
func (s Stack) WithCanDestroy(blocks []string) Stack {
	return s.withBlockList(nbtkey.CanDestroy, blocks)
}

// blockList reads a saved list of block names.
func (s Stack) blockList(key string) []string {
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
func (s Stack) withBlockList(key string, blocks []string) Stack {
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

// ListsBlock reports whether list names the block called name; names without a namespace
// are minecraft's.
func ListsBlock(list []string, name string) bool {
	return slices.ContainsFunc(list, func(b string) bool {
		return identifier.Full(b) == name
	})
}

// Lock is how an item is locked (BDS's item_lock component, kept in the item's
// "minecraft:item_lock" tag).
type Lock uint8

// The item locks.
const (
	// Unlocked is no lock.
	Unlocked Lock = 0
	// LockedInSlot keeps the item in its slot.
	LockedInSlot Lock = 1
	// LockedInInventory keeps the item in the player's own slots.
	LockedInInventory Lock = 2
)

// Lock is how the item is locked.
func (s Stack) Lock() Lock {
	switch v := s.Tag[nbtkey.ItemLock].(type) {
	case uint8:
		return Lock(v)
	case int32:
		return Lock(v) //nolint:gosec // only ever a byte's value
	}
	return Unlocked
}

// WithLock returns the stack locked as l; Unlocked removes the lock.
func (s Stack) WithLock(l Lock) Stack {
	if l == Unlocked {
		return s.WithTag(nbtkey.ItemLock, nil)
	}
	return s.WithTag(nbtkey.ItemLock, uint8(l))
}

// KeptOnDeath reports whether the item stays with a player who dies (BDS's keep_on_death): its
// tag is a byte other than 0.
func (s Stack) KeptOnDeath() bool {
	keep, _ := s.Tag[nbtkey.KeepOnDeath].(uint8)
	return keep != 0
}

// WithKeepOnDeath returns the stack kept on death or not.
func (s Stack) WithKeepOnDeath(keep bool) Stack {
	if !keep {
		return s.WithTag(nbtkey.KeepOnDeath, nil)
	}
	return s.WithTag(nbtkey.KeepOnDeath, uint8(1))
}
