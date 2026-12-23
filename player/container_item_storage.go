package player

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/world/hx"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"
)

// Storage items are items that hold items, as a bundle does. Any item whose definition
// has minecraft:storage_item is one ([registry.ItemType.Storage]); the rules below are
// BDS 1.26.60's, read from its DynamicContainerValidation, and the packets are what BDS
// sends a real client (runtime dump, 2026-11-11).
//
// What one holds lives in its stack (ItemStack.stored), so it moves, drops, saves and is
// worked on by requests with the stack. The client names one by its dynamic container ID
// (BDS's "bundle_id" tag), which the server gives it once it is in a player's slots or in a
// container a player opens.
const (
	// storageWindow is the window BDS sends storage items' slots in (the registry
	// window).
	storageWindow = 125
	// storageFullWeight is what a full stack of any item weighs: one item weighs this
	// divided by its stack size.
	storageFullWeight = 64
)

// readStored takes a loaded item's saved contents out of its tag.
func (s *ItemStack) readStored() {
	list, hasList := s.Tag[nbtkey.StorageContent].([]any)
	_, hasWeight := s.Tag[nbtkey.BundleWeight]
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
	for i, e := range list {
		m, _ := e.(map[string]any)
		it := itemFromNBT(m)
		slot := i
		if v, ok := m[nbtkey.Slot].(uint8); ok {
			slot = int(v)
		}
		for len(s.stored) <= slot {
			s.stored = append(s.stored, ItemStack{})
		}
		s.stored[slot] = it
	}
}

// savedTag is the tag as BDS saves it: a storage item's contents and weight added, its
// runtime ID left out.
func (s ItemStack) savedTag() map[string]any {
	if s.storedEmpty() {
		return savedTagOf(s.Tag)
	}
	tag := maps.Clone(savedTagOf(s.Tag))
	if tag == nil {
		tag = map[string]any{}
	}
	list := make([]any, 0, len(s.stored))
	for i, it := range s.stored {
		if !it.Empty() {
			list = append(list, it.nbt(i, true))
		}
	}
	tag[nbtkey.StorageContent] = list
	tag[nbtkey.BundleWeight] = s.storedWeight
	return tag
}

// networkTag is the tag as the client gets it: a storage item's ID added, what it holds
// sent apart, in its own window. Book pages go only with a book in the player's own
// slots (own), never with items inside another item (a shulker box's or a bundle's): the client
// reads a book only from its own slots, and its tooltips show titles, not pages. A box
// of full books is about a megabyte with them, so a chest of such boxes would be one
// packet of 28 MB. Helix's own rule, beyond BDS: the server's items keep everything.
func (s ItemStack) networkTag(own bool) map[string]any {
	if s.storageID == 0 && (own && pagesHolder(s.Tag) == nil || !hasPages(s.Tag)) && !holdsItems(s.Tag) {
		return s.Tag
	}
	tag := maps.Clone(s.Tag)
	if tag == nil {
		tag = map[string]any{}
	}
	if s.storageID != 0 {
		tag[nbtkey.BundleID] = s.storageID - 1
	}
	if own {
		tag = withPages(tag)
	} else {
		delete(tag, nbtkey.Pages)
	}
	showHeld(tag)
	return tag
}

// hasPages reports whether a tag holds book pages.
func hasPages(tag map[string]any) bool {
	_, ok := tag[nbtkey.Pages]
	_, ref := tag[hx.PagesRefTag]
	return ok || ref
}

// holdsItems reports whether a tag holds saved items: a shulker box item's Items, or a
// storage item's (a bundle's) contents as saved inside another item.
func holdsItems(tag map[string]any) bool {
	for _, key := range heldItemTags {
		switch tag[key].(type) {
		case []any, nbt.Raw, *heldItems:
			return true
		}
	}
	return false
}

// heldItemTags are the tags saved items are held under.
var heldItemTags = [...]string{nbtkey.Items, nbtkey.StorageContent}

