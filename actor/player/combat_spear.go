package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"
)

// A player's spear, as BDS 1.26.60:
//
//   - holding use down with an item that has minecraft:kinetic_weapon starts a charge
//     (BDS's startUsingItem gives the player the kinetic damage component); it runs as a
//     mob's does (combat_kinetic.go) until the use stops or every condition ran out;
//   - a jab is the client's use-as-attack with an item that has minecraft:piercing_weapon,
//     when the item's attack cooldown is not running: each target along the look within
//     reach (creative reach in creative), as the charge finds them, takes the player's
//     melee attack until the item breaks; then the swing's hit or miss sound, the held
//     item's Lunge, and the item's attack cooldown starts;
//   - Lunge pushes the player along its look, level times 0.458 blocks a tick flat, unless
//     it rides, was in water or glides, and only in creative or with more than 6 hunger;
//     in survival the spear takes 1 damage and the player floor(level times the lunge
//     exhaustion, 4) and item.enchant.lunge1 to 3 plays at its body. Checked against a
//     running BDS 1.26.70: push 0.458 a level times the look's level part, exhaustion 4 a
//     level, a lunge at 7 hunger but not 6, none of the cost in creative.

// enchantLunge is Lunge's enchantment ID.
const enchantLunge int16 = 41

// lungePush is how far one level of Lunge pushes, in blocks a tick.
const lungePush = 0.458

// lungeHunger is the hunger a survival player needs above to lunge.
const lungeHunger = 6

// critSpeedStep and critPerStep make a charge hit's critical particles: critPerStep for
// each critSpeedStep blocks a second of the player's speed, at most critMax.
const (
	critSpeedStep = 4.5
	critPerStep   = 10
	critMax       = 60
)

// ticksPerSecond turns a cooldown's seconds into ticks.
const ticksPerSecond = 20

// spearUseTicks is the spears' use_duration: the charge is held until the player lets go.
const spearUseTicks = 72000

// lungeSounds are the Lunge sounds by level: 1, 2, 3 and up.
var lungeSounds = [...]string{packet.SoundEventItemEnchantLunge1, packet.SoundEventItemEnchantLunge2, packet.SoundEventItemEnchantLunge3}

// playerCharge is a player's running spear charge.
type playerCharge struct {
	k  mob.KineticCharge
	on bool
}

// piercingWeapon is an item's minecraft:piercing_weapon.
type piercingWeapon struct {
	Reach         behavior.Range[float32] `json:"reach"`
	CreativeReach behavior.Range[float32] `json:"creative_reach"`
	HitboxMargin  float32                 `json:"hitbox_margin"`
}

// attackCooldown is an item's minecraft:cooldown of type attack, in ticks.
type attackCooldown struct {
	Category string
	Ticks    int32
}

// swingSounds is an item's minecraft:swing_sounds.
type swingSounds struct {
	Miss string `json:"attack_miss"`
	Hit  string `json:"attack_hit"`
}

// startSpear starts using a spear: the charge, with the item's kinetic weapon, begins.
func (p *Player) startSpear(held ItemStack, w mob.KineticWeapon) {
	u := &p.using
	slot := p.inventory.held
	if u.active && u.slot == slot && u.item.Name == held.Name {
		return
	}
	*u = usingState{active: true, slot: slot, item: held, left: spearUseTicks, spear: true}
	p.charge = playerCharge{k: mob.KineticCharge{Weapon: w}, on: true}
	p.sendActorFlags()
}

// stopSpear ends the charge.
func (p *Player) stopSpear() { p.charge = playerCharge{} }

// tickSpear runs the player's charge one tick, as a mob's (tickKinetic).
func (p *Player) tickSpear() {
	if !p.charge.on || p.entity == nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	k := &p.charge.k
	if k.Ticks >= k.Weapon.Delay {
		reach := k.Weapon.Reach
		if p.creative() {
			reach = k.Weapon.CreativeReach
		}
		p.s.kineticHits(r, p.spearWielder(), k, reach)
	}
	if !p.charge.on {
		return
	}
	if k.Done() {
		p.stopUsing()
		return
	}
	k.Ticks++
}

// spearWielder is the player as a spear's wielder: its head and look.
func (p *Player) spearWielder() spearWielder {
	rot := p.entity.Rotation()
	return spearWielder{e: p.entity, p: p, origin: p.AttachPos(AttachHead), dir: world.LookVector(rot.HeadYaw, rot.Pitch)}
}

