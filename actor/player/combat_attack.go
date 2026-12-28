package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/wolf"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// Numbers of BDS 1.26.60's attack.
const (
	// attackFromRange is how far the position a client says it attacked from
	// may be from where the server has it.
	attackFromRange = 6
	// attackRange and attackRangeCreative are the pick range to the target.
	attackRange         = 6.7
	attackRangeCreative = 12
	// attackScan is how far around the player its target is looked for.
	attackScan = 13
	// attackCreditMax is how many attacks a player may bank, one earned per server tick:
	// Helix's own rule, beyond BDS. 20 a second is faster than anyone clicks, and the bank
	// covers inputs arriving together after lag, but a client hitting several entities in one
	// tick (kill aura's multi mode, "hits per attack") or clicking faster than the tick rate
	// loses the extra hits.
	attackCreditMax = 4
	// placeCreditMax is the same for items used on blocks (placing, crystals, anchors,
	// rails, flint and steel): one per server tick, a bank of 4. Holding the button places
	// far slower; fast place and crystal or anchor auras lose the extra uses.
	placeCreditMax = 4
	// critMultiplier is what a critical hit multiplies damage by.
	critMultiplier = 1.5
	// strengthMultiplier and strengthAdd are Strength, once per level.
	strengthMultiplier = 1.3
	strengthAdd        = 1
	// weaknessMultiplier and weaknessTake are Weakness, once per level.
	weaknessMultiplier = 0.8
	weaknessTake       = 0.5
	// sharpnessPerLevel is the damage Sharpness adds per level.
	sharpnessPerLevel = 1.25
	// knockbackPerLevel and sprintKnockback make up a hit's extra knockback.
	knockbackPerLevel = 1.15
	sprintKnockback   = 1
	// hitWearDefault and hitWearWeapon are what a hit wears the held item by.
	hitWearDefault = 2
	hitWearWeapon  = 1
	// critEventData is the data BDS sends with the critical hit animation.
	critEventData = 55
)

// Knockback BDS gives a hit: its first push, then the extra from the Knockback
// enchantment and sprinting, in the attacker's direction.
const (
	knockbackPush      = 0.4
	knockbackCap       = 0.4
	knockbackRetain    = 0.5
	knockbackLift      = 1.2
	knockbackExtraPush = 0.4
	knockbackExtraLift = 0.1
	knockbackLimit     = 128
	knockbackMinLength = 0.0001
)

// AttackFunc is a player hitting target; false if nothing happened.
type AttackFunc func(p, target *Player) bool

// KnockbackFunc pushes target away from attacker. extra is the extra knockback
// of the hit.
type KnockbackFunc func(target, attacker *Player, extra float32)

// combatTable is helix-data's item_combat table of items.json by item name.
type combatTable struct {
	damage  map[string]int32
	armor   map[string]data.ArmorValue
	wearOne map[string]bool
	absorbs map[string]wolf.Armour
}

func loadCombat() (*combatTable, error) {
	c, err := data.ItemCombatData()
	if err != nil {
		return nil, err
	}
	absorbs, err := wolf.LoadArmour(mob.DamageCauseNamed)
	if err != nil {
		return nil, err
	}
	return &combatTable{damage: c.Damage, armor: c.Armor, wearOne: set(c.HitWearOne), absorbs: absorbs}, nil
}

// handleUseOnEntity is BDS's use on actor transaction, with its checks in order.
// Interacting with entities is not built yet.
func (p *Player) handleUseOnEntity(d *protocol.UseItemOnEntityTransactionData) {
	if p.dead() || p.entity == nil || !p.seesEntityID(d.TargetEntityRuntimeID, d.ActionType == protocol.UseItemOnEntityActionAttack) {
		return
	}
	if d.ActionType == protocol.UseItemOnEntityActionAttack {
		if p.attackCredits <= 0 {
			return
		}
		p.attackCredits--
	}
	if !p.useOnEntityAllowed(d) {
		return
	}
	if d.ActionType != protocol.UseItemOnEntityActionAttack {
		// Whatever it does to the entity (seesEntityID found it), items may go from one to the other.
		for _, e := range p.touching {
			if e != nil && e.RuntimeID() == d.TargetEntityRuntimeID {
				e.ItemsMoved()
			}
		}
	}
	if p.useOnCart(d) || p.useOnBoat(d) || p.useOnCushion(d) || p.useOnPainting(d) || p.useOnEndCrystal(d) || p.useOnKnot(d) || p.useOnMob(d) || p.useOnProjectile(d) {
		return
	}
	if d.ActionType != protocol.UseItemOnEntityActionAttack {
		return
	}
	if !p.selectSlot(d.HotBarSlot, d.HeldItem.Stack.NetworkID) {
		p.sendHeld()
		p.flush()
		return
	}
	target := p.playerNear(d.TargetEntityRuntimeID)
	if target == nil || target == p {
		return
	}
	pos := p.entity.Position()
	if pos.Sub(d.Position).Len() > attackFromRange {
		return
	}
	limit := float32(attackRange)
	if p.creative() {
		limit = attackRangeCreative
	}
	if pos.Sub(target.entity.Position()).Len() > limit {
		return
	}
	p.s.game.sys.Attack(p, target)
}

