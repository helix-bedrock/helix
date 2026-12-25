package player

import (
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// ContainerKind is what a container or window is; see [container.Kind].
type ContainerKind = container.Kind

// The kinds of container, each described at its name in game/container.
const (
	ContainerNone            = container.KindNone
	ContainerInventory       = container.KindInventory
	ContainerArmour          = container.KindArmour
	ContainerOffhand         = container.KindOffhand
	ContainerUI              = container.KindUI
	ContainerEnderChest      = container.KindEnderChest
	ContainerChest           = container.KindChest
	ContainerShulkerBox      = container.KindShulkerBox
	ContainerHopper          = container.KindHopper
	ContainerDispenser       = container.KindDispenser
	ContainerDropper         = container.KindDropper
	ContainerCrafter         = container.KindCrafter
	ContainerFurnace         = container.KindFurnace
	ContainerBlastFurnace    = container.KindBlastFurnace
	ContainerSmoker          = container.KindSmoker
	ContainerChestMinecart   = container.KindChestMinecart
	ContainerHopperMinecart  = container.KindHopperMinecart
	ContainerCraftingTable   = container.KindCraftingTable
	ContainerSmithingTable   = container.KindSmithingTable
	ContainerAnvil           = container.KindAnvil
	ContainerGrindstone      = container.KindGrindstone
	ContainerEnchantingTable = container.KindEnchantingTable
	ContainerLoom            = container.KindLoom
	ContainerChestBoat       = container.KindChestBoat
	ContainerBrewingStand    = container.KindBrewingStand
	ContainerStonecutter     = container.KindStonecutter
	ContainerBarrel          = container.KindBarrel
	ContainerCartography     = container.KindCartography
	ContainerLectern         = container.KindLectern
	ContainerTrade           = container.KindTrade
	ContainerBeacon          = container.KindBeacon
	ContainerHorse           = container.KindHorse
	ContainerStructureEditor = container.KindStructureEditor
)

// Inventory is a set of item slots and everything that shows them to players: a player's own, a
// block's or a cart's. Its rules are [container.Inventory]'s.
type Inventory = container.Inventory[*Player, InventoryViewEvent]

// inventoryConfig is what an [Inventory] is made of.
type inventoryConfig = container.Config[*Player, InventoryViewEvent]

// InventoryViewEvent is items about to be shown to one player, before they are sent: one
// slot when a slot changes, many when a window opens or is refreshed. Items are copies
// made for this player only: change them freely, for example to add lore with a price
// for this player. What the player sees is never read back or kept, so the server's
// items stay as they are and are what moves, drops and saves. Change only what the
// player sees, such as lore and names: a different item or count misleads the client's
// guesses until the next refresh. Replace a stack's Tag rather than changing it in place
// ([ItemStack.WithLore] does). Runs: owner of the player's region.
type InventoryViewEvent struct {
	Player    *Player
	Inventory *Inventory
	// Slots are the slots sent and Items what the player will see in them, in order.
	Slots []int
	Items []ItemStack
}

// OnInventoryView listens to items being shown to players, every inventory's.
func OnInventoryView(s *Setup, fn func(e *InventoryViewEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.inventoryViewEv, fn, p, opts...)
}

// slotServer is the server as inventories know it.
type slotServer struct{ s *Host }

// Registry is the server's blocks and items.
func (v slotServer) Registry() *registry.Registry { return v.s.reg }

// Fresh gives a stack a new stack ID.
func (v slotServer) Fresh(it ItemStack) ItemStack { return v.s.freshStack(it) }

// NumberStorage gives a storage item its container ID.
func (v slotServer) NumberStorage(it *ItemStack) bool {
	if !v.s.storageItem(*it) {
		return false
	}
	v.s.numberStorage(it)
	return true
}

// NumberOwnStorage numbers the storage items in a player's own slots.
func (slotServer) NumberOwnStorage(p *Player) { p.syncStorageIDs() }

// SyncStorage sends a player what its storage items hold.
func (slotServer) SyncStorage(p *Player) { p.syncStorage() }

// Equipped plays the sound of what a player put on.
func (slotServer) Equipped(p *Player, slot int, was ItemStack) { p.playEquipSound(slot, was) }

// Window is the player's open window, if it shows the inventory.
func (slotServer) Window(p *Player, inv *Inventory) (uint32, bool) {
	return uint32(p.window.id), p.window.open && p.window.inv == inv
}

// Send queues a packet for a player.
func (slotServer) Send(p *Player, pk packet.Packet) { p.send(pk) }

// Flush sends a player what is queued.
func (slotServer) Flush(p *Player) { p.flushNow() }

// Viewed reports whether anything listens to items being shown.
func (v slotServer) Viewed() bool { return v.s.game != nil && v.s.game.inventoryViewEv.Has() }

// View fires the InventoryViewEvent of items about to be shown, then runs the inventory's own view.
func (v slotServer) View(inv *Inventory, p *Player, slots []int, items []ItemStack, own func(e *InventoryViewEvent)) []ItemStack {
	e := InventoryViewEvent{Player: p, Inventory: inv, Slots: slots, Items: items}
	if g := v.s.game; g != nil {
		g.inventoryViewEv.fire(&e)
	}
	if own != nil {
		v.s.callView(own, &e)
	}
	if len(e.Items) != len(items) {
		// A listener that dropped or added entries sees its change refused.
		return items
	}
	return e.Items
}

// callView runs an inventory's own view, which a plugin set, keeping the server up if it
// panics.
func (s *Host) callView(view func(e *InventoryViewEvent), e *InventoryViewEvent) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("inventory view panicked", "panic", r)
		}
	}()
	view(e)
}

