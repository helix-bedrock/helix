package player

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Numbers of BDS 1.26.60's shield.
const (
	// shieldCategory is the name of the shield's item cooldown.
	shieldCategory = "shield"
	// tagAxe marks the items whose hit puts a shield on cooldown.
	tagAxe = "minecraft:is_axe"
	// shieldRaiseTicks is how long a shield must be up before it blocks.
	shieldRaiseTicks = 5
	// shieldCooldownTicks is how long an axe's hit keeps a shield down.
	shieldCooldownTicks = 100
	// shieldPush and shieldLift are how hard a blocked hit pushes the attacker.
	shieldPush = 0.6
	shieldLift = 0.6
	// causesBlocked is the bit set of the damage causes a shield stops: BDS also lets
	// it stop contact damage from one kind of actor, which nothing deals yet.
	causesBlocked     = 0x840C0C
	causeBlockedLimit = 24
	// swingTicks is how long an arm swing lasts. A swing keeps a shield down.
	swingTicks = 6
)

// PlayerBlockEvent fires when a player's shield is about to stop a hit. Cancel lets
// the hit through.
type PlayerBlockEvent struct {
	Cancellable
	Player *Player
	Damage float32
	Source DamageSource
}

// OnPlayerBlock listens to players blocking with a shield.
func OnPlayerBlock(s *Setup, fn func(e *PlayerBlockEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.blockEv, fn, p, opts...)
}

// ShieldUpFunc reports whether the player is holding its shield up.
type ShieldUpFunc func(p *Player) bool

// ShieldBlockFunc stops a hit with the player's shield; false lets it through.
type ShieldBlockFunc func(p *Player, damage float32, src DamageSource) bool

// Blocking reports whether the player's shield would stop a hit from in front: it is up and
// no tick has found it up yet, or that was long enough ago. So a shield blocks in the tick it
// goes up, by sneaking or as its cooldown ends, and then not again until it is raised.
// Runs: the player's region.
func (p *Player) Blocking() bool {
	held := p.heldShield()
	return held != nil && p.shield.Blocks(held.NetID, int64(p.Tuning(TuneShieldRaise)))
}

// ShieldCooldown returns the ticks before the player's shield may go up again. Runs:
// the player's region.
func (p *Player) ShieldCooldown() int32 { return p.shield.Cooldown }

// SetShieldCooldown keeps the player's shield down for ticks and tells its client.
// Runs: the player's region.
func (p *Player) SetShieldCooldown(ticks int32) {
	p.shield.Cooldown = ticks
	p.send(&packet.ClientStartItemCooldown{Category: shieldCategory, Duration: ticks})
}

// heldShield is the shield the player would block with: the offhand first, then the
// held item, as BDS looks for it.
func (p *Player) heldShield() *ItemStack { return p.inventory.inHand(itemname.Shield) }

// vanillaShieldUp is BDS's rule for raising a shield: sneaking, not swimming, not
// using an item, not swinging, and off cooldown. BDS's sneaking does not count in
// scaffolding, and a rider raises it without sneaking; Helix has neither yet. As in
// BDS the rule holds without a shield too, and the actor flag goes up.
func vanillaShieldUp(p *Player) bool {
	if p.heldShield() != nil && p.shield.Cooldown > 0 {
		return false
	}
	return p.Moving(MoveSneaking) && !p.Moving(MoveSwimming) && !p.using.active && !p.shield.Swinging()
}

// tickShield moves the shield on, once a tick, and shows those who see the player
// what changed. Runs: the player's region.
func (p *Player) tickShield() {
	if p.dead() {
		return
	}
	sh := &p.shield
	before := sh.Flags()
	id := item.NoShield
	if held := p.heldShield(); held != nil {
		id = held.NetID
	}
	sh.Tick(id, p.swingLength())
	sh.Raise(p.s.game.sys.ShieldUp(p))
	if sh.Flags() != before {
		p.sendShieldFlags()
	}
}

