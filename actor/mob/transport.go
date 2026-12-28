package mob

import (
	"encoding/json"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/world"
)

// transport_items' and the flower goals' hooks (behavior.ItemTransporter,
// behavior.FlowerOfferer). The mob reads containers while it thinks and changes its own
// hand at once; the container's side of a take or place, and its lid, run at Apply.

// TransportEnv is what an engine with containers implements on its Env.
type TransportEnv interface {
	// TransportContainers appends the containers whose block is in b.
	TransportContainers(r *world.Region, dst []behavior.TransportContainer, b behavior.Box) []behavior.TransportContainer
	// TransportContainer is the container at p.
	TransportContainer(r *world.Region, p behavior.Pos) (behavior.TransportContainer, bool)
	// PlanTransport is what a mob holding hand would hold after taking from the container
	// at p, or after placing in it; moved is false when nothing would move. It changes
	// nothing.
	PlanTransport(r *world.Region, p behavior.Pos, hand behavior.Item, rules behavior.TransportRules, place bool) (after behavior.Item, moved bool)
	// DoTransport is the container's side of the same move. Runs: Apply.
	DoTransport(r *world.Region, p behavior.Pos, hand behavior.Item, rules behavior.TransportRules, place bool)
	// HoldContainer opens the container at p for a mob, or lets go of it. Runs: Apply.
	HoldContainer(r *world.Region, p behavior.Pos, open bool)
}

// transporting is the transport and flower state of a mob.
type transporting struct {
	// open is the container the mob holds open.
	open    behavior.Pos
	hasOpen bool
	// rules are those of the take or place queued for Apply.
	rules behavior.TransportRules
	// offering is the flower offer and how long it has run.
	offering   bool
	offerTicks int32
}

func (m *Mob) transportEnv() (TransportEnv, bool) {
	e, ok := m.rt.Env.(TransportEnv)
	return e, ok && m.v.r != nil
}

// Containers implements behavior.ItemTransporter.
func (m *Mob) Containers(dst []behavior.TransportContainer, b behavior.Box) []behavior.TransportContainer {
	if e, ok := m.transportEnv(); ok {
		return e.TransportContainers(m.v.r, dst, b)
	}
	return dst
}

// Container implements behavior.ItemTransporter.
func (m *Mob) Container(p behavior.Pos) (behavior.TransportContainer, bool) {
	if e, ok := m.transportEnv(); ok {
		return e.TransportContainer(m.v.r, p)
	}
	return behavior.TransportContainer{}, false
}

// HoldsItem implements behavior.ItemTransporter.
func (m *Mob) HoldsItem() bool { return !m.equip[EquipMainhand].Empty() }

// SeesBlock implements behavior.ItemTransporter: a line from the mob's eyes to the block's
// middle, then to the middle of each face the eyes are outside of, that hits nothing or
// the block itself.
func (m *Mob) SeesBlock(p behavior.Pos) bool {
	if m.v.r == nil {
		return false
	}
	from := m.Eyes()
	x, y, z := float32(p.X), float32(p.Y), float32(p.Z)
	sees := func(to path.Vec3) bool {
		hit, ok := m.v.clip(from, to)
		return !ok || floor32(hit.X) == p.X && floor32(hit.Y) == p.Y && floor32(hit.Z) == p.Z
	}
	if sees(path.Vec3{X: x + 0.5, Y: y + 0.5, Z: z + 0.5}) {
		return true
	}
	faces := [...]struct {
		outside bool
		at      path.Vec3
	}{
		{from.X < x, path.Vec3{X: x, Y: y + 0.5, Z: z + 0.5}},
		{from.X > x+1, path.Vec3{X: x + 1, Y: y + 0.5, Z: z + 0.5}},
		{from.Y < y, path.Vec3{X: x + 0.5, Y: y, Z: z + 0.5}},
		{from.Y > y+1, path.Vec3{X: x + 0.5, Y: y + 1, Z: z + 0.5}},
		{from.Z < z, path.Vec3{X: x + 0.5, Y: y + 0.5, Z: z}},
		{from.Z > z+1, path.Vec3{X: x + 0.5, Y: y + 0.5, Z: z + 1}},
	}
	for _, f := range faces {
		if f.outside && sees(f.at) {
			return true
		}
	}
	return false
}