// ownHolder holds a player's own slots: the player is the only one looking.
type ownHolder struct{ p *Player }

func (h ownHolder) Viewers() []*Player { return []*Player{h.p} }
func (ownHolder) Changed(int)          {}

// enderHolder holds a player's ender chest: the player looks only while one is open.
type enderHolder struct{ p *Player }

func (h enderHolder) Viewers() []*Player {
	if h.p.window.open && h.p.window.kind == ContainerEnderChest {
		return []*Player{h.p}
	}
	return nil
}
func (enderHolder) Changed(int) {}

// playerInventories are the wrappers of a player's own slots, made on first use. They
// point into the player's items, which a request replaces as a whole but in place.
type playerInventories struct {
	main, armour, offhand, ui, ender *Inventory
}

// inventories returns the player's wrappers, making them if needed.
func (p *Player) inventories() *playerInventories {
	w := &p.invs
	if w.main != nil {
		return w
	}
	own := ownHolder{p: p}
	items := &p.inventory
	w.main = container.New(inventoryConfig{Server: slotServer{p.s}, Kind: ContainerInventory, Slots: [2][]ItemStack{items.main[:]}, Holder: own, Owner: p, Window: protocol.WindowIDInventory})
	w.armour = container.New(inventoryConfig{Server: slotServer{p.s}, Kind: ContainerArmour, Slots: [2][]ItemStack{items.armor[:]}, Holder: own, Owner: p, Window: protocol.WindowIDArmour})
	w.offhand = container.New(inventoryConfig{Server: slotServer{p.s}, Kind: ContainerOffhand, Slots: [2][]ItemStack{items.offhand[:]}, Holder: own, Owner: p, Window: protocol.WindowIDOffHand})
	w.ui = container.New(inventoryConfig{Server: slotServer{p.s}, Kind: ContainerUI, Slots: [2][]ItemStack{items.ui[:]}, Holder: own, Owner: p, Window: protocol.WindowIDUI})
	w.ender = container.New(inventoryConfig{Server: slotServer{p.s}, Kind: ContainerEnderChest, Slots: [2][]ItemStack{items.ender[:]}, Holder: enderHolder{p: p}, Owner: p})
	return w
}

// Inventory returns the player's inventory: 36 slots, the hotbar first. Runs: the
// player's region, as for the methods below and every method of what they return.
func (p *Player) Inventory() *Inventory { return p.inventories().main }

// Held is the item in the player's hand. Runs: the player's region.
func (p *Player) Held() ItemStack { return p.inventory.main[p.inventory.held] }

// Armour returns the player's armour: helmet, chestplate, leggings, boots and body.
func (p *Player) Armour() *Inventory { return p.inventories().armour }

// Offhand returns the player's offhand, one slot.
func (p *Player) Offhand() *Inventory { return p.inventories().offhand }

// UI returns the player's UI slots: the cursor, crafting grids and the inputs of
// screens such as an anvil's.
func (p *Player) UI() *Inventory { return p.inventories().ui }

// EnderChest returns the player's ender chest, whichever ender chest opens it.
func (p *Player) EnderChest() *Inventory { return p.inventories().ender }

// RefreshItems sends the player every item it can see again: its own slots and the open
// window's, through the views.
func (p *Player) RefreshItems() {
	p.refreshItems()
	p.flushNow()
}

// flushNow flushes what was queued for the player.
func (p *Player) flushNow() { p.sendNow() }
