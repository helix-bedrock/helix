package player

import "github.com/helix-bedrock/helix/game/item"

// ItemStack is a stack of items the server holds, [item.Stack]. The client only ever sees
// copies; what it says it holds is never read back.
type ItemStack = item.Stack

// EnchantLevel is an enchantment and its level on an item, [item.Enchant].
type EnchantLevel = item.Enchant

// ItemContents stores big contents of items on their own, [item.Store].
type ItemContents = item.Store

// ItemLock is how an item is locked, [item.Lock].
type ItemLock = item.Lock

// The item locks.
const (
	// ItemUnlocked is no lock.
	ItemUnlocked = item.Unlocked
	// ItemLockedInSlot keeps the item in its slot.
	ItemLockedInSlot = item.LockedInSlot
	// ItemLockedInInventory keeps the item in the player's own slots.
	ItemLockedInInventory = item.LockedInInventory
)

// loadedItem is a saved item read back with a network ID, its big contents handed to the
// writer. Every holder of items loads through it.
func (s *Host) loadedItem(m map[string]any) ItemStack {
	st := withID(item.FromNBT(m), s.nextStackID)
	s.held.OffloadStack(st)
	return st
}

// withID gives a stack that is not empty a new network ID from ids.
func withID(s ItemStack, ids func() int32) ItemStack {
	if !s.Empty() {
		s.NetID = ids()
	}
	return s
}

// freshStack gives a stack a new network ID, or clears it if it is empty.
func (s *Host) freshStack(it ItemStack) ItemStack {
	if it.Empty() {
		return ItemStack{}
	}
	it.NetID = s.nextStackID()
	return it
}

// cloneTag copies a tag so a change does not reach other copies of the stack.
func cloneTag(tag map[string]any) map[string]any {
	out := make(map[string]any, len(tag)+1)
	for k, v := range tag {
		out[k] = v
	}
	return out
}

// splitOne is one item of s as a stack of its own. Its tags are copied, not shared: the
// item left in the hand is worn and renamed in place, and that must not change the one on
// the stand.
func splitOne(s ItemStack) ItemStack {
	s.Count = 1
	if s.Tag != nil {
		s.Tag = cloneNBT(s.Tag)
	}
	return s
}

// cloneNBT deep copies an NBT compound: nested compounds and lists are copied too.
func cloneNBT(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneNBTValue(v)
	}
	return out
}

// cloneNBTValue deep copies one NBT value; numbers and strings are values already.
func cloneNBTValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return cloneNBT(t)
	case []any:
		l := make([]any, len(t))
		for i, x := range t {
			l[i] = cloneNBTValue(x)
		}
		return l
	case []map[string]any:
		l := make([]map[string]any, len(t))
		for i, x := range t {
			l[i] = cloneNBT(x)
		}
		return l
	case []int32:
		return append([]int32(nil), t...)
	case []byte:
		return append([]byte(nil), t...)
	case []int64:
		return append([]int64(nil), t...)
	}
	return v
}
