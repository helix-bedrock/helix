package player

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
)

// A mob's kinetic weapon charge (a zombie with a spear), as BDS 1.26.60's kinetic damage
// system runs it each tick once the delay is over:
//
//   - the targets are the players and mobs whose box, grown by half the hitbox margin,
//     meets the line along the mob's look (head yaw and pitch) from its head, between the
//     reach's ends, with no block in front of them; not the mob's vehicle, its riders or
//     those on the same vehicle; one hit is left alone for 10 ticks;
//   - the speeds are each one's posDelta (its vehicle's while riding) along the look, in
//     blocks a second: the mob's own, and its own less the target's (relative);
//   - each condition holds while the speeds reach its minimums (0 is none) and its
//     max_duration after the delay has not run out;
//   - damage hurts by floor(damage_multiplier * relative + damage_modifier), at least 0, plus
//     the mob's attack damage, the held item's melee enchantments and the mob's effects (not
//     the item's own damage); knockback pushes as a melee hit does; dismount takes a player
//     target off its vehicle;
//   - the charge ends once every condition ran out.
//
// Not done: players charging with spears (and their jab), mob targets dismounting, the
// targets' order (BDS's search order was not read).

// kineticHead is the attach point the charge looks from.
const kineticHead = 3

// kineticSpeedScale turns a posDelta into blocks a second.
const kineticSpeedScale = 20

// kineticSearch is how far past the line's ends entities are looked for: a target's box
// may stick out of its position this far.
const kineticSearch = 3

// kineticDef is the minecraft:kinetic_weapon JSON.
type kineticDef struct {
	Delay            int32                   `json:"delay"`
	Reach            behavior.Range[float32] `json:"reach"`
	CreativeReach    behavior.Range[float32] `json:"creative_reach"`
	HitboxMargin     float32                 `json:"hitbox_margin"`
	DamageMultiplier float32                 `json:"damage_multiplier"`
	DamageModifier   float32                 `json:"damage_modifier"`
	Damage           *kineticCondDef         `json:"damage_conditions"`
	Knockback        *kineticCondDef         `json:"knockback_conditions"`
	Dismount         *kineticCondDef         `json:"dismount_conditions"`
}

// kineticCondDef is one of its conditions.
type kineticCondDef struct {
	MinSpeed         float32 `json:"min_speed"`
	MinRelativeSpeed float32 `json:"min_relative_speed"`
	MaxDuration      int32   `json:"max_duration"`
}

func (c *kineticCondDef) cond() *mob.KineticCondition {
	if c == nil {
		return nil
	}
	return &mob.KineticCondition{MinSpeed: c.MinSpeed, MinRelativeSpeed: c.MinRelativeSpeed, MaxDuration: c.MaxDuration}
}

// loadKinetic reads every vanilla item's minecraft:kinetic_weapon.
func loadKinetic() (map[string]mob.KineticWeapon, error) {
	defs, err := data.ItemDefinitions()
	if err != nil {
		return nil, fmt.Errorf("player: kinetic weapons: %w", err)
	}
	out := map[string]mob.KineticWeapon{}
	for name, raw := range defs {
		var def struct {
			Item struct {
				Components struct {
					Kinetic *kineticDef `json:"minecraft:kinetic_weapon"`
				} `json:"components"`
			} `json:"minecraft:item"`
		}
		if err := json.Unmarshal(raw, &def); err != nil {
			return nil, fmt.Errorf("player: kinetic weapons: item %s: %w", name, err)
		}
		k := def.Item.Components.Kinetic
		if k == nil {
			continue
		}
		out[name] = mob.KineticWeapon{
			Delay: k.Delay, Reach: k.Reach, CreativeReach: k.CreativeReach, HitboxMargin: k.HitboxMargin,
			DamageMultiplier: k.DamageMultiplier, DamageModifier: k.DamageModifier,
			Damage: k.Damage.cond(), Knockback: k.Knockback.cond(), Dismount: k.Dismount.cond(),
		}
	}
	return out, nil
}

// KineticWeapon implements mob.KineticHooks.
func (o *Mob) KineticWeapon(_ *mob.Mob, it behavior.Item) (mob.KineticWeapon, bool) {
	if o.s.game == nil {
		return mob.KineticWeapon{}, false
	}
	w, ok := o.s.game.kinetic[it.Name]
	return w, ok
}

