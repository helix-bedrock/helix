package player

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// Living is anything with health that the world hurts: players and mobs. The hazards are
// written once against it (fire, lava and burning, cactus and berry bushes, falls,
// explosions, lightning, projectiles), so each hurts both, and a new hazard written the same
// way hurts both too. Each kind keeps its own hurt rules behind TakeDamage: a player's
// armour, effects and Systems.Hurt; a mob's damage sensors and hurt time.
type Living interface {
	Blastable
	// TakeDamage deals damage through the entity's own hurt and reports whether it took any.
	TakeDamage(damage float32, src DamageSource) bool
	// Dead reports no health left.
	Dead() bool
	// Effect is the amplifier of its effect with the ID, false when it does not have it.
	Effect(id int32) (int32, bool)
	// FireImmune means fire and lava do not hurt it and its fire burns out four times as fast.
	FireImmune() bool
	// OnFire is how many ticks it still burns; SetFireTicks sets that and shows the flag.
	OnFire() int32
	SetFireTicks(ticks int32)
	// SetOnFire lights it for at least seconds, after its own cuts (Fire Protection).
	SetOnFire(seconds int32)
	// Wet reports water, or rain on it, which put its fire out.
	Wet() bool
	// TouchesWater is Wet, or the water of a water bottle on it, which puts its fire out too.
	TouchesWater() bool
	// LavaDamage is what lava deals it each tick besides lava's fire: the player's own
	// hurt_on_condition. A mob's lava damage is in its definition, so it answers 0.
	LavaDamage() float32
}

var (
	_ Living = (*Player)(nil)
	_ Living = (*Mob)(nil)
)

// tickHazards is one tick of what a living entity's box lo..hi touches: contact blocks
// (moved is how far it moved this tick, which a berry bush needs), fire and lava. Its own fire
// burns down later in the tick (burnStep). It returns what the box touched. Runs: the entity's region, once a tick.
func (s *Host) tickHazards(r *world.Region, l Living, lo, hi, moved mgl32.Vec3) burnContact {
	return s.tickHazardsFrom(r, l, moved, s.touching(r, lo, hi))
}

// tickHazardsFrom is tickHazards with what the box touches already found.
func (s *Host) tickHazardsFrom(r *world.Region, l Living, moved mgl32.Vec3, c burnContact) burnContact {
	if l.Dead() {
		return c
	}
	s.contactHurt(l, c, moved)
	if m, ok := l.(*Mob); ok && c.eyeblossom {
		m.touchEyeblossom()
	}
	if l.Dead() {
		return c
	}
	s.campfireHurt(r, l, c.campfire)
	if l.Dead() {
		return c
	}
	if !l.FireImmune() {
		if c.fire > 0 {
			l.TakeDamage(c.fire, DamageSource{Cause: DamageFire})
			l.SetOnFire(burnSeconds)
		}
		if c.lavaBurn {
			l.TakeDamage(fireBlockDamage, DamageSource{Cause: DamageFire})
			l.SetOnFire(burnSeconds)
		}
		if d := l.LavaDamage(); c.lava && d > 0 {
			l.TakeDamage(d, DamageSource{Cause: DamageLava})
		}
	}
	return c
}

// burnStep is one tick of a living entity's fire: water puts it out unless inLava, else it hurts once a second
// and burns down. BDS does it in a system over all actors once each has ticked (Late), so a fire that a hit
// sets tries to hurt in the tick of the hit already, which the hit's own hurt time swallows, and next a second
// after it.
func (s *Host) burnStep(r *world.Region, l Living, lo, hi mgl32.Vec3, inLava bool) {
	ticks := l.OnFire()
	switch {
	case l.FireImmune():
		l.SetFireTicks(ticks - immuneBurnOut)
		return
	case l.TouchesWater() && !inLava:
		l.SetFireTicks(0)
		fizzOut(r, lo, hi)
		return
	}
	if ticks%burnEvery == 0 {
		l.TakeDamage(burnDamage, DamageSource{Cause: DamageFireTick})
	}
	l.SetFireTicks(ticks - 1)
}

