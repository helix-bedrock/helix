package player

import (
	"maps"
	"math"
	"slices"
	"sync"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// seenItem is what a selector's hasitem asks of a stack.
type seenItem struct {
	// name is the item's name, "" for an empty slot.
	name string
	// data is a tool's damage, another item's data.
	data int32
	// count is how many there are.
	count int32
}

// seenStack is a stack as hasitem looks at it.
func seenStack(s *ItemStack) seenItem {
	if s.Empty() {
		return seenItem{}
	}
	return seenItem{name: s.Name, data: s.Data(), count: int32(s.Count)}
}

// seenMobItem is a mob's stack as hasitem looks at it.
func seenMobItem(it *behavior.Item) seenItem {
	if it.Empty() {
		return seenItem{}
	}
	s := seenItem{name: it.Name, data: int32(it.Aux), count: it.Count}
	if st, ok := it.Data.(ItemStack); ok && st.Name == it.Name {
		s.data = seenStack(&st).data
	}
	return s
}

// add counts the stack in n when it is one the filter takes and slot is one it looks in.
func (s seenItem) add(f *command.ItemFilter, slot int, n *int32) {
	if s.name != "" && (!f.Slot.Set || f.Slot.Has(int32(slot))) && f.Takes(s.name, s.data) { //nolint:gosec // slots are few
		*n += s.count
	}
}

// The parts of itemsSeen: the hotbar and the rest of the inventory, the armour (its body
// slot last), the offhand and the ender chest.
const (
	seenArmour  = inventorySize
	seenBody    = seenOffhand - 1
	seenOffhand = seenArmour + armorSize
	seenEnder   = seenOffhand + 1
	seenSize    = seenEnder + chestSize
)

// itemsSeen is what a player held at the end of its last tick, for selectors on other
// regions.
type itemsSeen struct {
	mu sync.Mutex
	// held is the hotbar slot in the hand.
	held  int
	slots [seenSize]seenItem
	// changed has a bit for each slot of the main inventory that changed since takeChanged.
	// Runs: the player's region.
	changed uint64
}

// takeChanged is which slots of the main inventory changed since the last call, a bit for each.
// Runs: the player's region.
func (v *itemsSeen) takeChanged() uint64 {
	c := v.changed
	v.changed = 0
	return c
}

// publish takes over what changed of the player's items. Runs: the player's region, the
// only writer, so it compares without the lock.
func (v *itemsSeen) publish(inv *playerItems) {
	if held := int(inv.held); held != v.held {
		v.mu.Lock()
		v.held = held
		v.mu.Unlock()
	}
	v.part(0, inv.main[:])
	v.part(seenArmour, inv.armor[:])
	v.part(seenOffhand, inv.offhand[:])
	v.part(seenEnder, inv.ender[:])
}

// part publishes the stacks of one part, whose first is slot first.
func (v *itemsSeen) part(first int, stacks []ItemStack) {
	for i := range stacks {
		s := &stacks[i]
		if s.Count == 0 && v.slots[first+i].name == "" {
			continue
		}
		if now := seenStack(s); now != v.slots[first+i] {
			v.mu.Lock()
			v.slots[first+i] = now
			v.mu.Unlock()
			if first+i < inventorySize {
				v.changed |= 1 << (first + i)
			}
		}
	}
}

// holds reports whether the player has what every filter asks for. Runs: anywhere.
func (v *itemsSeen) holds(filters []command.ItemFilter) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i := range filters {
		f := &filters[i]
		n := int32(0)
		first, last := v.location(f.Location)
		for slot := first; slot < last; slot++ {
			v.slots[slot].add(f, slot-first, &n)
		}
		if !f.Enough(n) {
			return false
		}
	}
	return true
}

// location is the slots of a kind of slot, from the first to before the last. "" is
// everything but the ender chest. A kind players have none of is empty.
func (v *itemsSeen) location(name string) (first, last int) {
	switch name {
	case "":
		return 0, seenEnder
	case commandword.SlotHotbar:
		return 0, hotbarSize
	case commandword.SlotInventory:
		return hotbarSize, inventorySize
	case commandword.SlotEnderchest:
		return seenEnder, seenSize
	case commandword.SlotWeaponMainhand:
		return v.held, v.held + 1
	case commandword.SlotWeaponOffhand:
		return seenOffhand, seenOffhand + 1
	case commandword.SlotArmorHead:
		return seenArmour, seenArmour + 1
	case commandword.SlotArmorChest:
		return seenArmour + 1, seenArmour + 2
	case commandword.SlotArmorLegs:
		return seenArmour + 2, seenArmour + 3
	case commandword.SlotArmorFeet:
		return seenArmour + 3, seenArmour + 4
	case commandword.SlotArmorBody:
		return seenBody, seenBody + 1
	}
	return 0, 0
}

