package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// seenDetail is what a selector asks of an entity of another region besides its place
// (world.Seen.Detail). One is never changed, only swapped for another.
type seenDetail struct {
	// name is EntityTarget.Name, families its type families.
	name     string
	families []string
	// typ is its type, feet how far its position lies above its feet, and mob whether it can
	// have effects.
	typ  string
	feet float32
	mob  bool
	// eye is how far its eyes are above its feet (EntityTarget.eyeHeight).
	eye float32
	// def is a mob's entity file, for its events.
	def *definition.Definition
	// items are what it has for hasitem, defs and values its properties for has_property;
	// they are brought up to date once a second.
	items  entityItems
	defs   []definition.Property
	values []definition.Value
}

// detail is what is known of an entity of another region, nil for one of the command's own.
func (t EntityTarget) detail() *seenDetail {
	if t.seen == nil {
		return nil
	}
	d, _ := t.seen.Detail.(*seenDetail)
	return d
}

// eyeHeight is how far the entity's eyes are above its feet: a mob's own eye height, 0 for
// an entity that is no mob. Runs: the entity's region, or anywhere for one of another region.
func (t EntityTarget) eyeHeight() float32 {
	if t.seen != nil {
		if d := t.detail(); d != nil {
			return d.eye
		}
		return 0
	}
	if t.e == nil {
		return 0
	}
	if m, ok := t.e.Owner().(*Mob); ok {
		return m.m.EyeHeight()
	}
	return 0
}

// position is the entity's position, as Entity.Position.
func (t EntityTarget) position() mgl32.Vec3 {
	if t.seen != nil {
		return t.seen.Pos
	}
	return t.e.Position()
}

// Rotation is the entity's rotation.
func (t EntityTarget) Rotation() world.Rotation {
	if t.seen != nil {
		return t.seen.Rot
	}
	return t.e.Rotation()
}

// ensureReady has a mob that has not ticked since it loaded know its families and size. Runs:
// owner.
func (t EntityTarget) ensureReady() {
	if m, ok := t.e.Owner().(*Mob); ok {
		if r := t.e.Region(); r != nil {
			m.m.EnsureReady(r)
		}
	}
}

// lookAtEntity is the world.EntityLook of every dimension.
func (h *Host) lookAtEntity(e *world.Entity, s *world.Seen, all bool) {
	t := EntityTarget{e: e}
	t.ensureReady()
	s.Lo, s.Hi = t.body(h)
	l, ok := e.Owner().(Living)
	s.Dead = ok && l.Dead()
	d, _ := s.Detail.(*seenDetail)
	typ := t.entityType()
	if d != nil && d.typ != typ {
		// Another entity's, written down before this one.
		d = nil
	}
	name, families, eye := t.Name(), t.families(h), t.eyeHeight()
	same := d != nil && d.name == name && d.eye == eye && slices.Equal(d.families, families)
	if same && !all {
		return
	}
	next := seenDetail{name: name, families: families, typ: typ, feet: t.feetOffset(), mob: t.IsMob(), eye: eye}
	if m, ok := e.Owner().(*Mob); ok {
		next.def = m.m.Definition()
	}
	if d != nil {
		next.items, next.defs, next.values = d.items, d.defs, d.values
	}
	if all {
		same = t.lookInside(&next) && same
	}
	if !same {
		next.families = slices.Clone(families)
		s.Detail = &next
	}
}

// lookInside brings the items and properties of d up to date and reports whether they were.
func (t EntityTarget) lookInside(d *seenDetail) bool {
	same := true
	if m, ok := t.e.Owner().(*Mob); ok {
		defs, values := m.m.Properties()
		if !slices.Equal(d.values, values) {
			d.defs, d.values, same = defs, slices.Clone(values), false
		}
	}
	if !t.sameItems(&d.items) {
		d.items, same = t.items(), false
	}
	return same
}

// entityItems are the items of an entity as hasitem looks at them.
type entityItems struct {
	// equip is what it wears and holds, by mob equipment slot; nil when it has nothing there.
	equip []seenItem
	// slots are its own slots, the first equipped of them for what it wears; chestSize is how
	// many of a chest follow them.
	slots     []seenItem
	equipped  int
	chestSize int
	// tack is set when its saddle and armour have slot names of their own (containerPart).
	tack bool
	// chest is the chest of a cart or boat.
	chest []seenItem
}

// chestOf is the chest a cart or boat carries, nil for none.
func (t EntityTarget) chestOf() *Chest {
	switch o := t.e.Owner().(type) {
	case *Minecart:
		return o.chest
	case *Boat:
		return o.chest
	}
	return nil
}

// equipSeen is the mob's stack in an equipment slot, the body slot as it is shown.
func (m *Mob) equipSeen(slot int) seenItem {
	if slot == mob.EquipBody {
		body := m.bodyItem()
		return seenStack(&body)
	}
	return seenStack(&m.items.stacks[slot])
}