// sendShieldFlags shows the shield's flags to those who see the player and to the
// player: its client raises its own shield from them. Only the second set goes, which
// holds nothing else the client sets itself.
func (p *Player) sendShieldFlags() {
	if p.entity == nil {
		return
	}
	if r := p.entity.Region(); r != nil {
		r.Broadcast(p.eyeBlock(), actorDataAt(p.runtimeID, protocol.EntityMetadata{protocol.EntityDataKeyFlagsTwo: p.actorFlagsTwo()}, p.entity.Tick()), nil)
	}
}

// swingLength is BDS's length of a swing: Haste and Conduit Power shorten it by their
// level, Mining Fatigue lengthens it by twice its level.
func (p *Player) swingLength() int32 {
	var haste int32
	if a, ok := p.Effect(EffectHaste); ok {
		haste = a + 1
	}
	if a, ok := p.Effect(EffectConduitPower); ok {
		haste = max(haste, a+1)
	}
	if haste > 0 {
		return swingTicks - haste
	}
	if a, ok := p.Effect(EffectMiningFatigue); ok {
		return swingTicks + 2*a + 2
	}
	return swingTicks
}

// lowerShield takes the shield down at once: a player that died holds none up.
func (p *Player) lowerShield() {
	if p.shield.Lower() {
		p.sendShieldFlags()
	}
}

// blocks is BDS's test of a hit against a shield: the shield is up, the cause is one
// it stops, and what caused the hit is in front of the player, by where it looks on
// the flat. A cause with no actor behind it is always stopped.
func (p *Player) blocks(src DamageSource) bool {
	if src.By != nil && src.By.entity != nil {
		at := src.By.entity.Position()
		return p.blocksFrom(src.Cause, &at)
	}
	if src.Attacker == nil || src.Attacker.entity == nil {
		return p.blocksFrom(src.Cause, nil)
	}
	var r *world.Region
	if p.entity != nil {
		r = p.entity.Region()
	}
	at, _ := src.Attacker.placeFrom(r)
	return p.blocksFrom(src.Cause, &at)
}

// blocksFrom is blocks for a hit of the cause from the position from, nil for a hit with no
// actor behind it.
func (p *Player) blocksFrom(cause DamageCause, from *mgl32.Vec3) bool {
	if !p.Blocking() || cause < 0 || cause >= causeBlockedLimit || causesBlocked>>cause&1 == 0 {
		return false
	}
	if from == nil || p.entity == nil {
		return true
	}
	rot := p.entity.Rotation()
	yaw, flat := direction.Units(rot.Yaw), direction.Cos(direction.Units(rot.Pitch))
	to := from.Sub(p.entity.Position())
	return to[0]*-direction.Sin(yaw)*flat+to[2]*direction.Cos(yaw)*flat > 0
}

