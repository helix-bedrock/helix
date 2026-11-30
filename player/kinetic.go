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

// A kinetic weapon charge (a zombie or a player with a spear), as BDS 1.26.60's kinetic damage
// system runs it each tick: its hits once the delay is over, then the end once every
// condition ran out, else the next tick (BDS's systems run in that order):
//
//   - the targets are the players and mobs whose box, grown by half the hitbox margin,
//     meets the line along the wielder's look (head yaw and pitch) from its head, between
//     the reach's ends (a creative player's creative reach), with no block in front of
//     them; not the wielder's vehicle, its riders or those on the same vehicle; a player
//     wielder only hits players where PvP is on and it may attack them; one hit is left
//     alone for 10 ticks. They come in the order the world finds them: BDS does not sort
//     them either;
//   - the speeds are each one's posDelta (its vehicle's while riding) along the look, in
//     blocks a second: the wielder's own, and its own less the target's (relative);
//   - each condition holds while the speeds reach its minimums (0 is none) and its
//     max_duration after the delay has not run out;
//   - dismount takes a target that rides something off it, player or mob;
//   - damage hurts by floor(damage_multiplier * relative + damage_modifier), at least 0, plus
//     the wielder's attack damage, the held item's melee enchantments and its effects (not
//     the item's own damage); knockback pushes as a melee hit does;
//   - a player wielder whose hit landed (or dismounted) pays attack exhaustion, shows
//     critical hit particles by its speed and wears its spear as a melee hit does, and has
//     its inventory sent after a tick with hits.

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

// spearItems are the vanilla items' spear components.
type spearItems struct {
	kinetic  map[string]mob.KineticWeapon
	piercing map[string]piercingWeapon
	swing    map[string]swingSounds
	cooldown map[string]attackCooldown
}