// OpenContainer implements behavior.ItemTransporter.
func (m *Mob) OpenContainer(p behavior.Pos) {
	t := &m.transport
	if t.hasOpen && t.open == p {
		return
	}
	m.CloseContainer()
	t.open, t.hasOpen = p, true
	m.do(op{kind: opHoldContainer, pos: p, n: 1})
}

// CloseContainer implements behavior.ItemTransporter.
func (m *Mob) CloseContainer() {
	t := &m.transport
	if !t.hasOpen {
		return
	}
	t.hasOpen = false
	m.do(op{kind: opHoldContainer, pos: t.open})
}

// TakeItems implements behavior.ItemTransporter.
func (m *Mob) TakeItems(p behavior.Pos, r behavior.TransportRules, simulate bool) bool {
	return m.moveItems(p, r, false, simulate)
}

// PlaceItems implements behavior.ItemTransporter.
func (m *Mob) PlaceItems(p behavior.Pos, r behavior.TransportRules, simulate bool) bool {
	return m.moveItems(p, r, true, simulate)
}

func (m *Mob) moveItems(p behavior.Pos, r behavior.TransportRules, place, simulate bool) bool {
	e, ok := m.transportEnv()
	if !ok {
		return false
	}
	hand := m.equip[EquipMainhand]
	after, moved := e.PlanTransport(m.v.r, p, hand, r, place)
	if !moved || simulate {
		return moved
	}
	m.transport.rules = r
	m.do(op{kind: opTransport, pos: p, item: hand, n: boolInt(place)})
	m.SetSlot(EquipMainhand, after)
	return true
}

// --- behavior.FlowerOfferer ---

// The flower offer's goal and the actor event that shows it.
const (
	actorEventOffer    = packet.ActorEventStartOfferFlower
	offerDefaultSecond = 20
)

// HasGoal implements behavior.FlowerOfferer.
func (m *Mob) HasGoal(id behavior.ID, name string) bool {
	if id == m.id {
		return m.inst.Components()[name] != nil
	}
	s := m.snapshotOf(id)
	return s != nil && s.comps[name] != nil
}

// OfferFlower implements behavior.FlowerOfferer. The event tells the clients how long the offer may last.
func (m *Mob) OfferFlower() {
	m.transport.offering, m.transport.offerTicks = true, 0
	ticks, _ := m.OfferDuration(m.id)
	m.do(op{kind: opActorEvent, n: actorEventOffer, data: ticks})
}

// OfferFlowerTicks implements behavior.FlowerOfferer.
func (m *Mob) OfferFlowerTicks(id behavior.ID) (int32, bool) {
	if id == m.id {
		return m.transport.offerTicks, m.transport.offering
	}
	if s := m.snapshotOf(id); s != nil {
		return s.offerTicks, s.offering
	}
	return 0, false
}

// StopOfferingFlower implements behavior.FlowerOfferer: the offer ends at Apply.
func (m *Mob) StopOfferingFlower(id behavior.ID, event int32) {
	m.do(op{kind: opStopOffer, id: id, n: event})
}

// OfferDuration implements behavior.FlowerOfferer.
func (m *Mob) OfferDuration(id behavior.ID) (int32, bool) {
	comps := m.inst.Components()
	if id != m.id {
		s := m.snapshotOf(id)
		if s == nil {
			return 0, false
		}
		comps = s.comps
	}
	raw, ok := comps[componentname.BehaviorOfferFlower]
	if !ok {
		return 0, false
	}
	c := struct {
		Seconds float32 `json:"max_offer_flower_duration"`
	}{Seconds: offerDefaultSecond}
	_ = json.Unmarshal(raw, &c)
	return int32(c.Seconds * 20), true
}

// stopOffer ends this mob's offer and shows it: as on BDS once when the flower is taken and again when the
// golem's goal ends. Runs: Apply.
func (m *Mob) stopOffer(event int32) {
	m.transport.offering = false
	m.do(op{kind: opActorEvent, n: event})
}

// flowerTick counts the offer's ticks.
func (m *Mob) flowerTick() {
	if m.transport.offering {
		m.transport.offerTicks++
	}
}
