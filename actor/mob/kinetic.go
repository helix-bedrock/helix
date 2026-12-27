package mob

import "github.com/helix-bedrock/entity/behavior"

// A kinetic weapon (a spear) as use_kinetic_weapon charges with it. The goal starts the
// charge; the engine reads the held item's minecraft:kinetic_weapon component through
// KineticHooks and deals the charge's hits each tick (KineticCharge), as BDS's kinetic
// damage system does.

// KineticCondition is one of a kinetic weapon's damage, knockback or dismount conditions.
type KineticCondition struct {
	// MinSpeed is the least speed of the wielder along its look, MinRelativeSpeed the least
	// speed of the wielder towards the target, both in blocks a second; 0 is no limit.
	MinSpeed, MinRelativeSpeed float32
	// MaxDuration is how many ticks after the delay the condition still holds; negative
	// holds for as long as the charge lasts.
	MaxDuration int32
}

// KineticWeapon is an item's minecraft:kinetic_weapon component.
type KineticWeapon struct {
	// Delay is how many ticks the charge waits before it hits.
	Delay int32
	// Reach and CreativeReach are how far along the look the weapon hits; a mob uses Reach.
	Reach, CreativeReach behavior.Range[float32]
	// HitboxMargin grows each target's box by half of it.
	HitboxMargin float32
	// DamageMultiplier and DamageModifier make the damage: floor(multiplier * relative speed
	// + modifier).
	DamageMultiplier, DamageModifier float32
	// Damage, Knockback and Dismount are nil when the weapon has no such condition.
	Damage, Knockback, Dismount *KineticCondition
}

// KineticHooks are the Hooks of mobs that charge with kinetic weapons. KineticWeapon runs
// in the mob's think and must only read.
type KineticHooks interface {
	// KineticWeapon is the item's minecraft:kinetic_weapon component, false without one.
	KineticWeapon(m *Mob, it behavior.Item) (KineticWeapon, bool)
}

// kineticHitGap is how many ticks a target is left alone after a charge hit it.
const kineticHitGap = 10

// kineticHit is a target the charge hit and the charge tick it did.
type kineticHit struct {
	id   behavior.ID
	tick int32
}

// KineticCharge is a running charge: the weapon, with its conditions' speeds scaled as the
// goal asked, the ticks since it started and whom it hit.
type KineticCharge struct {
	Weapon KineticWeapon
	// Ticks counts from 0 at the start.
	Ticks int32
	hits  []kineticHit
	on    bool
}

// HitRecently reports that the charge hit id within the last 10 ticks.
func (k *KineticCharge) HitRecently(id behavior.ID) bool {
	for _, h := range k.hits {
		if h.id == id {
			return k.Ticks-h.tick <= kineticHitGap
		}
	}
	return false
}

// Hit records that the charge hit id now.
func (k *KineticCharge) Hit(id behavior.ID) {
	for i := range k.hits {
		if k.hits[i].id == id {
			k.hits[i].tick = k.Ticks
			return
		}
	}
	k.hits = append(k.hits, kineticHit{id: id, tick: k.Ticks})
}

// Done reports that every condition the weapon has ran out: the charge ends then. A
// condition without an end keeps it going.
func (k *KineticCharge) Done() bool {
	var last int32
	for _, c := range [3]*KineticCondition{k.Weapon.Damage, k.Weapon.Knockback, k.Weapon.Dismount} {
		if c == nil {
			continue
		}
		if c.MaxDuration < 0 {
			return false
		}
		last = max(last, c.MaxDuration)
	}
	return k.Ticks >= k.Weapon.Delay+last
}

// Kinetic is the mob's running charge, nil without one. Runs: outside its think.
func (m *Mob) Kinetic() *KineticCharge {
	if !m.kinetic.on {
		return nil
	}
	return &m.kinetic
}

// heldKinetic is the held item's kinetic weapon.
func (m *Mob) heldKinetic() (KineticWeapon, bool) {
	h, ok := m.hooks.(KineticHooks)
	if !ok {
		return KineticWeapon{}, false
	}
	it := m.Equipment(EquipMainhand)
	if it.Empty() {
		return KineticWeapon{}, false
	}
	return h.KineticWeapon(m, it)
}

// --- behavior.KineticWielder ---

// KineticReach implements behavior.KineticWielder: a mob has no game mode, so the weapon's
// reach.
func (m *Mob) KineticReach() (behavior.Range[float32], bool) {
	w, ok := m.heldKinetic()
	return w.Reach, ok
}

// StartKineticCharge implements behavior.KineticWielder: the held weapon's charge, its
// reach times reachScale and its conditions' speeds times speedScale, and the using item flag.
func (m *Mob) StartKineticCharge(reachScale, speedScale float32) {
	if m.kinetic.on {
		return
	}
	w, ok := m.heldKinetic()
	if !ok {
		return
	}
	w.Reach = behavior.Range[float32]{Min: w.Reach.Min * reachScale, Max: w.Reach.Max * reachScale}
	w.Damage, w.Knockback, w.Dismount = scaledCondition(w.Damage, speedScale), scaledCondition(w.Knockback, speedScale), scaledCondition(w.Dismount, speedScale)
	m.kinetic = KineticCharge{Weapon: w, hits: m.kinetic.hits[:0], on: true}
	m.SetFlag(behavior.FlagUsingItem, true)
}

// scaledCondition is a copy of c with both speeds times s.
func scaledCondition(c *KineticCondition, s float32) *KineticCondition {
	if c == nil {
		return nil
	}
	n := *c
	n.MinSpeed, n.MinRelativeSpeed = n.MinSpeed*s, n.MinRelativeSpeed*s
	return &n
}

// KineticCharging implements behavior.KineticWielder.
func (m *Mob) KineticCharging() bool { return m.kinetic.on }

// StopKineticCharge implements behavior.KineticWielder; the engine calls it too when the
// charge runs out.
func (m *Mob) StopKineticCharge() {
	if !m.kinetic.on {
		return
	}
	m.kinetic.on = false
	m.SetFlag(behavior.FlagUsingItem, false)
}

var _ behavior.KineticWielder = (*Mob)(nil)
