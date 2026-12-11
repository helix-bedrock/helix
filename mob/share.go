package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix-data/entityname"
)

// share_items (villagers handing each other food) on Helix's mobs, matching BDS
// 1.26.60's goal and its throw. A mob reads another's shareables and inventory while every
// mob thinks on its own core, so it reads them from the other's snapshot: the copy taken
// before the think phase, as it reads positions.

// The throw of a shared item, matching BDS: from the drop point plus the mob's motion,
// toward the target's position at a tenth of the distance per tick, a fifth of a block
// up.
const (
	shareThrowScale = 0.1
	shareThrowLift  = 0.2
)

// The drop point's offset, the one every actor starts with: 0.2 down from the head and
// 0.15 ahead, turned with the yaw.
const (
	attachDrop      = 4
	attachDropDown  = 0.2
	attachDropAhead = 0.15
)

// dropPos is the drop attach point: the head offset plus the drop offset, turned with the
// rotation's yaw, from the position at the start of the tick (BDS reads the attach point
// with no interpolation).
func (m *Mob) dropPos() behavior.Vec3 {
	up, ahead := float32(0), float32(0)
	switch {
	case m.typ == "minecraft:pufferfish" || m.typ == entityname.Guardian || m.typ == entityname.ElderGuardian:
	case m.breath.base:
		up = mobHeadUp * m.body.Height
	default:
		up, ahead = m.breath.up*m.body.Height, m.breath.forward*m.body.Width
	}
	up -= attachDropDown
	ahead += attachDropAhead
	a := float64(m.yaw * -math.Pi / 180)
	p := m.body.PrevPos
	return behavior.Vec3{X: p.X + ahead*float32(math.Sin(a)), Y: p.Y + up, Z: p.Z + ahead*float32(math.Cos(a))}
}

// snapshotShares copies what other mobs' share_items read: the shareables, the hands and
// the inventory. Nothing is allocated once the copy has the inventory's size.
func (m *Mob) snapshotShares(s *Snapshot) {
	s.hasShares = m.hasItems && m.items.Shareables != nil
	if !s.hasShares {
		s.shares = behavior.Items{}
		return
	}
	s.shares = behavior.Items{Rules: m.rt.ItemRules, Shareables: m.items.Shareables, Hands: s.equip[:EquipOffhand+1]}
	if m.items.Inventory != nil {
		s.inv.rules = m.rt.ItemRules
		s.inv.slots = append(s.inv.slots[:0], m.inv.slots...)
		s.shares.Inventory = &s.inv
	}
}

// ItemsOf is another mob's shareables and inventory as its snapshot holds them, nil for
// an entity without shareables. Only read it: it is a copy.
func (m *Mob) ItemsOf(a behavior.Actor) *behavior.Items {
	s, ok := a.(*Snapshot)
	if !ok || !s.hasShares {
		return nil
	}
	return &s.shares
}

// --- behavior.Sharer ---

// Shareable reports shareables and an inventory.
func (m *Mob) Shareable() bool { return m.hasItems && m.items.Shareable() }

// ShareOffers appends what the mob may give away.
func (m *Mob) ShareOffers(dst []behavior.ShareOffer) []behavior.ShareOffer {
	if !m.hasItems {
		return dst
	}
	return m.items.ShareOffers(dst)
}

// SharesWith reports a mob with shareables.
func (m *Mob) SharesWith(a behavior.Actor) bool { return m.hasItems && m.items.SharesWith(a) }

// ShareWanted reports the other mob wanting more of the item than its hand holds.
func (m *Mob) ShareWanted(other behavior.Actor, it behavior.Item) bool {
	return m.hasItems && m.items.ShareWanted(other, it)
}

// TakeShare takes the offered stack out of the inventory.
func (m *Mob) TakeShare(o behavior.ShareOffer) behavior.Item {
	if !m.hasItems {
		return behavior.Item{}
	}
	return m.items.TakeShare(o)
}

// StoreItem puts a stack back in the inventory.
func (m *Mob) StoreItem(it behavior.Item) {
	if m.hasItems {
		m.items.StoreItem(it)
	}
}

// ThrowItem throws the stack toward p, at Apply.
func (m *Mob) ThrowItem(it behavior.Item, p behavior.Vec3) {
	if it.Empty() {
		return
	}
	from := m.dropPos()
	vel := behavior.Vec3{
		X: (p.X - from.X) * shareThrowScale,
		Y: (p.Y-from.Y)*shareThrowScale + shareThrowLift,
		Z: (p.Z - from.Z) * shareThrowScale,
	}
	at := behavior.Vec3{X: from.X + m.body.Vel.X, Y: from.Y + m.body.Vel.Y, Z: from.Z + m.body.Vel.Z}
	m.do(op{kind: opThrowItem, item: it, at: at, dir: vel})
}

var _ behavior.Sharer = (*Mob)(nil)