// loadKinetic reads every vanilla item's minecraft:kinetic_weapon, minecraft:piercing_weapon,
// minecraft:swing_sounds and attack minecraft:cooldown.
func loadKinetic() (spearItems, error) {
	out := spearItems{kinetic: map[string]mob.KineticWeapon{}, piercing: map[string]piercingWeapon{}, swing: map[string]swingSounds{}, cooldown: map[string]attackCooldown{}}
	defs, err := data.ItemDefinitions()
	if err != nil {
		return out, fmt.Errorf("player: kinetic weapons: %w", err)
	}
	for name, raw := range defs {
		var def struct {
			Item struct {
				Components struct {
					Kinetic  *kineticDef     `json:"minecraft:kinetic_weapon"`
					Piercing *piercingWeapon `json:"minecraft:piercing_weapon"`
					Swing    *swingSounds    `json:"minecraft:swing_sounds"`
					Cooldown *struct {
						Category string  `json:"category"`
						Duration float32 `json:"duration"`
						Type     string  `json:"type"`
					} `json:"minecraft:cooldown"`
				} `json:"components"`
			} `json:"minecraft:item"`
		}
		if err := json.Unmarshal(raw, &def); err != nil {
			return out, fmt.Errorf("player: kinetic weapons: item %s: %w", name, err)
		}
		c := def.Item.Components
		if c.Piercing != nil {
			out.piercing[name] = *c.Piercing
		}
		if c.Swing != nil {
			out.swing[name] = *c.Swing
		}
		if cd := c.Cooldown; cd != nil && cd.Type == "attack" {
			out.cooldown[name] = attackCooldown{Category: cd.Category, Ticks: int32(cd.Duration * ticksPerSecond)}
		}
		k := c.Kinetic
		if k == nil {
			continue
		}
		out.kinetic[name] = mob.KineticWeapon{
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

// tickKinetic runs the mob's charge one tick: its hits once the delay is over, then the
// end, else the next tick.
func (o *Mob) tickKinetic(r *world.Region) {
	k := o.m.Kinetic()
	if k.Ticks >= k.Weapon.Delay && !o.items.stacks[mob.EquipMainhand].Empty() {
		pitch, _, head, _ := o.m.Rotation()
		w := spearWielder{e: o.entity, m: o, origin: mglVec(o.m.AttachPos(kineticHead)), dir: lookVector(head, pitch)}
		o.s.kineticHits(r, w, k, k.Weapon.Reach)
	}
	if k.Done() {
		o.m.StopKineticCharge()
		return
	}
	k.Ticks++
}

// spearWielder is who holds a spear: a mob or a player, where its head is and where it
// looks.
type spearWielder struct {
	e           *world.Entity
	m           *Mob
	p           *Player
	origin, dir mgl32.Vec3
}

// kineticTarget is one entity a spear may hit.
type kineticTarget struct {
	e *world.Entity
	p *Player
	m *Mob
}

// living is the target as a Living.
func (t kineticTarget) living() Living {
	if t.p != nil {
		return t.p
	}
	return t.m
}

// spearTargets appends the targets the spear meets along the wielder's look within reach,
// each box grown by half of margin, those behind a block left out, in the order the region
// finds them.
func (s *Host) spearTargets(r *world.Region, w spearWielder, reach behavior.Range[float32], margin float32, out []kineticTarget) []kineticTarget {
	a, b := w.origin.Add(w.dir.Mul(reach.Min)), w.origin.Add(w.dir.Mul(reach.Max))
	lo := mgl32.Vec3{min(a[0], b[0]) - kineticSearch, 0, min(a[2], b[2]) - kineticSearch}
	hi := mgl32.Vec3{max(a[0], b[0]) + kineticSearch, 0, max(a[2], b[2]) + kineticSearch}
	var buf [16]*world.Entity
	found := r.AppendEntitiesIn(buf[:0], lo[0], lo[2], hi[0], hi[2])
	grow := mgl32.Vec3{margin * 0.5, margin * 0.5, margin * 0.5}
	for _, e := range found {
		t, ok := s.spearCandidate(r, w, e)
		if !ok {
			continue
		}
		blo, bhi, _, ok := s.EntityBox(e)
		if !ok {
			continue
		}
		enter, ok := segmentBox(w.origin, w.dir, blo.Sub(grow), bhi.Add(grow), reach.Min, reach.Max)
		if !ok || s.rayBlocked(r, w.origin, w.origin.Add(w.dir.Mul(enter))) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// spearCandidate is e as a target: a living player or mob that is not the wielder, its
// vehicle, its rider or on its vehicle; a player wielder must be allowed to attack it.
func (s *Host) spearCandidate(r *world.Region, w spearWielder, e *world.Entity) (kineticTarget, bool) {
	if e == w.e {
		return kineticTarget{}, false
	}
	t := kineticTarget{e: e}
	switch v := e.Owner().(type) {
	case *Player:
		if v.entity == nil || v.dead() || v.gameMode == GameModeSpectator {
			return t, false
		}
		if w.p != nil && (!w.p.abilities.Flag(AbilityAttackPlayers) || !s.level.PVP) {
			return t, false
		}
		t.p = v
	case *Mob:
		if v.gone || v.Dead() || v.stand != nil {
			return t, false
		}
		if w.p != nil && !w.p.abilities.Flag(AbilityAttackMobs) {
			return t, false
		}
		t.m = v
	default:
		return t, false
	}
	mine, theirs := s.vehicleOf(r, w.e), s.vehicleOf(r, e)
	if theirs == w.e.UniqueID() || mine == e.UniqueID() || mine != 0 && mine == theirs {
		return t, false
	}
	return t, true
}

// kineticHits hits whatever the charge meets now.
func (s *Host) kineticHits(r *world.Region, w spearWielder, k *mob.KineticCharge, reach behavior.Range[float32]) {
	var buf [8]kineticTarget
	targets := s.spearTargets(r, w, reach, k.Weapon.HitboxMargin, buf[:0])
	speed := w.dir.Dot(s.rootDelta(r, w.e)) * kineticSpeedScale
	landed := false
	for _, t := range targets {
		if k.HitRecently(behavior.ID(t.e.UniqueID())) {
			continue
		}
		rel := speed - w.dir.Dot(s.rootDelta(r, t.e))*kineticSpeedScale
		if s.kineticHit(r, w, k, t, speed, rel) {
			landed = true
		}
	}
	if landed && w.p != nil {
		w.p.sendInventory()
	}
}

// kineticHit is one target the charge met, with the wielder's speed along its look and its
// speed towards the target. True if it landed or dismounted the target.
func (s *Host) kineticHit(r *world.Region, w spearWielder, k *mob.KineticCharge, t kineticTarget, speed, rel float32) bool {
	c := &k.Weapon
	damage := kineticHolds(c.Damage, k, speed, rel)
	knock := kineticHolds(c.Knockback, k, speed, rel)
	dismounted := kineticHolds(c.Dismount, k, speed, rel) && s.dismountTarget(t)
	if !damage && !knock && !dismounted {
		return false
	}
	var amount float32
	hurt := false
	if damage || knock {
		if damage {
			base := max(float32(math.Floor(float64(c.DamageMultiplier*rel+c.DamageModifier))), 0)
			amount = s.kineticDamage(w, t, base)
		}
		hurt = s.spearHurt(r, w, t, amount, knock)
	}
	if !hurt && !dismounted {
		return false
	}
	if w.p != nil {
		w.p.kineticLanded(t, speed, amount)
	}
	k.Hit(behavior.ID(t.e.UniqueID()))
	return true
}

// dismountTarget takes a target that rides something off it.
func (s *Host) dismountTarget(t kineticTarget) bool {
	if t.p != nil {
		if t.p.vehicle == nil {
			return false
		}
		letOff(t.p.vehicle, t.p)
		return true
	}
	if t.m.m.Vehicle() == behavior.NoID {
		return false
	}
	t.m.m.GiveUpRiding()
	return true
}

// spearHurt hurts the target by damage as the wielder's entity attack, pushing it when knock
// is set. False if the hit did nothing.
func (s *Host) spearHurt(r *world.Region, w spearWielder, t kineticTarget, damage float32, knock bool) bool {
	if w.m != nil {
		if t.p != nil {
			return w.m.hitPlayer(r, t.p, damage, knock)
		}
		return w.m.hitMob(r, t.m, damage, knock)
	}
	p := w.p
	if t.p != nil {
		h := NewHit(t.p, damage, DamageSource{Cause: DamageEntityAttack, Attacker: p, Knockback: knock, Extra: p.knockbackOf()})
		return s.game.sys.TakeHit(h)
	}
	if !knock {
		dealt := t.m.hurtBy(damage, behavior.ID(p.entity.UniqueID()), DamageEntityAttack)
		if dealt > 0 {
			t.m.lastPlayer = p
			p.hurtMob(t.m.m.ID())
		}
		return dealt > 0
	}
	if t.m.hurt(damage, p, DamageEntityAttack) <= 0 {
		return false
	}
	t.m.pushExtra(p.entity.Rotation().Yaw, p.knockbackOf())
	return true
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

// kineticDamage is a charge hit's damage: base, the wielder's attack damage, the held item's
// melee enchantments on the target summed and rounded down, then its effects' Attack hooks.
func (s *Host) kineticDamage(w spearWielder, t kineticTarget, base float32) float32 {
	target := t.living()
	if w.p != nil {
		return w.p.kineticDamage(target, base)
	}
	o := w.m
	v := base + o.m.MeleeDamage()
	if held := o.items.stacks[mob.EquipMainhand]; !held.Empty() && s.game != nil {
		var melee float32
		enchantLevels(held, func(id, level int16) {
			if e, ok := s.game.enchant(id); ok && e.Melee != nil {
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