// contactHurt deals contact damage for what the box touches. A berry bush hurts only what
// moved more than a little this tick: for a player BDS's berry bush check reads
// PostTickPositionDeltaComponent, how far its last movement took it, not its velocity,
// which the client keeps at 0 while stuck in the bush; mobs are taken the same way, not
// checked. The client plays the bush's scratch sound (block.sweet_berry_bush.hurt) itself on
// each hurt; BDS sends no sound for it.
func (s *Host) contactHurt(l Living, c burnContact, moved mgl32.Vec3) {
	block := blockname.Cactus
	switch c.contact {
	case contactCactus:
	case contactBerry:
		if abs32(moved[0]) <= berryMoveLimit && abs32(moved[2]) <= berryMoveLimit {
			return
		}
		if m, ok := l.(*Mob); ok && m.class().berriesSpare {
			return
		}
		block = blockname.SweetBerryBush
	default:
		return
	}
	l.TakeDamage(contactDamage, DamageSource{Cause: DamageContact, Block: block})
}

// --- Player as Living ---

// TakeDamage hurts the player through the Hurt system. Fire Resistance stops fire and lava
// damage, as BDS's hurt does.
func (p *Player) TakeDamage(damage float32, src DamageSource) bool {
	if fireCause(src.Cause) {
		if _, ok := p.Effect(EffectFireResistance); ok {
			return false
		}
	}
	return p.s.game.sys.Hurt(p, damage, src)
}

// Dead reports the player out of health.
func (p *Player) Dead() bool { return p.dead() }

// FireImmune is BDS's isFireImmune for a player: creative and spectator, whom nothing (not
// even the void) hurts. Assumed from the game modes, not read.
func (p *Player) FireImmune() bool { return p.fireImmune() }

// SetFireTicks sets how long the player burns. Runs: the player's region.
func (p *Player) SetFireTicks(ticks int32) {
	p.burn.ticks = max(ticks, 0)
	p.showBurning()
}

// Wet reports the player in water, or in the rain at its head.
func (p *Player) Wet() bool {
	if p.move.inWater {
		return true
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	return p.inRain(r)
}

// TouchesWater is Wet, or a water bottle's water on the player.
func (p *Player) TouchesWater() bool { return p.burn.splashed || p.Wet() }

// LavaDamage is the player's minecraft:hurt_on_condition in lava.
func (p *Player) LavaDamage() float32 { return lavaDamage }

// fireCause reports the damage causes fire and Fire Resistance are about.
func fireCause(c DamageCause) bool {
	return c == DamageFire || c == DamageFireTick || c == DamageLava
}

// --- Mob as Living ---

// TakeDamage hurts the mob through its damage sensors and hurt time.
func (m *Mob) TakeDamage(damage float32, src DamageSource) bool {
	return m.hurtPushed(damage, src.Attacker, src.Cause, !src.NoPush)
}

// Dead reports the mob out of health or gone.
func (m *Mob) Dead() bool { return m.gone || m.m.Dead() }

// FireImmune reports minecraft:fire_immune.
func (m *Mob) FireImmune() bool { return m.m.FireImmune() }

// OnFire is how many ticks the mob still burns.
func (m *Mob) OnFire() int32 { return m.m.FireTicks() }

// SetFireTicks sets how long the mob burns.
func (m *Mob) SetFireTicks(ticks int32) { m.m.SetFireTicks(ticks) }

// SetOnFire lights the mob for at least seconds, cut by the Fire Protection it wears as a
// player's is: 15% a level, so 7 or more levels in all keep it from catching.
func (m *Mob) SetOnFire(seconds int32) {
	// As BDS, nothing in water or rain is set on fire (Fire Aspect, a burning arrow).
	if seconds <= 0 || m.Dead() || m.FireImmune() || m.Wet() {
		return
	}
	if r := m.entity.Region(); r != nil {
		var ok bool
		if seconds, ok = m.s.combustAllowed(r, m.entity.Position(), m, seconds); !ok || seconds <= 0 {
			return
		}
	}
	ticks := seconds * ticksPerSec
	if prot := m.fireProtection(); prot > 0 {
		share := min(max(1-float64(prot)*fireProtectionCut, 0), 1)
		ticks = int32(math.Round(float64(ticks) * share))
	}
	if ticks <= 0 {
		return
	}
	m.m.SetFireTicks(max(m.m.FireTicks(), ticks))
}

// fireProtection is the sum of the Fire Protection levels on the mob's worn armour.
func (m *Mob) fireProtection() int32 {
	var n int32
	for _, slot := range mobArmourSlots {
		m.items.stacks[slot].EachEnchant(func(id, lvl int16) {
			if id == item.EnchantFireProtection {
				n += int32(lvl)
			}
		})
	}
	return n
}

// Wet reports the mob in water or the rain.
func (m *Mob) Wet() bool { return m.m.Wet() }

// TouchesWater reports the mob in water or the rain, or with a water bottle's water on it.
func (m *Mob) TouchesWater() bool { return m.m.TouchesWater() }

// LavaDamage is 0: a mob's lava damage is its definition's hurt_on_condition.
func (m *Mob) LavaDamage() float32 { return 0 }

// BlastBox is the mob's box; a dead mob is passed by.
func (m *Mob) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	if m.Dead() {
		return lo, hi, false
	}
	b := m.m.Box()
	return mglVec(b.Min), mglVec(b.Max), true
}