// publishItemsOf brings what selectors see of the items of r's players up to now, so a
// command sees what the one before it gave them. Runs: r.
func (h *Host) publishItemsOf(r *world.Region) {
	for _, p := range h.Online() {
		if p.State().Region == r && p.entity != nil && p.entity.Region() == r {
			p.seenItems.publish(&p.inventory)
		}
	}
}

// holds reports whether the entity has what every filter asks for. Runs: owner.
func (t EntityTarget) holds(filters []command.ItemFilter) bool {
	if d := t.detail(); d != nil {
		for i := range filters {
			if !filters[i].Enough(d.items.count(&filters[i])) {
				return false
			}
		}
		return true
	}
	for i := range filters {
		if !filters[i].Enough(t.count(&filters[i])) {
			return false
		}
	}
	return true
}

// VehicleChest is the chest of a minecart or boat that carries one, or the slots of a hopper minecart; nil for
// anything else.
func (t EntityTarget) VehicleChest() *Chest {
	switch o := t.e.Owner().(type) {
	case *Minecart:
		return o.chest
	case *Boat:
		return o.chest
	}
	return nil
}

// count is how many of the items a filter asks for the entity has, matching BDS: with no
// location its armour, body, offhand and container count, but not its hand.
func (t EntityTarget) count(f *command.ItemFilter) int32 {
	n := int32(0)
	switch o := t.e.Owner().(type) {
	case *Mob:
		o.countEquipment(f, &n)
		o.countContainer(f, &n)
	case *Minecart:
		o.chest.countItems(f, &n)
	case *Boat:
		o.chest.countItems(f, &n)
	}
	return n
}

// countItems counts what a cart's or boat's chest has for a filter; none has no slots.
func (c *Chest) countItems(f *command.ItemFilter, n *int32) {
	if c == nil || f.Location != "" && f.Location != commandword.SlotInventory {
		return
	}
	inv := c.ownInventory()
	for i := range inv.Size() {
		if s := inv.At(i); s != nil {
			seenStack(s).add(f, i, n)
		}
	}
}

// countEquipment counts what the mob wears and holds. The body slot is what it shows there,
// so horse armour counts here and in the container.
func (m *Mob) countEquipment(f *command.ItemFilter, n *int32) {
	only, one := mob.EquipSlotByName(f.Location)
	for slot := range m.items.stacks {
		switch {
		case one && slot != only, !one && (f.Location != "" || slot == mob.EquipMainhand):
			continue
		case slot == mob.EquipBody:
			body := m.bodyItem()
			seenStack(&body).add(f, 0, n)
		default:
			seenStack(&m.items.stacks[slot]).add(f, 0, n)
		}
	}
}

// The slots of a horse's container for what it wears.
const (
	saddling = 0
	barding  = 1
)

// countContainer counts what the mob's own slots have. A horse's start with the ones for its
// saddle and armour, and its chest follows them.
func (m *Mob) countContainer(f *command.ItemFilter, n *int32) {
	slots := m.m.Inventory()
	equip := min(len(m.m.EquipSlots()), len(slots))
	first, last, ok := containerPart(f.Location, len(slots), equip, m.m.ChestSlots(), m.m.NamesTack())
	if !ok {
		return
	}
	for i := first; i < last; i++ {
		seenMobItem(&slots[i]).add(f, i-first, n)
	}
}

// containerPart is which of a mob's own slots a kind of slot names, from first to before last:
// size is how many it has, equip how many of them it wears, and chest how many of a chest follow
// those. tack is set when its saddle and armour go by those names too (mob.NamesTack). ok is false for a kind it
// has none of.
func containerPart(location string, size, equip, chest int, tack bool) (first, last int, ok bool) {
	switch location {
	case "", commandword.SlotInventory:
		return 0, size, true
	case commandword.SlotSaddle:
		return 0, min(saddling+1, equip), tack
	case commandword.SlotArmor:
		return barding, min(barding+1, equip), tack
	case commandword.SlotEquippable:
		return 0, equip, true
	case commandword.SlotChest:
		return equip, min(equip+chest, size), chest > 0
	}
	return 0, 0, false
}