// showHeld replaces the saved items a tag holds with what the client gets of them
// (shownItemsOf). The tag must be the caller's own copy.
func showHeld(tag map[string]any) {
	for _, key := range heldItemTags {
		if list, ok := shownItemsOf(tag[key]); ok {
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
	if !ok || !hasPages(t) && !holdsItems(t) {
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

// storedEmpty reports whether the stack holds no items.
func (s ItemStack) storedEmpty() bool {
	for _, it := range s.stored {
		if !it.Empty() {
			return false
		}
	}
	return true
}

// Stored returns a copy of what a storage item holds, one entry a slot, empty slots
// included. Nil for an item that holds nothing.
func (s ItemStack) Stored() []ItemStack { return slices.Clone(s.stored) }

// withStored returns the stack holding items, its saved weight worked out.
func (s ItemStack) withStored(reg *registry.Registry, items []ItemStack) ItemStack {
	s.stored = items
	s.storedWeight = int32(storedWeight(reg, items)) //nolint:gosec // at most a few hundred
	return s
}

// itemWeight is what a stack weighs in a storage item, as BDS does: a storage
// item weighs its StorageWeight plus what it holds, any other item its count times
// 64 / its stack size (whole numbers).
func itemWeight(reg *registry.Registry, s ItemStack) int {
	if s.Empty() {
		return 0
	}
	t, ok := reg.Items.ByName(s.Name)
	if !ok {
		return 0
	}
	if t.Storage != nil {
		return t.StorageWeight + storedWeight(reg, s.stored)
	}
	if t.MaxStack == 0 {
		return 0
	}
	return int(s.Count) * (storageFullWeight / int(t.MaxStack))
}

// storedWeight is what a storage item's slots weigh together.
func storedWeight(reg *registry.Registry, items []ItemStack) int {
	w := 0
	for _, it := range items {
		w += itemWeight(reg, it)
	}
	return w
}

// storeLimit is how many of s may go in a storage slot holding inSlot when the storage
// item already holds current weight, as BDS's DynamicContainerValidation: none of an
// empty, banned or not allowed item, nor of a storage item unless nesting is allowed and
// it has a weight, nor more than the weight left (the weight of one each); at most the
// slot's room.
func storeLimit(reg *registry.Registry, rules *registry.ItemStorage, inSlot, s ItemStack, current int) int {
	if rules == nil || s.Empty() || slices.Contains(rules.Banned, s.Name) {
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
	w := itemWeight(reg, one)
	left := rules.WeightLimit - current
	if w > left {
		return 0
	}
	room := int(t.MaxStack)
	if !inSlot.Empty() {
		if !inSlot.stacksWith(s) {
			return 0
		}
		room -= int(inSlot.Count)
	}
	if w == 0 {
		return max(room, 0)
	}
	return max(min(room, left/w), 0)
}

// storageWork is a request's copy of what one storage item holds.
type storageWork struct {
	id    int32
	rules *registry.ItemStorage
	items []ItemStack
}

// storageOwner finds the stack with dynamic container id in the player's items: its
// inventory, offhand, UI slots (the cursor) and the open container's slots.
func storageOwner(inv *playerItems, id int32) *ItemStack {
	for _, l := range [][]ItemStack{inv.main[:], inv.offhand[:], inv.ui[:], inv.armor[:], inv.open} {
		for i := range l {
			if l[i].storageID == id+1 && !l[i].Empty() {
				return &l[i]
			}
		}
	}
	return nil
}

// storageSlot resolves a slot of the storage item the client names by its dynamic
// container ID, in the request's copy.
func (p *Player) storageSlot(info protocol.StackRequestSlotInfo) (slotRef, bool) {
	r := slotRef{container: info.Container.ContainerID, slot: info.Slot, kind: protocol.ContainerDynamic}
	id, ok := info.Container.DynamicContainerID.Value()
	if !ok {
		return r, false
	}
	w := p.requests.storageWork(p.s.reg, int32(id)) //nolint:gosec // IDs are small
	if w == nil || int(info.Slot) >= len(w.items) {
		return r, false
	}
	r.dynamic = w.id + 1
	r.stack = &w.items[info.Slot]
	return r, true
}

// storageWork returns the request's copy of storage item id's slots, making it from the
// work items on first use. Nil if the player has no such item.
func (st *requestState) storageWork(reg *registry.Registry, id int32) *storageWork {
	for i := range st.storage {
		if st.storage[i].id == id {
			return &st.storage[i]
		}
	}
	owner := storageOwner(&st.work, id)
	if owner == nil {
		return nil
	}
	t, ok := reg.Items.ByName(owner.Name)
	if !ok || t.Storage == nil {
		return nil
	}
	items := make([]ItemStack, max(t.Storage.Slots, len(owner.stored)))
	copy(items, owner.stored)
	st.storage = append(st.storage, storageWork{id: id, rules: t.Storage, items: items})
	return &st.storage[len(st.storage)-1]
}

// storageAccepts applies the storage rules to putting s in a storage slot of the
// request: the slot's own stack is replaced unless s joins it.
func (p *Player) storageAccepts(r slotRef, s ItemStack) bool {
	var w *storageWork
	for i := range p.requests.storage {
		if p.requests.storage[i].id+1 == r.dynamic {
			w = &p.requests.storage[i]
		}
	}
	if w == nil {
		return false
	}
	reg := p.s.reg
	current, inSlot := storedWeight(reg, w.items), *r.stack
	if !inSlot.Empty() && !inSlot.stacksWith(s) {
		current -= itemWeight(reg, inSlot)
		inSlot = ItemStack{}
	}
	return int(s.Count) <= storeLimit(reg, w.rules, inSlot, s, current)
}

// commitStorage writes the request's storage copies into their items in the work copy.
// False if a storage item ended up inside itself, which refuses the request.
func (p *Player) commitStorage() bool {
	st := &p.requests
	for _, w := range st.storage {
		for _, it := range w.items {
			if it.storageID == w.id+1 {
				return false
			}
		}
		owner := storageOwner(&st.work, w.id)
		if owner == nil {
			// The item left the player's slots in the same request.
			return false
		}
		if heldOver(w.items, owner.stored) {
			return false
		}
		*owner = owner.withStored(p.s.reg, w.items)
	}
	return true
}

// storageStack is what a storage slot a request touched holds once it is done.
func (p *Player) storageStack(r slotRef) ItemStack {
	owner := storageOwner(&p.inventory, r.dynamic-1)
	if owner == nil || int(r.slot) >= len(owner.stored) {
		return ItemStack{}
	}
	return owner.stored[r.slot]
}

// storageItem reports whether s is a storage item.
func (s *Host) storageItem(st ItemStack) bool {
	if st.Empty() {
		return false
	}
	t, ok := s.reg.Items.ByName(st.Name)
	return ok && t.Storage != nil
}

// numberStorage gives a storage item its dynamic container ID, and what it holds (loaded
// without one) stack IDs, as the client can only move stacks it can name. It reports
// whether the item had no container ID yet.
func (s *Host) numberStorage(st *ItemStack) bool {
	if !s.storageItem(*st) {
		return false
	}
	if slices.ContainsFunc(st.stored, func(it ItemStack) bool { return !it.Empty() && it.netID == 0 }) {
		// A new slice: stored is never changed in place.
		st.stored = slices.Clone(st.stored)
		for i := range st.stored {
			if it := &st.stored[i]; !it.Empty() && it.netID == 0 {
				it.netID = s.nextStackID()
			}
		}
	}
	if st.storageID != 0 {
		return false
	}
	st.storageID = s.storageIDs.Add(1)
	return true
}

// numberStorage numbers the storage item in a slot about to be sent, and reports whether
// there is one.
func (inv *Inventory) numberStorage(slot int) bool {
	s := inv.at(slot)
	if s == nil || !inv.s.storageItem(*s) {
		return false
	}
	inv.s.numberStorage(s)
	return true
}

// sameHolding reports whether two states of a slot are the same stack, unchanged, what a
// storage item holds included: filling a bundle changes neither its ID nor its count.
// Contents are never changed in place, so the same slice is the same contents.
func sameHolding(a, b ItemStack) bool {
	if a.netID != b.netID || a.Count != b.Count || len(a.stored) != len(b.stored) {
		return false
	}
	return len(a.stored) == 0 || &a.stored[0] == &b.stored[0]
}

// syncStorage gives storage items in the player's own slots and its open window their dynamic container IDs
// and sends the client what they hold, as BDS's per-player DynamicContainerTracker: all
// slots once (InventoryContent in window 125), then each slot that changes
// (InventorySlot), each naming the container (63 and the ID) and the storage item.
func (p *Player) syncStorage() {
	reg := p.s.reg
	invs := p.inventories()
	var seen []int32
	for _, inv := range []*Inventory{invs.main, invs.armour, invs.offhand, invs.ui, p.window.inv} {
		for i := range inv.Size() {
			s := inv.at(i)
			if s == nil || s.Empty() {
				continue
			}
			t, ok := reg.Items.ByName(s.Name)
			if !ok || t.Storage == nil {
				continue
			}
			if p.s.numberStorage(s) {
				for _, v := range inv.Viewers() {
					inv.sendSlot(v, i, v != p)
				}
			}
			id := s.storageID - 1
			seen = append(seen, id)
			p.sendStorage(*s, id, t.Storage.Slots)
		}
	}
	for id := range p.storageSent {
		if !slices.Contains(seen, id) {
			delete(p.storageSent, id)
		}
	}
}

// syncStorageIDs gives storage items in the player's own slots their dynamic container
// IDs, without sending anything.
func (p *Player) syncStorageIDs() {
	inv := &p.inventory
	for _, l := range [][]ItemStack{inv.main[:], inv.armor[:], inv.offhand[:], inv.ui[:]} {
		for i := range l {
			p.s.numberStorage(&l[i])
		}
	}
}

// sendStorage sends what changed in one storage item since the client last got it.
func (p *Player) sendStorage(owner ItemStack, id int32, slots int) {
	reg := p.s.reg
	items := make([]ItemStack, max(slots, len(owner.stored)))
	copy(items, owner.stored)
	name := protocol.FullContainerName{ContainerID: protocol.ContainerDynamic, DynamicContainerID: protocol.Option(uint32(id))} //nolint:gosec // IDs are small
	holder := owner
	holder.netID, holder.stored = 0, nil
	holder.Count = 1
	storage := holder.network(reg)
	if p.storageSent == nil {
		p.storageSent = map[int32][]ItemStack{}
	}
	last, ok := p.storageSent[id]
	if !ok {
		content := make([]protocol.ItemInstance, len(items))
		for i, it := range items {
			content[i] = it.networkShown(reg)
		}
		p.send(&packet.InventoryContent{WindowID: storageWindow, Content: content, Container: name, StorageItem: storage})
	} else {
		for i, it := range items {
			if i < len(last) && last[i].netID == it.netID && last[i].Count == it.Count && last[i].Name == it.Name {
				continue
			}
			p.send(&packet.InventorySlot{
				WindowID: storageWindow, Slot: uint32(i), //nolint:gosec // slots are small
				Container: protocol.Option(name), StorageItem: protocol.Option(storage), NewItem: it.networkShown(reg),
			})
		}
	}
	p.storageSent[id] = items
}

// dropStored is BDS 1.26.70's use of a storage item (a bundle) in the air, read from a client
// driving BDS: the stack in its last filled slot is thrown out as the player drops an item
// (same place, speed and swing), one stack each use, the slot emptied and the client sent it
// (InventorySlot in window 125). Sneaking does not matter, creative players lose the stack
// too, and a click on a block never drops. False, with nothing changed, for any other item,
// an empty one or a drop refused (ItemDropEvent), so the use goes on as one that did nothing.
func (p *Player) dropStored(held ItemStack) bool {
	reg := p.s.reg
	t, ok := reg.Items.ByName(held.Name)
	if !ok || t.Storage == nil {
		return false
	}
	inv := &p.inventory
	s := &inv.main[inv.held]
	last := -1
	for i, it := range s.stored {
		if !it.Empty() {
			last = i
		}
	}
	if last < 0 {
		return false
	}
	out := s.stored[last]
	if !p.s.game.sys.DropItem(p, out, false) {
		return false
	}
	// A drop listener may have changed the slot; what is left of it is emptied, never more.
	if last < len(s.stored) {
		items := slices.Clone(s.stored)
		items[last] = ItemStack{}
		*s = s.withStored(reg, items)
	}
	p.syncStorage()
	p.flush()
	return true
}

// spillStored drops what a storage item on the ground holds where it is, as BDS's item
// actor does when one is destroyed. How BDS throws them is not read yet:
// they land where the item was, still.
func (i *ItemActor) spillStored(e *world.Entity) {
	if e == nil || i.stack.storedEmpty() {
		return
	}
	r := e.Region()
	if r == nil {
		return
	}
	i.s.spillSlots(r, i.stack.stored, e.Position(), false, 0)
}