// playerNear finds a player near this one by its runtime ID. Only entities of the
// player's own region are looked at: those are the ones it can safely change.
func (p *Player) playerNear(id uint64) *Player {
	r := p.entity.Region()
	if r == nil {
		return nil
	}
	pos := p.entity.Position()
	p.touching = r.AppendEntitiesIn(p.touching[:0], pos[0]-attackScan, pos[2]-attackScan, pos[0]+attackScan, pos[2]+attackScan)
	for _, e := range p.touching {
		if e.RuntimeID() != id {
			continue
		}
		if o, ok := e.Owner().(*Player); ok && !o.dead() {
			return o
		}
	}
	return nil
}

// vanillaAttack is BDS's player attack: the abilities and pvp rule, the
// hit's parts from the AttackParts system, the target's hurt (with the HitEvent), then
// what the hit costs the attacker and its item, and its sound. Mace and cooldowns are
// not built yet.
func vanillaAttack(p, target *Player) bool {
	if !p.abilities.Flag(AbilityAttackPlayers) || !p.s.rules().PVP {
		return false
	}
	g, r := p.s.game, p.entity.Region()
	if r == nil {
		return false
	}
	h := g.sys.AttackParts(p, target)
	sound := packet.SoundEventAttackNoDamage
	if h != nil && h.addBonuses(h.Base) > 0 {
		critical := h.Critical()
		if g.sys.TakeHit(h) {
			sound = packet.SoundEventAttackStrong
			if critical {
				sound = packet.SoundEventAttackCritical
				target.entity.Send(&packet.Animate{ActionType: packet.AnimateActionCriticalHit, EntityRuntimeID: target.runtimeID, Data: critEventData})
			}
			p.maceSmash(r, target.entity)
			h.attackerAfter(target)
		}
	}
	// The attacker's client has played the sound already.
	playSound(r, p.eyeBlock(), soundEvent{name: sound, pos: p.entity.Position(), extra: -1, entity: entityname.Player}, p.viewer)
	p.flush()
	return true
}

// hitWear is what one hit wears item by.
func (g *gameplay) hitWear(item string) int32 {
	if g.combat.wearOne[item] || item == itemname.Mace {
		return hitWearWeapon
	}
	return hitWearDefault
}

// sharpnessDamage is BDS's Sharpness.
func sharpnessDamage(_ *Player, level int16, _ Living) float32 {
	return float32(level) * sharpnessPerLevel
}

// strengthAttack is BDS's Strength: once per level.
func strengthAttack(amplifier int32, v float32) float32 {
	for range amplifier + 1 {
		v = v*strengthMultiplier + strengthAdd
	}
	return v
}

// weaknessAttack is BDS's Weakness: once per level, never below 0.
func weaknessAttack(amplifier int32, v float32) float32 {
	for range amplifier + 1 {
		v = max(v*weaknessMultiplier-weaknessTake, 0)
	}
	return v
}

// canCrit is BDS's rule for a critical hit: falling, off the ground, not climbing
// or in water, not blind. Riding does not exist yet.
//
// Criticals check: Helix's own rule, beyond BDS. Criticals cheats send a drop of a few hundredths
// of a block, with jump flags, while standing on the ground, so every hit is critical. A hit is
// critical only when the server has seen the player in the air for a few movements and it really
// jumped or dropped: it rose critMinRise since leaving the ground, or fell critMinDrop.
func (p *Player) canCrit() bool {
	if _, blind := p.Effect(EffectBlindness); blind {
		return false
	}
	if p.move.fall <= 0 || p.entity.OnGround() || p.move.onGround || p.move.climbing || p.move.inWater {
		return false
	}
	return p.move.airTicks >= critMinAir && (p.move.airTop-p.move.airFrom >= critMinRise || p.move.fall >= critMinDrop)
}

// Numbers of the criticals check. A jump rises 1.25 blocks over 6 ticks; walking off a ledge
// falls 0.08, 0.23 then 0.46 blocks by the third tick.
const (
	critMinAir  = 3
	critMinRise = 0.2
	critMinDrop = 0.2
)

// trackAir keeps how long the player has been off the ground and how high it got, from the
// server's own ground check. y is its eye height.
func (p *Player) trackAir(y float32, grounded bool) {
	m := &p.move
	if grounded {
		m.airTicks, m.airFrom, m.airTop = 0, y, y
		return
	}
	m.airTicks++
	m.airTop = max(m.airTop, y)
}