// items copies what the entity has now. Runs: owner.
func (t EntityTarget) items() entityItems {
	var v entityItems
	if m, ok := t.e.Owner().(*Mob); ok {
		for slot := range m.items.stacks {
			s := m.equipSeen(slot)
			if s.name != "" && v.equip == nil {
				v.equip = make([]seenItem, len(m.items.stacks))
			}
			if v.equip != nil {
				v.equip[slot] = s
			}
		}
		slots := m.m.Inventory()
		v.tack = m.m.NamesTack()
		v.equipped, v.chestSize = min(len(m.m.EquipSlots()), len(slots)), m.m.ChestSlots()
		for i := range slots {
			v.slots = append(v.slots, seenMobItem(&slots[i]))
		}
	}
	if c := t.chestOf(); c != nil {
		inv := c.ownInventory()
		v.chest = make([]seenItem, inv.Size())
		for i := range v.chest {
			if s := inv.At(i); s != nil {
				v.chest[i] = seenStack(s)
			}
		}
	}
	return v
}

// sameItems reports whether v is what the entity has now. Runs: owner.
func (t EntityTarget) sameItems(v *entityItems) bool {
	if m, ok := t.e.Owner().(*Mob); ok {
		for slot := range m.items.stacks {
			s := m.equipSeen(slot)
			if v.equip == nil && s.name != "" || v.equip != nil && v.equip[slot] != s {
				return false
			}
		}
		slots := m.m.Inventory()
		if len(slots) != len(v.slots) || len(slots) > 0 && v.equipped != min(len(m.m.EquipSlots()), len(slots)) || len(slots) > 0 && v.chestSize != m.m.ChestSlots() {
			return false
		}
		for i := range slots {
			if seenMobItem(&slots[i]) != v.slots[i] {
				return false
			}
		}
	}
	c := t.chestOf()
	if c == nil {
		return v.chest == nil
	}
	inv := c.ownInventory()
	if inv.Size() != len(v.chest) {
		return false
	}
	for i := range v.chest {
		now := seenItem{}
		if s := inv.At(i); s != nil {
			now = seenStack(s)
		}
		if now != v.chest[i] {
			return false
		}
	}
	return true
}

// slotInventory is the location of a filter for the slots of a chest an entity carries.
const slotInventory = "slot.inventory"

// count is how many of the items a filter asks for there are, by the rules of
// EntityTarget.count.
func (v *entityItems) count(f *command.ItemFilter) int32 {
	n := int32(0)
	only, one := mob.EquipSlotByName(f.Location)
	for slot := range v.equip {
		if one && slot == only || !one && f.Location == "" && slot != mob.EquipMainhand {
			v.equip[slot].add(f, 0, &n)
		}
	}
	if first, last, ok := containerPart(f.Location, len(v.slots), v.equipped, v.chestSize, v.tack); ok {
		for i := first; i < last; i++ {
			v.slots[i].add(f, i-first, &n)
		}
	}
	if f.Location == "" || f.Location == slotInventory {
		for i := range v.chest {
			v.chest[i].add(f, i, &n)
		}
	}
	return n
}

// appendSeenEntities adds the entities outside the regions looked at that pass the selector's
// arguments, as they were last written down: those of other regions unless in leaves them out,
// and those of the released chunks that BDS keeps. Runs: the source's region.
func (h *Host) appendSeenEntities(list []selected, in selectorSight, f *selectorFilter) []selected {
	var r *world.Region
	if len(in.regions) > 0 {
		r = in.regions[0]
	}
	var within world.SeenWithin
	within.Lo, within.Hi, within.Bounded = f.reach()
	others := in.others
	if r != nil && r.Dimension() == f.dim && within.Bounded && r.CoversAround(within.Lo, within.Hi) {
		others = false
	}
	var seen []world.SeenEntity
	for _, d := range [...]*world.Dimension{h.overworld, h.nether, h.end} {
		if d == nil || f.elsewhere(d) {
			continue
		}
		seen = d.AppendSeen(seen[:0], r, others, within)
		for i := range seen {
			s := seen[i].Seen
			t := EntityTarget{e: seen[i].Entity, rest: seen[i].Rest, seen: &s}
			if h.matchesEntity(t, f) {
				list = append(list, selected{t: t, dist: s.Pos.Sub(f.at).Len()})
			}
		}
	}
	return list
}

// OnSource reports whether a source's command may work on t at once: a player as RunsOn says,
// an entity of the region the command runs on. Otherwise use RunOnTarget. Runs: the source's
// region.
func OnSource(src command.Source, t command.Target) bool {
	switch t := t.(type) {
	case *Player:
		return RunsOn(src, t)
	case EntityTarget:
		return t.seen == nil
	}
	return true
}

// RunOnTarget runs fn on the region of a target on another one, at that region's next tick,
// with the target as it is found there. It is dropped when the target is gone by then. Runs:
// anywhere.
func RunOnTarget(t command.Target, fn func(t command.Target)) {
	switch t := t.(type) {
	case *Player:
		t.Run(func(p *Player) { fn(p) })
	case EntityTarget:
		run := func(_ *world.Region, e *world.Entity) { fn(EntityTarget{e: e}) }
		if t.rest != nil {
			t.rest.Do(run)
			return
		}
		t.e.Do(run)
	}
}