// tickKinetic runs the charge one tick: its hits once the delay is over, then the end.
func (o *Mob) tickKinetic(r *world.Region) {
	k := o.m.Kinetic()
	if k.Ticks >= k.Weapon.Delay {
		o.kineticHits(r, k)
	}
	k.Ticks++
	if k.Done() {
		o.m.StopKineticCharge()
	}
}

// kineticTarget is one entity the charge may hit.
type kineticTarget struct {
	e *world.Entity
	p *Player
	m *Mob
}

// kineticHits hits whatever the charge meets now.
func (o *Mob) kineticHits(r *world.Region, k *mob.KineticCharge) {
	if o.items.stacks[mob.EquipMainhand].Empty() {
		return
	}
	pitch, _, head, _ := o.m.Rotation()
	dir := lookVector(head, pitch)
	origin := mglVec(o.m.AttachPos(kineticHead))
	reach, margin := k.Weapon.Reach, k.Weapon.HitboxMargin*0.5
	a, b := origin.Add(dir.Mul(reach.Min)), origin.Add(dir.Mul(reach.Max))
	lo := mgl32.Vec3{min(a[0], b[0]) - kineticSearch, 0, min(a[2], b[2]) - kineticSearch}
	hi := mgl32.Vec3{max(a[0], b[0]) + kineticSearch, 0, max(a[2], b[2]) + kineticSearch}
	var buf [16]*world.Entity
	found := r.AppendEntitiesIn(buf[:0], lo[0], lo[2], hi[0], hi[2])
	myVel := o.s.rootDelta(r, o.entity)
	mySpeed := dir.Dot(myVel) * kineticSpeedScale
	for _, e := range found {
		t, ok := o.kineticCandidate(r, e)
		if !ok || k.HitRecently(behavior.ID(e.UniqueID())) {
			continue
		}
		blo, bhi, _, ok := o.s.EntityBox(e)
		if !ok {
			continue
		}
		grow := mgl32.Vec3{margin, margin, margin}
		enter, ok := segmentBox(origin, dir, blo.Sub(grow), bhi.Add(grow), reach.Min, reach.Max)
		if !ok || o.s.rayBlocked(r, origin, origin.Add(dir.Mul(enter))) {
			continue
		}
		rel := mySpeed - dir.Dot(o.s.rootDelta(r, e))*kineticSpeedScale
		o.kineticHit(r, k, t, mySpeed, rel)
	}
}

// kineticCandidate is e as a target: a living player or mob that is not the mob, its
// vehicle, its rider or on its vehicle.
func (o *Mob) kineticCandidate(r *world.Region, e *world.Entity) (kineticTarget, bool) {
	if e == o.entity {
		return kineticTarget{}, false
	}
	t := kineticTarget{e: e}
	switch v := e.Owner().(type) {
	case *Player:
		if v.entity == nil || v.dead() || v.gameMode == GameModeSpectator {
			return t, false
		}
		t.p = v
	case *Mob:
		if v.gone || v.Dead() || v.stand != nil {
			return t, false
		}
		t.m = v
	default:
		return t, false
	}
	mine, theirs := o.s.vehicleOf(r, o.entity), o.s.vehicleOf(r, e)
	me := o.entity.UniqueID()
	if theirs == me || mine == e.UniqueID() || mine != 0 && mine == theirs {
		return t, false
	}
	return t, true
}

// kineticHit is one target the charge met, with the mob's speed along its look and its
// speed towards the target.
func (o *Mob) kineticHit(r *world.Region, k *mob.KineticCharge, t kineticTarget, speed, rel float32) {
	w := &k.Weapon
	damage := kineticHolds(w.Damage, k, speed, rel)
	knock := kineticHolds(w.Knockback, k, speed, rel)
	dismounted := false
	if kineticHolds(w.Dismount, k, speed, rel) && t.p != nil && t.p.vehicle != nil {
		letOff(t.p.vehicle, t.p)
		dismounted = true
	}
	if !damage && !knock {
		if dismounted {
			k.Hit(behavior.ID(t.e.UniqueID()))
		}
		return
	}
	var amount float32
	if damage {
		base := max(float32(math.Floor(float64(w.DamageMultiplier*rel+w.DamageModifier))), 0)
		amount = o.kineticDamage(t, base)
	}
	var hurt bool
	if t.p != nil {
		hurt = o.hitPlayer(r, t.p, amount, knock)
	} else {
		hurt = o.hitMob(r, t.m, amount, knock)
	}
	if hurt || dismounted {
		k.Hit(behavior.ID(t.e.UniqueID()))
	}
}