// kineticDamage is the player's charge hit damage: base, its attack damage attribute, the
// held item's melee enchantments on the target summed and rounded down, then Strength and
// Weakness.
func (p *Player) kineticDamage(target Living, base float32) float32 {
	g := p.s.game
	v := base + p.attributes.get(attrAttackDamage)
	var melee float32
	enchantLevels(p.inventory.Held(), func(id, level int16) {
		if e, ok := p.hitEnchant(id); ok && e.Melee != nil {
			melee += e.Melee(p, level, target)
		}
	})
	v += float32(math.Floor(float64(melee)))
	for _, id := range [...]int32{EffectStrength, EffectWeakness} {
		if amp, ok := p.Effect(id); ok {
			if e, ok := g.effects.Get()[id]; ok && e.Attack != nil {
				v = e.Attack(amp, v)
			}
		}
	}
	return v
}

// kineticLanded is what a charge hit that landed costs the player: attack exhaustion, the
// critical hit particles its speed earns and its spear's wear (none in creative, none for a
// hit without damage).
func (p *Player) kineticLanded(t kineticTarget, speed, damage float32) {
	g := p.s.game
	g.sys.Exhaust(p, p.Tuning(TuneExhaustAttack))
	if n := int32(math.Floor(float64(speed / critSpeedStep))); n > 0 {
		t.e.Send(&packet.Animate{ActionType: packet.AnimateActionCriticalHit, EntityRuntimeID: t.e.RuntimeID(), Data: float32(min(critPerStep*n, critMax))})
	}
	if damage > 0 && !p.creative() {
		p.hurtHeld(g.hitWear(p.inventory.Held().Name))
	}
}

// sendInventory sends the player's inventory, as BDS does after a charge tick with hits.
func (p *Player) sendInventory() { p.inventories().main.sendAll(p, false) }

// jab is the client's use-as-attack: a spear's piercing attack, when its cooldown is not
// running.
func (p *Player) jab() {
	g := p.s.game
	if p.entity == nil || p.dead() || g == nil {
		return
	}
	held := p.inventory.Held()
	w, ok := g.piercing[held.Name]
	if !ok {
		return
	}
	cd, hasCD := g.attackCooldown[held.Name]
	if hasCD && p.Cooldown(cd.Category) > 0 {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	reach := w.Reach
	if p.creative() {
		reach = w.CreativeReach
	}
	var buf [8]kineticTarget
	hit := false
	for _, t := range p.s.spearTargets(r, p.spearWielder(), reach, w.HitboxMargin, buf[:0]) {
		if p.inventory.Held().Empty() {
			break
		}
		if p.jabHit(t) {
			hit = true
		}
	}
	sounds := g.swing[held.Name]
	sound := sounds.Miss
	if hit {
		sound = sounds.Hit
	}
	if sound != "" {
		playSound(r, p.eyeBlock(), soundEvent{name: sound, pos: p.AttachPos(AttachBody), extra: -1, entity: entityname.Player}, nil)
	}
	if level := heldEnchant(p.inventory.Held(), enchantLunge); level > 0 {
		p.lunge(r, level)
	}
	if hasCD {
		p.StartCooldown(cd.Category, cd.Ticks)
	}
	p.flush()
}

// jabHit is the player's melee attack on one target; true if it landed.
func (p *Player) jabHit(t kineticTarget) bool {
	if t.m != nil {
		before := t.m.Health()
		p.attackMob(t.m)
		return t.m.Health() < before
	}
	return p.s.game.sys.Attack(p, t.p)
}

// lunge is Lunge at level after a jab.
func (p *Player) lunge(r *world.Region, level int32) {
	if p.vehicle != nil || p.move.inWater || p.Gliding() {
		return
	}
	if !p.creative() && p.attributes.get(attrHunger) <= lungeHunger {
		return
	}
	rot := p.entity.Rotation()
	look := world.LookVector(rot.Yaw, rot.Pitch)
	push := float32(level) * lungePush
	v := p.move.velocity.Add(mgl32.Vec3{look[0] * push, 0, look[2] * push})
	p.SetVelocity(v)
	if !p.creative() {
		// BDS 1.26.70, measured: a creative lunge wears nothing and costs no hunger.
		p.hurtHeld(1)
		p.s.game.sys.Exhaust(p, float32(math.Floor(float64(float32(level)*p.Tuning(TuneExhaustLunge)))))
	}
	sound := lungeSounds[min(int(level), len(lungeSounds))-1]
	playSound(r, p.eyeBlock(), soundEvent{name: sound, pos: p.AttachPos(AttachBody), extra: -1, entity: entityname.Player}, nil)
}
