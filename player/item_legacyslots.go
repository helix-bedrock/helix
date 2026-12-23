package player

import "github.com/helix-bedrock/protocol/packet"

// legacyName is the request ID a legacy transaction gave a slot, and the stack the server
// had there once the transaction was done.
type legacyName struct {
	id    int32
	netID int32
}

// legacySlots are the names the player's slots have from legacy transactions: after one, the
// client names the stack in each slot it changed by the transaction's request ID.
type legacySlots struct {
	main    [inventorySize]legacyName
	armor   [armorSize]legacyName
	offhand [1]legacyName
}

// isLegacyRequest reports a legacy transaction's request ID: below -1 and even, as BDS
// tells them from stack requests, which are odd.
func isLegacyRequest(id int32) bool { return id < -1 && id%2 == 0 }

// at is the name of a slot of a container kind, nil for slots that keep none.
func (l *legacySlots) at(kind, slot byte) *legacyName {
	i := int(slot)
	switch kind {
	case containerCombined:
		if i < len(l.main) {
			return &l.main[i]
		}
	case containerArmor:
		if i < len(l.armor) {
			return &l.armor[i]
		}
	case containerOffhand:
		// The client names the one offhand slot 0 or 1.
		if i <= len(l.offhand) {
			return &l.offhand[0]
		}
	}
	return nil
}

// resolve is the stack the server had in the slot after the legacy transaction id.
func (l *legacySlots) resolve(id int32, kind, slot byte) (int32, bool) {
	n := l.at(kind, slot)
	if n == nil || n.id != id {
		return 0, false
	}
	return n.netID, true
}

// keepLegacySlots matches BDS: after a legacy transaction it keeps, for each inventory,
// armour and offhand slot the client says it changed, the stack the server has there. It
// grants nothing: a request must still find that same stack in the slot.
func (p *Player) keepLegacySlots(pk *packet.InventoryTransaction) {
	if !isLegacyRequest(pk.LegacyRequestID) {
		return
	}
	for _, set := range pk.LegacySetItemSlots {
		kind, stacks := p.legacyContainer(set.ContainerID)
		for _, slot := range set.Slots {
			if int(slot) >= len(stacks) || stacks[slot].netID == 0 {
				continue
			}
			if n := p.requests.legacy.at(kind, slot); n != nil {
				*n = legacyName{id: pk.LegacyRequestID, netID: stacks[slot].netID}
			}
		}
	}
}

// legacyContainer is the kind and stacks of a container a legacy transaction names, nil
// for others. The inventory container is the whole inventory there, hotbar included.
func (p *Player) legacyContainer(id byte) (kind byte, stacks []ItemStack) {
	switch id {
	case containerInventory:
		return containerCombined, p.inventory.main[:]
	case containerArmor:
		return containerArmor, p.inventory.armor[:]
	case containerOffhand:
		return containerOffhand, p.inventory.offhand[:]
	}
	return 0, nil
}
