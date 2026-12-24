package player

import (
	"slices"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Storage items are items that hold items, as a bundle does. Any item whose definition
// has minecraft:storage_item is one ([registry.ItemType.Storage]); the rules below are
// BDS 1.26.60's, read from its DynamicContainerValidation, and the packets are what BDS
// sends a real client (runtime dump, 2026-11-11).
//
// What one holds lives in its stack (ItemStack.Holds), so it moves, drops, saves and is
// worked on by requests with the stack. The client names one by its dynamic container ID
// (BDS's "bundle_id" tag), which the server gives it once it is in a player's slots or in a
// container a player opens.
const (
	// storageWindow is the window BDS sends storage items' slots in (the registry
	// window).
	storageWindow = 125
)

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
			if l[i].StorageID == id+1 && !l[i].Empty() {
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
	items := make([]ItemStack, max(t.Storage.Slots, len(owner.Holds)))
	copy(items, owner.Holds)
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
	current, inSlot := item.StoredWeight(reg, w.items), *r.stack
	if !inSlot.Empty() && !inSlot.StacksWith(s) {
		current -= inSlot.Weight(reg)
		inSlot = ItemStack{}
	}
	return int(s.Count) <= item.StoreLimit(reg, w.rules, inSlot, s, current)
}

// commitStorage writes the request's storage copies into their items in the work copy.
// False if a storage item ended up inside itself, which refuses the request.
func (p *Player) commitStorage() bool {
	st := &p.requests
	for _, w := range st.storage {
		for _, it := range w.items {
			if it.StorageID == w.id+1 {
				return false
			}
		}
		owner := storageOwner(&st.work, w.id)
		if owner == nil {
			// The item left the player's slots in the same request.
			return false
		}
		if heldOver(w.items, owner.Holds) {
			return false
		}
		*owner = owner.WithStored(p.s.reg, w.items)
	}
	return true
}

// storageStack is what a storage slot a request touched holds once it is done.
func (p *Player) storageStack(r slotRef) ItemStack {
	owner := storageOwner(&p.inventory, r.dynamic-1)
	if owner == nil || int(r.slot) >= len(owner.Holds) {
		return ItemStack{}
	}
	return owner.Holds[r.slot]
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
	if slices.ContainsFunc(st.Holds, func(it ItemStack) bool { return !it.Empty() && it.NetID == 0 }) {
		// A new slice: stored is never changed in place.
		st.Holds = slices.Clone(st.Holds)
		for i := range st.Holds {
			if it := &st.Holds[i]; !it.Empty() && it.NetID == 0 {
				it.NetID = s.nextStackID()
			}
		}
	}
	if st.StorageID != 0 {
		return false
	}
	st.StorageID = s.storageIDs.Add(1)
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
			id := s.StorageID - 1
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
	items := make([]ItemStack, max(slots, len(owner.Holds)))
	copy(items, owner.Holds)
	name := protocol.FullContainerName{ContainerID: protocol.ContainerDynamic, DynamicContainerID: protocol.Option(uint32(id))} //nolint:gosec // IDs are small
	holder := owner
	holder.NetID, holder.Holds = 0, nil
	holder.Count = 1
	storage := holder.Network(reg)
	if p.storageSent == nil {
		p.storageSent = map[int32][]ItemStack{}
	}
	last, ok := p.storageSent[id]
	if !ok {
		content := make([]protocol.ItemInstance, len(items))
		for i, it := range items {
			content[i] = it.NetworkShown(reg)
		}
		p.send(&packet.InventoryContent{WindowID: storageWindow, Content: content, Container: name, StorageItem: storage})
	} else {
		for i, it := range items {
			if i < len(last) && last[i].NetID == it.NetID && last[i].Count == it.Count && last[i].Name == it.Name {
				continue
			}
			p.send(&packet.InventorySlot{
				WindowID: storageWindow, Slot: uint32(i), //nolint:gosec // slots are small
				Container: protocol.Option(name), StorageItem: protocol.Option(storage), NewItem: it.NetworkShown(reg),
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
	for i, it := range s.Holds {
		if !it.Empty() {
			last = i
		}
	}
	if last < 0 {
		return false
	}
	out := s.Holds[last]
	if !p.s.game.sys.DropItem(p, out, false) {
		return false
	}
	// A drop listener may have changed the slot; what is left of it is emptied, never more.
	if last < len(s.Holds) {
		items := slices.Clone(s.Holds)
		items[last] = ItemStack{}
		*s = s.WithStored(reg, items)
	}
	p.syncStorage()
	p.flush()
	return true
}

// spillStored drops what a storage item on the ground holds where it is, as BDS's item
// actor does when one is destroyed. How BDS throws them is not read yet:
// they land where the item was, still.
func (i *ItemActor) spillStored(e *world.Entity) {
	if e == nil || i.stack.StoredEmpty() {
		return
	}
	r := e.Region()
	if r == nil {
		return
	}
	i.s.spillSlots(r, i.stack.Holds, e.Position(), false, 0)
}