// BlastHit hurts the mob and knocks it back from the entity that exploded, as a hit does.
func (m *Mob) BlastHit(damage float32, src DamageSource) {
	m.blast = &src
	hurt := m.TakeDamage(damage, src)
	m.blast = nil
	if hurt && src.Blast != nil && m.stand == nil && !m.Dead() {
		m.knockAway(src.Blast.center(), tunedPush(m.s), m.s.Tuning(TuneKnockbackLiftScale))
	}
}

// BlastPush adds to the mob's speed, less what its knockback resistance takes.
func (m *Mob) BlastPush(push mgl32.Vec3) {
	if m.Dead() {
		return
	}
	left, ok := m.knockbackLeft()
	if !ok {
		return
	}
	push = push.Mul(left)
	b := m.m.Body()
	b.Vel = behavior.Vec3{X: b.Vel.X + push[0], Y: b.Vel.Y + push[1], Z: b.Vel.Z + push[2]}
}

// burn is the mob's burnStep. Runs: Late.
func (m *Mob) burn(e *world.Entity) {
	if m.OnFire() <= 0 || m.gone || m.Dead() || m.portal.arrival != nil {
		return
	}
	if r := e.Region(); r != nil {
		box := m.m.Box()
		m.s.burnStep(r, m, mglVec(box.Min), mglVec(box.Max), m.inLava)
	}
}

// tickHazards runs the shared hazards on the mob, then its landing. Runs: Apply.
func (m *Mob) tickHazards(r *world.Region) {
	b := m.m.Body()
	box := m.m.Box()
	moved := mglVec(b.Pos).Sub(mglVec(b.PrevPos))
	lo, hi := mglVec(box.Min), mglVec(box.Max)
	m.m.SetOnHotBlock(m.s.hotBlockStep(r, m, lo, hi))
	if m.Dead() {
		m.hazards = thoughtHazards{}
		return
	}
	if h := &m.hazards; h.ok && h.r == r && h.lo == lo && h.hi == hi && h.writes == r.BlockWrites() {
		m.inLava = m.s.tickHazardsFrom(r, m, moved, h.c).lava
	} else {
		m.inLava = m.s.tickHazards(r, m, lo, hi, moved).lava
	}
	m.hazards = thoughtHazards{}
	m.tickFrostWalk(r, mglVec(b.Pos), b.OnGround)
	m.tickSoulSpeed(r, mglVec(b.Pos), moved != (mgl32.Vec3{}))
	m.s.armorKnockbackStep(&m.armorKB, m.m.AttributeInstance(attrKnockbackResistanceName), m.items.stacks[mob.EquipHead:mob.EquipFeet+1])
	if b.OnGround && !m.Dead() {
		m.s.standOnDripleaf(r, mglVec(b.Pos))
		m.tickEggs(r, mglVec(b.Pos), b.Landed)
		m.tickBrittleIce(r, mglVec(b.Pos))
		m.s.standOnOre(r, mglVec(b.Pos), m.m.Sneaking())
	}
	if b.Bounced && !m.Dead() {
		m.soundNamed(packet.SoundEventBounce, m.m.BodyCentre())
		m.s.postEntityGameEvent(r, gameevent.Bounce, mglVec(b.Pos), m)
	}
	if b.Landed && !m.Dead() {
		land := (*Host).landed
		if own := m.class().landed; own != nil {
			land = own
		}
		if !m.m.RefusesFalls() {
			land(m.s, r, m, mglVec(b.Pos), mglVec(b.PrevPos), b.LandedFall, m.m.Type())
		}
		m.landingDust(r, mglVec(b.Pos), b.LandedFall)
		m.s.postEntityGameEvent(r, gameevent.HitGround, mglVec(b.Pos), m)
	}
}