// vanillaShieldBlock is BDS's block: the event, the sound, the attacker's push, an
// axe's cooldown, then the shield's wear of the whole damage plus one (none in
// creative) and the flags that make it shake.
func vanillaShieldBlock(p *Player, damage float32, src DamageSource) bool {
	if !p.blocks(src) {
		return false
	}
	g := p.s.game
	if g.blockEv.Has() {
		e := PlayerBlockEvent{Player: p, Damage: damage, Source: src}
		g.blockEv.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	pos, at := p.entity.Position(), p.eyeBlock()
	playSound(r, at, soundEvent{name: packet.SoundEventShieldBlock, pos: pos, extra: -1}, nil)
	if a := src.Attacker; a != nil && src.Cause == DamageEntityAttack {
		a.pushOffShield(p)
		if a.holdsAxe() {
			p.disableShield(r)
		}
	}
	if m := src.By; m != nil && m.entity != nil && src.Cause == DamageEntityAttack {
		m.blockedByShield(p)
		if m.disablesShield() {
			p.disableShield(r)
		}
	}
	p.shield.Blocked = true
	if s := p.heldShield(); s != nil && !p.creative() {
		offhand := s == &p.inventory.offhand[0]
		changed, broke := p.wearStack(s, int32(math.Floor(float64(damage)))+1)
		p.shield.Worn = changed || broke
		if broke && !offhand {
			playSound(r, at, soundEvent{name: packet.SoundEventBreak, pos: pos, extra: -1}, nil)
		}
		if changed {
			if offhand {
				p.sendOffhand()
			} else {
				p.sendHeld()
			}
			p.sendEquipment()
		}
	}
	p.sendShieldFlags()
	return true
}

// disableShield puts the shield on cooldown after an axe's hit, with the player's own break sound from the
// middle of its body, as BDS 1.26.70. Runs: owner of r.
func (p *Player) disableShield(r *world.Region) {
	mid := p.bodyCenter()
	playSound(r, world.BlockAt(mid), soundEvent{name: packet.SoundEventBreak, pos: mid, extra: -1}.by(entityname.Player), nil)
	p.SetShieldCooldown(int32(p.Tuning(TuneShieldCooldown)))
}

// holdsAxe reports whether the player's held item is an axe.
func (p *Player) holdsAxe() bool {
	return p.s.axe(p.inventory.Held().Name)
}

// axe reports whether the item named is an axe.
func (s *Host) axe(name string) bool {
	if name == "" {
		return false
	}
	t, ok := s.reg.Items.ByName(name)
	return ok && slices.Contains(t.Tags, tagAxe)
}

// disablesShield reports whether a hit of the mob puts a shield on cooldown: an axe in its
// hand, or a warden's.
func (m *Mob) disablesShield() bool {
	return m.class().stopsShields || m.s.axe(m.m.Equipment(mob.EquipMainhand).Name)
}

// blockedByShield is what a blocked melee hit does to the mob: it is pushed away from the
// blocker, or, with minecraft:ravager_blocked, reacts and pushes the blocker instead.
func (m *Mob) blockedByShield(p *Player) {
	if p.entity == nil {
		return
	}
	var blocker behavior.Actor
	if r := m.entity.Region(); r != nil {
		blocker = m.s.Actor(r, behavior.ID(p.entity.UniqueID()))
	}
	strength, ok := m.m.Blocked(blocker)
	if !ok {
		s := m.s
		away := m.entity.Position().Sub(p.entity.Position())
		resist, ok := m.knockbackLeft()
		if !ok {
			return
		}
		v := knockbackOf(mglVec(m.m.Body().Vel), away[0], away[2], s.Tuning(TuneShieldPush)*resist, s.Tuning(TuneShieldLift)*resist,
			s.Tuning(TuneKnockbackRetain), s.Tuning(TuneKnockbackLiftScale), s.Tuning(TuneKnockbackCap))
		m.m.Knock(vec(v))
		return
	}
	away := p.entity.Position().Sub(m.entity.Position())
	resist, ok := p.knockbackLeft()
	if !ok {
		return
	}
	resist *= p.Tuning(TuneKnockbackTakenScale)
	vel := knockbackOf(p.move.velocity, away[0], away[2], p.Tuning(TuneKnockbackPush)*strength*resist, p.Tuning(TuneKnockbackLift)*strength*resist,
		p.Tuning(TuneKnockbackRetain), p.Tuning(TuneKnockbackLiftScale), p.Tuning(TuneKnockbackCap))
	p.move.velocity = vel
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: vel, Tick: p.entity.Tick()})
	p.flush()
}

// pushOffShield is BDS's push on an attacker whose hit was blocked: away from the
// blocker, as a knockback of its own. The client moves itself, so it is told.
func (p *Player) pushOffShield(blocker *Player) {
	if p.entity == nil || blocker.entity == nil {
		return
	}
	resist, ok := p.knockbackLeft()
	if !ok {
		return
	}
	resist *= p.Tuning(TuneKnockbackTakenScale)
	away := p.entity.Position().Sub(blocker.entity.Position())
	vel := p.knockbackStep(p.move.velocity, away[0], away[2], p.Tuning(TuneShieldPush)*resist, p.Tuning(TuneShieldLift)*resist)
	p.move.velocity = vel
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: vel, Tick: p.entity.Tick()})
	p.flush()
}