// hasProperties checks the entity's properties. Runs: owner.
func (t EntityTarget) hasProperties(filters []command.PropertyFilter) bool {
	if d := t.detail(); d != nil {
		return matchesProperties(d.defs, d.values, filters)
	}
	if m, ok := t.e.Owner().(*Mob); ok {
		defs, values := m.m.Properties()
		return matchesProperties(defs, values, filters)
	}
	return matchesProperties(nil, nil, filters)
}

// matchesProperties checks an entity's properties and their values against a selector's
// has_property, matching BDS. An entity with no property at all passes every "!"; one with
// others passes "property=!" only, not a "!" before a value.
func matchesProperties(defs []definition.Property, values []definition.Value, filters []command.PropertyFilter) bool {
	for i := range filters {
		f := &filters[i]
		at := slices.IndexFunc(defs, func(p definition.Property) bool { return p.Name == f.Name })
		ok := false
		switch {
		case f.Test == command.PropertyNever:
			return false
		case f.Test == command.PropertyExists:
			ok = at >= 0
		case len(defs) == 0:
		case at < 0:
			return false
		default:
			v := defs[at].Default
			if at < len(values) {
				v = values[at]
			}
			ok = matchesValue(defs[at].Type, v, f)
		}
		if ok == f.Not {
			return false
		}
	}
	return true
}

// matchesValue checks a property's value against a filter, its "!" left out. A test of
// another kind than the property never holds, but a whole number does for a bool: both ends
// become 0 or 1.
func matchesValue(typ definition.PropertyType, v definition.Value, f *command.PropertyFilter) bool {
	n := float64(v.Number)
	switch typ {
	case definition.PropertyEnum:
		return f.Test == command.PropertyText && v.IsString && v.String == f.Text
	case definition.PropertyBool:
		if f.Test == command.PropertyBool {
			return (n != 0) == f.On
		}
		if f.Test != command.PropertyNumber || f.Fraction || f.Min > f.Max {
			return false
		}
		return n >= math.Min(math.Max(f.Min, 0), 1) && n <= math.Min(math.Max(f.Max, 0), 1)
	case definition.PropertyInt:
		return f.Test == command.PropertyNumber && !f.Fraction && n >= f.Min && n <= f.Max
	case definition.PropertyFloat:
		return f.Test == command.PropertyNumber && n >= f.Min && n <= f.Max
	}
	return false
}

// inputLockOf is the lock of an input permission haspermission names. Each is its own:
// a player kept from moving still has move_left.
func inputLockOf(name string) (InputLock, bool) {
	switch name {
	case commandword.Camera:
		return LockCamera, true
	case commandword.Movement:
		return LockMovement, true
	case commandword.LateralMovement:
		return LockLateralMovement, true
	case commandword.Sneak:
		return LockSneak, true
	case commandword.Jump:
		return LockJump, true
	case commandword.Mount:
		return LockMount, true
	case commandword.Dismount:
		return LockDismount, true
	case commandword.MoveForward:
		return LockMoveForward, true
	case commandword.MoveBackward:
		return LockMoveBackward, true
	case commandword.MoveLeft:
		return LockMoveLeft, true
	case commandword.MoveRight:
		return LockMoveRight, true
	}
	return 0, false
}

// allowed reports whether a player with the locks has every input permission in the state
// asked for.
func (l InputLock) allowed(filters []command.PermissionFilter) bool {
	for _, f := range filters {
		if lock, ok := inputLockOf(f.Name); !ok || (l&lock == 0) != f.Enabled {
			return false
		}
	}
	return true
}

// entityProperties are the names of every entity type's properties, which has_property may
// name.
func (h *Host) entityProperties() []string {
	var names []string
	for _, t := range h.reg.EntityTypes.All() {
		d, ok := h.mobs.Definition(t.Name)
		if !ok {
			continue
		}
		for _, p := range d.Description.Properties {
			if !slices.Contains(names, p.Name) {
				names = append(names, p.Name)
			}
		}
	}
	return names
}

// entityEvents are the events of every entity type's definition, in alphabetical order, which
// /event and /summon offer.
func (h *Host) entityEvents() []string {
	var events []string
	for _, t := range h.reg.EntityTypes.All() {
		if d, ok := h.mobs.Definition(t.Name); ok {
			events = slices.AppendSeq(events, maps.Keys(d.Events))
		}
	}
	slices.Sort(events)
	return slices.Compact(events)
}