// thoughtHazards are the hazard blocks a mob's box touched in its think, and what they were
// read for: the region, the box and the region's block writes then. tickHazards uses them
// only when all three are still the same, so the blocks it would read are the ones read.
type thoughtHazards struct {
	ok     bool
	r      *world.Region
	lo, hi mgl32.Vec3
	writes uint64
	c      burnContact
}

// thinkHazards reads the hazard blocks the mob's box touches, in the parallel think, so the
// apply after it only hurts. Runs: think.
func (m *Mob) thinkHazards(r *world.Region) {
	if m.ended || m.m.Dead() {
		m.hazards = thoughtHazards{}
		return
	}
	box := m.m.Box()
	lo, hi := mglVec(box.Min), mglVec(box.Max)
	m.hazards = thoughtHazards{ok: true, r: r, lo: lo, hi: hi, writes: r.BlockWrites(), c: m.s.touching(r, lo, hi)}
}

// hasFamily reports the mob in the type family.
func (m *Mob) hasFamily(f string) bool { return slices.Contains(m.m.Families(), f) }

// landingDust tells clients of the dust a mob throws up as it lands at feet after a fall of more
// than fallFree blocks, hurt or not, as BDS 1.26.70: it counts what honey, a bed or hay leaves of
// the fall, and all of one onto slime. Air, barriers and invisible bedrock give none.
func (m *Mob) landingDust(r *world.Region, feet mgl32.Vec3, distance float32) {
	below, ok := r.Block(shape.StandingOn(feet), 0)
	if !ok {
		return
	}
	switch m.s.reg.Blocks.Name(below) {
	case blockname.Air, blockname.Barrier, blockname.InvisibleBedrock:
		return
	case blockname.Slime:
	default:
		distance = m.s.fallOnDistance(r, feet, distance)
	}
	if distance > fallFree {
		m.entity.Send(actorEventData(m.entity.RuntimeID(), packet.ActorEventGroundDust, 0))
	}
}

// landed is BDS's landing for a mob at feet, coming from from in its last step (the player's goes
// through Systems.Fall and FallDamage, which share these rules): slime, honey, a bed or hay changes
// the distance, then damage ceil(distance - 3 - Jump Boost's level), and when that is any a big or small fall sound and
// the fall sound of the block below, both where the step began; a harmless landing is silent, only
// a player's is heard. A mob whose damage sensor takes no fall (cats, iron golems) has none of
// this. The other blocks that change the fall are not counted.
func (s *Host) landed(r *world.Region, l Living, feet, from mgl32.Vec3, distance float32, typ string) {
	distance = s.fallOnDistance(r, feet, distance)
	damage := float32(math.Ceil(float64(distance-s.Tuning(TuneFallFree)-fallBoost(l)))) * s.Tuning(TuneFallDamageScale)
	if !s.fallHurts() {
		damage = 0
	}
	if damage <= 0 {
		return
	}
	sound := packet.SoundEventFallSmall
	if damage >= fallBigDamage {
		sound = packet.SoundEventFallBig
	}
	playSound(r, world.BlockAt(from), soundEvent{name: sound, pos: from, extra: -1, entity: typ}, nil)
	l.TakeDamage(damage, DamageSource{Cause: DamageFall})
	s.playBelow(r, packet.SoundEventFall, feet, from, typ)
}

// livingRegion is the region l is in, nil for none. Runs: that region.
func livingRegion(l Living) *world.Region {
	if e := livingEntity(l); e != nil {
		return e.Region()
	}
	return nil
}

// livingEntity is the entity of a player or mob.
func livingEntity(l Living) *world.Entity {
	switch t := l.(type) {
	case *Player:
		return t.entity
	case *Mob:
		return t.entity
	}
	return nil
}
