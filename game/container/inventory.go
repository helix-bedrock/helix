package container

import (
	"slices"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Kind is what a container or window is: a player's own slots, a block's or a
// cart's, or a block's screen with no slots of its own.
type Kind uint8

// The kinds of container.
const (
	KindNone Kind = iota
	// A player's own: inventory (the hotbar is its first nine slots), armour, offhand,
	// the UI slots (cursor, crafting grid, screens' inputs) and ender chest.
	KindInventory
	KindArmour
	KindOffhand
	KindUI
	KindEnderChest
	// Blocks with slots. KindChest is also a trapped or copper chest.
	KindChest
	KindShulkerBox
	KindHopper
	KindDispenser
	KindDropper
	KindCrafter
	// KindFurnace, KindBlastFurnace and KindSmoker have three slots: the
	// input, the fuel and the result.
	KindFurnace
	KindBlastFurnace
	KindSmoker
	// Carts with slots.
	KindChestMinecart
	KindHopperMinecart
	// Screens of blocks with no slots of their own; what is put in them is held in the
	// player's UI slots.
	KindCraftingTable
	KindSmithingTable
	KindAnvil
	KindGrindstone
	KindEnchantingTable
	KindLoom
	// KindChestBoat is a chest boat's slots.
	KindChestBoat
	// KindBrewingStand has five slots: the ingredient, three bottles and the fuel.
	KindBrewingStand
	// KindStonecutter is a stonecutter's screen, its input in the player's UI slots.
	KindStonecutter
	// KindBarrel has 27 slots.
	KindBarrel
	// KindCartography is a cartography table's screen, its map and addition in the
	// player's UI slots.
	KindCartography
	// KindLectern is a lectern's book screen, with no slots.
	KindLectern
	// KindTrade is a villager's trade window, its two ingredients in the player's UI
	// slots.
	KindTrade
	// KindBeacon is a beacon's screen, its payment in the player's UI slots.
	KindBeacon
	// KindHorse is a horse's, donkey's, mule's, llama's or camel's inventory.
	KindHorse
	// KindStructureEditor is a structure block's screen, with no slots.
	KindStructureEditor
)

// own reports whether the kind is a player's own slots, shown in fixed windows.
func (k Kind) own() bool { return k >= KindInventory && k <= KindUI }

// Inventory is a set of item slots and everything that shows them: a player's inventory,
// armour, offhand, UI slots or ender chest, a chest (a double chest is one Inventory of 54
// slots, the lead's first), a shulker box, a hopper, dispenser, dropper or crafter, or a
// cart. Changing a slot shows it at once to every player looking at it, through the
// server's view listeners and the inventory's own view. Methods on a nil Inventory
// do nothing and hold nothing. V is a player who looks at the slots, its zero value none, and
// E the event of items about to be shown to one. Runs: owner of whatever holds it (the
// player's region, or the chunk's or cart's).
type Inventory[V comparable, E any] struct {
	server Server[V, E]
	kind   Kind
	// parts are the slots, held by their owner: two for a double chest.
	parts [2][]item.Stack
	// holder says who looks at the slots and is told when they change.
	holder Holder[V]
	// owner and window are a player's own slots and the window they are always shown in.
	owner  V
	window uint32
	// view changes how the items look to each player, nil for as they are.
	view func(e *E)
}

// Config is what a new [Inventory] is made of.
type Config[V comparable, E any] struct {
	// Server numbers the stacks and reaches the players.
	Server Server[V, E]
	// Kind is what the inventory belongs to.
	Kind Kind
	// Slots are the slots, kept and saved by their owner: the second part is a double chest's
	// other half, else nil.
	Slots [2][]item.Stack
	// Holder says who looks at the slots and is told when they change.
	Holder Holder[V]
	// Owner is the player whose own slots they are, the zero value for a block's or cart's.
	Owner V
	// Window is the window a player's own slots are always shown in.
	Window uint32
}

// New wraps the slots of a config.
func New[V comparable, E any](c Config[V, E]) *Inventory[V, E] {
	return &Inventory[V, E]{server: c.Server, kind: c.Kind, parts: c.Slots, holder: c.Holder, owner: c.Owner, window: c.Window}
}

// Holder is what holds an inventory's slots.
type Holder[V comparable] interface {
	// Viewers are the players who have the slots in a window.
	Viewers() []V
	// Changed is told a slot changed, to save it.
	Changed(slot int)
}

// Server is what an inventory needs of the server and its players.
type Server[V comparable, E any] interface {
	// Registry gives stacks their network IDs and most items per slot.
	Registry() *registry.Registry
	// Fresh is a stack with a new stack ID, as a stack gets that is put in a slot; one whose
	// count alone changes keeps its ID.
	Fresh(s item.Stack) item.Stack
	// NumberStorage gives a storage item (a bundle) about to be sent its container ID, and
	// reports whether the stack is one.
	NumberStorage(s *item.Stack) bool
	// NumberOwnStorage does the same for all of a player's own slots.
	NumberOwnStorage(p V)
	// SyncStorage sends a player what the storage items it sees hold.
	SyncStorage(p V)
	// Equipped is told a player's armour slot changed from was, for its sound.
	Equipped(p V, slot int, was item.Stack)
	// Window is the window p has the inventory of a block or cart open in, false for none.
	Window(p V, inv *Inventory[V, E]) (uint32, bool)
	// Send queues a packet for a player and Flush sends what is queued.
	Send(p V, pk packet.Packet)
	Flush(p V)
	// Viewed reports whether a listener changes how items look to players.
	Viewed() bool
	// View is items as p sees them in these slots: the listeners' view, then own, the
	// inventory's, if it is not nil.
	View(inv *Inventory[V, E], p V, slots []int, items []item.Stack, own func(e *E)) []item.Stack
}

// owned reports whether the slots are a player's.
func (inv *Inventory[V, E]) owned() bool {
	var none V
	return inv.owner != none
}

// Own reports whether they are slots a player always has, shown in fixed windows.
func (inv *Inventory[V, E]) Own() bool { return inv != nil && inv.kind.own() }

// Kind returns what the inventory belongs to.
func (inv *Inventory[V, E]) Kind() Kind {
	if inv == nil {
		return KindNone
	}
	return inv.kind
}

// Size returns how many slots it has.
func (inv *Inventory[V, E]) Size() int {
	if inv == nil {
		return 0
	}
	return len(inv.parts[0]) + len(inv.parts[1])
}

// At returns the stack in a slot, nil if there is none. What is written there is neither saved
// nor shown: that is for whoever keeps the slots, all else uses SetItem.
func (inv *Inventory[V, E]) At(slot int) *item.Stack {
	if inv == nil || slot < 0 {
		return nil
	}
	if slot < len(inv.parts[0]) {
		return &inv.parts[0][slot]
	}
	if slot -= len(inv.parts[0]); slot < len(inv.parts[1]) {
		return &inv.parts[1][slot]
	}
	return nil
}

// Item returns what a slot holds.
func (inv *Inventory[V, E]) Item(slot int) item.Stack {
	if s := inv.At(slot); s != nil {
		return *s
	}
	return item.Stack{}
}

// Items returns a copy of every slot.
func (inv *Inventory[V, E]) Items() []item.Stack {
	if inv == nil {
		return nil
	}
	return inv.AppendItems(make([]item.Stack, 0, inv.Size()))
}

// AppendItems adds a copy of every slot to dst.
func (inv *Inventory[V, E]) AppendItems(dst []item.Stack) []item.Stack {
	if inv == nil {
		return dst
	}
	return append(append(dst, inv.parts[0]...), inv.parts[1]...)
}

// SetItem puts s in a slot, saves it and shows it to everyone looking. It fires no
// player event: those are about what players do. False if there is no such slot.
func (inv *Inventory[V, E]) SetItem(slot int, s item.Stack) bool {
	cur := inv.At(slot)
	if cur == nil {
		return false
	}
	was := *cur
	if s.Recounts(was) {
		s.NetID = was.NetID
		*cur = s
	} else {
		*cur = inv.server.Fresh(s)
	}
	if inv.kind == KindArmour && inv.owned() {
		inv.server.Equipped(inv.owner, slot, was)
	}
	inv.changed(slot)
	return true
}

// Save tells what holds the slots that one changed, without showing it to anyone.
func (inv *Inventory[V, E]) Save(slot int) { inv.holder.Changed(slot) }

// changed saves a slot that changed and shows it to everyone looking.
func (inv *Inventory[V, E]) changed(slot int) {
	inv.holder.Changed(slot)
	if inv.Own() && inv.owned() {
		// A storage item put in gets its ID before the slot is sent.
		inv.server.NumberOwnStorage(inv.owner)
	}
	for _, v := range inv.Viewers() {
		inv.SendSlot(v, slot, true)
	}
	if inv.Own() && inv.owned() {
		inv.server.SyncStorage(inv.owner)
		inv.server.Flush(inv.owner)
	}
}

// AddOne returns what a slot that holds cur holds once one of s is put on it, false if it has
// no room for it: limit is the most it may hold.
func AddOne(cur, s item.Stack, limit uint8) (item.Stack, bool) {
	switch {
	case cur.Empty():
		s.Count = 1
		return s, true
	case cur.StacksWith(s) && cur.Count < limit:
		cur.Count++
		return cur, true
	}
	return cur, false
}

// AddItem puts s in the inventory, on matching stacks first and then in empty slots, and
// returns what did not fit.
func (inv *Inventory[V, E]) AddItem(s item.Stack) item.Stack {
	if inv == nil || s.Empty() {
		return s
	}
	limit := s.MaxStack(inv.server.Registry())
	size := inv.Size()
	for i := 0; i < size && !s.Empty(); i++ {
		cur := inv.Item(i)
		if cur.Empty() || !cur.StacksWith(s) || cur.Count >= limit {
			continue
		}
		n := min(limit-cur.Count, s.Count)
		cur.Count += n
		s.Count -= n
		inv.SetItem(i, cur)
	}
	for i := 0; i < size && !s.Empty(); i++ {
		if !inv.Item(i).Empty() {
			continue
		}
		put := s
		put.Count = min(limit, s.Count)
		s.Count -= put.Count
		inv.SetItem(i, put)
	}
	if s.Count == 0 {
		return item.Stack{}
	}
	return s
}

// RoomForOne reports whether AddItem would take at least one of s.
func (inv *Inventory[V, E]) RoomForOne(s item.Stack) bool {
	if s.Empty() {
		return false
	}
	limit := s.MaxStack(inv.server.Registry())
	for i, size := 0, inv.Size(); i < size; i++ {
		if cur := inv.Item(i); cur.Empty() || cur.StacksWith(s) && cur.Count < limit {
			return true
		}
	}
	return false
}

// RemoveItem takes up to count of the named item out and returns how many it took.
func (inv *Inventory[V, E]) RemoveItem(name string, count int) int {
	taken := 0
	for i, size := 0, inv.Size(); i < size && taken < count; i++ {
		cur := inv.Item(i)
		if cur.Empty() || cur.Name != name {
			continue
		}
		n := min(int(cur.Count), count-taken)
		cur.Count -= uint8(n) //nolint:gosec // at most the stack's count
		taken += n
		inv.SetItem(i, cur)
	}
	return taken
}

// Clear empties every slot.
func (inv *Inventory[V, E]) Clear() {
	for i, size := 0, inv.Size(); i < size; i++ {
		if !inv.Item(i).Empty() {
			inv.SetItem(i, item.Stack{})
		}
	}
}

// Viewers returns the players looking at the slots: the owner of a player's own, and
// those with the container's window open.
func (inv *Inventory[V, E]) Viewers() []V {
	if inv == nil {
		return nil
	}
	return inv.holder.Viewers()
}

// SetView sets how this inventory's items look to each player, on top of the
// server's listeners and after them; nil removes it. It is kept only while
// the inventory is in memory, and shown from the next send: call Refresh to show it now.
func (inv *Inventory[V, E]) SetView(view func(e *E)) {
	if inv != nil {
		inv.view = view
	}
}

// Refresh sends every slot again to everyone looking, for when what they should see
// changed (a price, say) while the items did not.
func (inv *Inventory[V, E]) Refresh() {
	for _, v := range inv.Viewers() {
		inv.SendAll(v, true)
	}
}

// RefreshSlots sends the given slots again to everyone looking, as one batch per player.
func (inv *Inventory[V, E]) RefreshSlots(slots ...int) {
	for _, v := range inv.Viewers() {
		inv.sendSlots(v, slots, true)
	}
}

// RefreshFor sends every slot again to one player, if it is looking.
func (inv *Inventory[V, E]) RefreshFor(p V) {
	if inv != nil && slices.Contains(inv.Viewers(), p) {
		inv.SendAll(p, true)
	}
}

// windowFor returns the window p sees the inventory in, false if it does not.
func (inv *Inventory[V, E]) windowFor(p V) (uint32, bool) {
	var none V
	if inv == nil || p == none {
		return 0, false
	}
	if inv.Own() {
		return inv.window, inv.owner == p
	}
	return inv.server.Window(p, inv)
}

// Viewed reports whether anything changes how the items look to players.
func (inv *Inventory[V, E]) Viewed() bool {
	return inv != nil && (inv.view != nil || inv.server.Viewed())
}

// SendSlot sends one slot to p; now flushes it at once, for a player other than the one
// whose packets this tick flushes.
func (inv *Inventory[V, E]) SendSlot(p V, slot int, now bool) {
	inv.sendSlots(p, []int{slot}, now)
}

// sendSlots sends some slots to p, each as BDS's InventorySlot.
func (inv *Inventory[V, E]) sendSlots(p V, slots []int, now bool) {
	window, ok := inv.windowFor(p)
	if !ok || len(slots) == 0 {
		return
	}
	items := make([]item.Stack, len(slots))
	storage := false
	for i, slot := range slots {
		storage = inv.numberStorage(slot) || storage
		items[i] = inv.Item(slot)
	}
	items = inv.Seen(p, slots, items)
	for i, slot := range slots {
		inv.server.Send(p, slotPacket(inv.server.Registry(), window, slot, items[i], inv.Own()))
	}
	if storage && !inv.Own() {
		inv.server.SyncStorage(p)
	}
	if now {
		inv.server.Flush(p)
	}
}

// SendAll sends every slot to p as BDS's InventoryContent.
func (inv *Inventory[V, E]) SendAll(p V, now bool) {
	window, ok := inv.windowFor(p)
	if !ok {
		return
	}
	storage := false
	for i := range inv.Size() {
		storage = inv.numberStorage(i) || storage
	}
	items := inv.Items()
	if inv.Viewed() {
		slots := make([]int, len(items))
		for i := range slots {
			slots[i] = i
		}
		items = inv.Seen(p, slots, items)
	}
	inv.server.Send(p, contentPacket(inv.server.Registry(), window, items, inv.Own()))
	if storage && !inv.Own() {
		inv.server.SyncStorage(p)
	}
	if now {
		inv.server.Flush(p)
	}
}

// Seen is items as p sees them: the listeners' view, then the inventory's own.
func (inv *Inventory[V, E]) Seen(p V, slots []int, items []item.Stack) []item.Stack {
	if !inv.Viewed() {
		return items
	}
	return inv.server.View(inv, p, slots, items, inv.view)
}

// numberStorage numbers the storage item in a slot about to be sent, and reports whether
// there is one.
func (inv *Inventory[V, E]) numberStorage(slot int) bool {
	s := inv.At(slot)
	return s != nil && inv.server.NumberStorage(s)
}

// slotPacket is one slot as the client gets it; own says the slot is the player's own,
// whose books keep their pages.
func slotPacket(reg *registry.Registry, window uint32, slot int, s item.Stack, own bool) packet.Packet {
	return &packet.InventorySlot{WindowID: window, Slot: uint32(slot), NewItem: s.NetworkAs(reg, own)} //nolint:gosec // slots are small
}

// contentPacket is a whole window's slots as the client gets them.
func contentPacket(reg *registry.Registry, window uint32, items []item.Stack, own bool) packet.Packet {
	content := make([]protocol.ItemInstance, len(items))
	for i, s := range items {
		content[i] = s.NetworkAs(reg, own)
	}
	return &packet.InventoryContent{WindowID: window, Content: content}
}