// knockbackOf is the extra knockback of the player's hit.
func (p *Player) knockbackOf() float32 {
	var level int16
	p.inventory.Held().EachEnchant(func(id, l int16) {
		if e, ok := p.hitEnchant(id); ok && e.Knockback {
			level = l
		}
	})
	v := float32(level) * p.Tuning(TuneKnockbackPerLevel)
	if p.Moving(MoveSprinting) {
		v += p.Tuning(TuneKnockbackSprint)
	}
	return v
}

// vanillaKnockback is BDS's knockback: the first push away from the attacker, then
// the extra along the attacker's look. The client moves itself, so the result is
// sent to it. BDS also slows an attacker that pushed extra; a client moves itself, so
// that is not built.
func vanillaKnockback(target, attacker *Player, extra float32) {
	if target.entity == nil || attacker == nil || attacker.entity == nil {
		return
	}
	resist, ok := target.knockbackLeft()
	if !ok {
		return
	}
	resist *= target.Tuning(TuneKnockbackTakenScale) * attacker.Tuning(TuneKnockbackDealtScale)
	away := target.entity.Position().Sub(attacker.entity.Position())
	vel := target.knockbackStep(target.move.velocity, away[0], away[2], target.Tuning(TuneKnockbackPush)*resist, target.Tuning(TuneKnockbackLift)*resist)
	if extra > 0 {
		yaw := direction.Units(attacker.entity.Rotation().Yaw)
		vel = target.knockbackStep(vel, -direction.Sin(yaw), direction.Cos(yaw), extra*target.Tuning(TuneKnockbackExtraPush)*resist, extra*target.Tuning(TuneKnockbackExtraLift)*resist)
	}
	target.move.velocity = vel
	target.send(&packet.SetActorMotion{EntityRuntimeID: target.runtimeID, Velocity: vel, Tick: target.entity.Tick()})
	target.flush()
}

// knockbackLeft is the share of a knockback that a knockback resistance leaves. ok is false for one that
// takes it whole: as BDS 1.26.70 does, that knockback is left out, so the old speed stays too, of which
// any other knockback keeps only a part.
func knockbackLeft(resistance float32) (left float32, ok bool) {
	left = 1 - resistance
	return left, left > 0
}

// knockbackLeft is knockbackLeft of the player's knockback resistance.
func (p *Player) knockbackLeft() (left float32, ok bool) {
	return knockbackLeft(p.attributes.get(attrKnockbackResistance))
}

// knockbackStep is one push of BDS's knockback on the player in the direction (x, z).
func (p *Player) knockbackStep(vel mgl32.Vec3, x, z, push, lift float32) mgl32.Vec3 {
	return knockbackOf(vel, x, z, push, lift, p.Tuning(TuneKnockbackRetain), p.Tuning(TuneKnockbackLiftScale), p.Tuning(TuneKnockbackCap))
}

// knockbackOf is BDS's knockback with the tuned retain, lift scale and cap.
func knockbackOf(vel mgl32.Vec3, x, z, push, lift, retain, liftScale, liftCap float32) mgl32.Vec3 {
	var dx, dz float32
	if l := float32(math.Sqrt(float64(x*x + z*z))); l >= knockbackMinLength {
		dx, dz = x/l, z/l
	}
	return mgl32.Vec3{
		clampKnockback(vel[0]*retain + dx*push),
		min(vel[1]*retain+lift*liftScale, liftCap),
		clampKnockback(vel[2]*retain + dz*push),
	}
}

func clampKnockback(v float32) float32 { return min(max(v, -knockbackLimit), knockbackLimit) }

// swingsPerTick is how many arm swings a server tick relays: two inputs may arrive in one tick
// after lag.
const swingsPerTick = 2

// handleAnimate is vanilla's Animate handler: a player's arm swing goes to those who
// see it, always about the player itself.
func handleAnimate(p *Player, pk *packet.Animate) {
	if pk.ActionType != packet.AnimateActionSwingArm || p.entity == nil || p.dead() {
		return
	}
	// Swing budget: Helix's own rule, beyond BDS. An arm swings at most once a tick; cheat
	// clients send many to flood everyone near with relays.
	p.swings++
	if p.swings > swingsPerTick {
		return
	}
	p.shield.StartSwing(p.swingLength())
	if ev := &p.s.game.swingEv; ev.Has() {
		e := SwingEvent{Player: p}
		ev.fire(&e)
		if e.Cancelled() {
			return
		}
	}
	if r := p.entity.Region(); r != nil {
		r.Broadcast(p.eyeBlock(), &packet.Animate{ActionType: pk.ActionType, EntityRuntimeID: p.runtimeID, SwingSource: pk.SwingSource}, p.viewer)
	}
}