// kineticHolds reports that condition c holds now.
func kineticHolds(c *mob.KineticCondition, k *mob.KineticCharge, speed, rel float32) bool {
	if c == nil {
		return false
	}
	if !atLeast(speed, c.MinSpeed) || !atLeast(rel, c.MinRelativeSpeed) {
		return false
	}
	return c.MaxDuration < 0 || k.Ticks < k.Weapon.Delay+c.MaxDuration
}

// atLeast is v >= least, a least of about 0 being no limit.
func atLeast(v, least float32) bool {
	return v >= least || float32(math.Abs(float64(least))) <= 1.1920929e-07
}

// kineticDamage is a charge hit's damage: base, the mob's attack damage, the held item's
// melee enchantments on the target summed and rounded down, then its effects' Attack hooks.
func (o *Mob) kineticDamage(t kineticTarget, base float32) float32 {
	var target Living
	if t.p != nil {
		target = t.p
	} else {
		target = t.m
	}
	v := base + o.m.MeleeDamage()
	if held := o.items.stacks[mob.EquipMainhand]; !held.Empty() && o.s.game != nil {
		var melee float32
		enchantLevels(held, func(id, level int16) {
			if e, ok := o.s.game.enchant(id); ok && e.Melee != nil {
				melee += e.Melee(nil, level, target)
			}
		})
		v += float32(math.Floor(float64(melee)))
	}
	for _, e := range *o.m.Effects() {
		if def, ok := o.effectDef(e.ID); ok && def.Attack != nil {
			v = def.Attack(e.Amplifier, v)
		}
	}
	return v
}

// lookVector is the unit vector of a yaw and pitch in degrees.
func lookVector(yaw, pitch float32) mgl32.Vec3 {
	y, p := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
	return mgl32.Vec3{float32(-math.Sin(y) * math.Cos(p)), float32(-math.Sin(p)), float32(math.Cos(y) * math.Cos(p))}
}

// segmentBox is where the line from o along unit d enters the box, if it meets it between
// t0 and t1.
func segmentBox(o, d, lo, hi mgl32.Vec3, t0, t1 float32) (float32, bool) {
	enter, exit := t0, t1
	for i := range 3 {
		if d[i] == 0 {
			if o[i] < lo[i] || o[i] > hi[i] {
				return 0, false
			}
			continue
		}
		a, b := (lo[i]-o[i])/d[i], (hi[i]-o[i])/d[i]
		if a > b {
			a, b = b, a
		}
		enter, exit = max(enter, a), min(exit, b)
		if enter > exit {
			return 0, false
		}
	}
	return enter, true
}

// vehicleOf is the unique ID of what e rides, 0 for nothing.
func (s *Host) vehicleOf(r *world.Region, e *world.Entity) int64 {
	switch v := e.Owner().(type) {
	case *Player:
		if v.vehicle != nil {
			return v.vehicle.rideEntity().UniqueID()
		}
	case *Mob:
		if id := v.m.Vehicle(); id != behavior.NoID {
			return int64(id)
		}
	}
	return 0
}

// rootDelta is e's posDelta, its vehicle's while it rides.
func (s *Host) rootDelta(r *world.Region, e *world.Entity) mgl32.Vec3 {
	switch v := e.Owner().(type) {
	case *Player:
		if v.vehicle != nil {
			return v.vehicle.rideMoved()
		}
		return v.move.velocity
	case *Mob:
		if id := v.m.Vehicle(); id != behavior.NoID {
			if veh, ok := s.entityByID(r, id).(vehicle); ok {
				return veh.rideMoved()
			}
		}
		return v.rideMoved()
	}
	return mgl32.Vec3{}
}
