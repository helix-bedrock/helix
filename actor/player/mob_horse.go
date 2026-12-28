package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob/horse"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/blockname"
)

// The horse window: the inventory of a mob with minecraft:inventory of container_type horse
// (actor/mob/horse has its slots). BDS 1.26.60 opens it from the horse's own interaction
// (other mounts take the generic container path) when the mob has no
// rider or the player is its rider: ContainerOpen of type 12 at the mob's floored position
// with its unique ID, then UpdateEquip with the same window ID, which
// tells the client the equip slots and what each takes. The window shows the equip slots
// as container HorseEquip and the chest as LevelEntity, numbered after the equip slots.
// A player's use on the mob opens it when nothing else applies (BDS's open-container
// interaction, checked by: alive, the player may open containers, and a private inventory
// only for its owner); so does a rider asking for its
// inventory, whose client opens the screen itself: a packet capture of BDS 1.26.60 shows
// a rider's Interact OpenInventory answered with UpdateEquip and InventoryContent only.

// horseHolder holds a mob's window slots: who has them open, and the mob each change goes
// back to.
type horseHolder struct {
	o       *Mob
	viewers []*Player
}

// Viewers are the players with the window open.
func (h *horseHolder) Viewers() []*Player { return h.viewers }

// Changed puts the slot back on the mob, which runs its equip events.
func (h *horseHolder) Changed(slot int) {
	inv := h.o.horseInv
	if inv == nil {
		return
	}
	if st := inv.At(slot); st != nil {
		h.o.setInventorySlot(slot, mobItem(*st))
	}
}

// openHorse opens the mob's inventory window, if the player may. rider is true when the
// mob's rider asked for it (Interact OpenInventory), whose client has the screen open
// already: BDS then sends UpdateEquip and the slots with no ContainerOpen.
func (p *Player) openHorse(o *Mob, rider bool) bool {
	r := p.entity.Region()
	if r == nil || p.window.open || o.gone || o.m.Dead() || !o.m.HorseInventory() || !p.abilities.Flag(AbilityOpenContainers) {
		return false
	}
	if riders := o.m.Seats().Riders(); len(riders) > 0 && riders[0] != p {
		return false
	}
	o.syncHorseInv()
	ow := windowOpening{
		kind: ContainerHorse, window: horse.Window, pos: world.BlockAt(o.entity.Position()),
		entity: o.entity.UniqueID(), inv: o.horseInv, screenOpen: rider,
	}
	if !p.mayOpen(r, &ow) {
		return false
	}
	p.window.horse = o
	p.showWindowThen(r, &ow, func() { p.send(o.updateEquip(p.window.id)) })
	o.horseView.viewers = append(o.horseView.viewers, p)
	return true
}

// mayOpenMob is the open-container interaction's test for a use on the mob: never for
// one the player rides, whose window only the client's inventory key opens.
func (p *Player) mayOpenMob(o *Mob) bool {
	return p.vehicle != o && !o.m.Flag(protocol.EntityDataFlagContainerPrivate) && o.m.HorseInventory() && p.openHorse(o, false)
}

// syncHorseInv copies the mob's slots into its window inventory, resized to them.
func (o *Mob) syncHorseInv() {
	slots := o.m.Inventory()
	slots = slots[:min(o.m.WindowSlots(), len(slots))]
	if o.horseView == nil {
		o.horseView = &horseHolder{o: o}
	}
	if o.horseInv == nil || o.horseInv.Size() != len(slots) {
		o.horseInv = container.New(inventoryConfig{Server: slotServer{o.s}, Kind: ContainerHorse, Slots: [2][]ItemStack{make([]ItemStack, len(slots))}, Holder: o.horseView})
	}
	for i, it := range slots {
		*o.horseInv.At(i) = realStack(it)
	}
}

// updateEquip is the UpdateEquip packet for the window: each equip slot's number, the item
// it shows and the items it takes.
func (o *Mob) updateEquip(window byte) *packet.UpdateEquip {
	data, err := nbt.MarshalEncoding(horse.Equipment(o.m.EquipSlots(), itemName), nbt.NetworkLittleEndian)
	if err != nil {
		o.s.log.Debug("update equip", "err", err)
	}
	return &packet.UpdateEquip{
		WindowID: window, WindowType: horse.Window, EntityUniqueID: o.entity.UniqueID(), SerialisedInventoryData: data,
	}
}

// horseSlot resolves a slot of an open horse window to the mob's flat slots.
func (p *Player) horseSlot(container, slot byte) (int, bool) {
	o := p.window.horse
	if o == nil || p.window.kind != ContainerHorse {
		return 0, false
	}
	return horse.Slot(o.m.EquipSlots(), container, slot)
}

// horseSlotsTake reports that every equip slot of an open horse window holds nothing or an
// item it takes, after a request's actions.
func (p *Player) horseSlotsTake() bool {
	o := p.window.horse
	if o == nil || p.window.kind != ContainerHorse {
		return true
	}
	work := p.requests.work.open
	for k := range o.m.EquipSlots() {
		if k < len(work) && !work[k].Empty() && (!o.m.EquipSlotTakes(k, work[k].Name) || work[k].Count > 1) {
			return false
		}
	}
	return true
}

// horseLive reports that the open horse window's mob still holds its slots here.
func (p *Player) horseLive(r *world.Region) bool {
	o := p.window.horse
	return o != nil && !o.gone && !o.m.Dead() && o.entity.Region() == r
}

// leaveHorse forgets the player as a viewer of the mob's window.
func (o *Mob) leaveHorse(p *Player) {
	if o == nil || o.horseView == nil {
		return
	}
	v := o.horseView.viewers
	for i := range v {
		if v[i] == p {
			o.horseView.viewers = slices.Delete(v, i, i+1)
			return
		}
	}
}

// dropInventoryOnDeath drops the mob's minecraft:inventory where it died, once, as BDS
// 1.26.60's death does: every stack unless the inventory is private (a panda's or a
// villager's stays), and a chested mob (a donkey or mule with its chest) drops all of it
// and then its chest, above it.
func (o *Mob) dropInventoryOnDeath(r *world.Region) {
	if r == nil || o.inventoryDropped {
		return
	}
	o.inventoryDropped = true
	chested := o.m.Flag(protocol.EntityDataFlagChested)
	if !o.m.InventoryPrivate() || chested {
		o.dropInventory(r)
	}
	if chested {
		o.deathItem(r, o.s.blockItem(blockname.Chest), o.entity.Position().Add(mgl32.Vec3{0, horse.ChestDropUp, 0}))
	}
}

// dropInventory drops all the mob carries in its minecraft:inventory where it is.
func (o *Mob) dropInventory(r *world.Region) {
	for k, it := range o.m.Inventory() {
		if !it.Empty() {
			o.deathItem(r, realStack(it), o.entity.Position())
			o.setInventorySlot(k, behavior.Item{})
		}
	}
}
