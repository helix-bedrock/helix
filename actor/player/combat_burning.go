package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Burning, from BDS 1.26.60: fire and soul fire blocks and lava hurt what is inside them and
// set it on fire (their entityInside), the player's minecraft:hurt_on_condition hurts it in
// lava, and the on-fire timer hurts it once a second until it runs out or water puts it out
// (BDS's OnFire system). Dropped items burn the same way; fire-resistant items take nothing.
// The research note is private.

// Damage causes of fire, as BDS's ActorDamageCause numbers them.
const (
	DamageFire     DamageCause = mob.CauseFire
	DamageFireTick DamageCause = mob.CauseFireTick
	DamageLava     DamageCause = mob.CauseLava
)

// Numbers of BDS's burning.
const (
	// fireBlockDamage and soulFireDamage are what standing in fire or soul fire deals each
	// tick; lava deals fireBlockDamage too, besides lavaDamage.
	fireBlockDamage = 1
	soulFireDamage  = 2
	// lavaDamage is the player's minecraft:hurt_on_condition in lava, each tick.
	lavaDamage = 4
	// burnSeconds is how long touching fire or lava sets something on fire.
	burnSeconds = 8
	ticksPerSec = 20
	// fireProtectionCut is how much of the fire time each level of Fire Protection worn
	// takes off.
	fireProtectionCut = 0.15
	// burnEvery is how often the fire hurts, in ticks; burnDamage is how much.
	burnEvery  = 20
	burnDamage = 1
	// immuneBurnOut is how fast fire goes out on something fire does not hurt.
	immuneBurnOut = 4
	// liquidLevels is how many heights a liquid has; a source stands one short of a full
	// block.
	liquidLevels = 9
	// fizzHeightShift is where the height sits in the fizz particles' data, above the width.
	fizzHeightShift = 8
)

// burnContact is what an entity's box touches that burns.
type burnContact struct {
	// fire is the damage of the fire it stands in (fire or soul fire), 0 for none.
	fire float32
	// lava is set when it is in lava; lavaBurn when it is deep enough in lava for lava's
	// entityInside, which needs the lava's surface above the bottom of the box.
	lava, lavaBurn bool
	// contact is the block touched that hurts by contact, cactus first.
	contact contactBlock
	// eyeblossom is set when the box touches an open eyeblossom, which poisons bees.
	eyeblossom bool
	// campfire is the campfire or candle touched, lit or not.
	campfire campfireTouch
}

// burning reports whether c touches anything that sets on fire.
func (c burnContact) burning() bool { return c.fire > 0 || c.lavaBurn }

// touching finds what the box lo..hi touches that burns, as BDS's checkInsideBlocks walks the
// blocks inside the box.
func (s *Host) touching(r *world.Region, lo, hi mgl32.Vec3) burnContact {
	var c burnContact
	shrink := mgl32.Vec3{shape.InsideShrink, shape.InsideShrink, shape.InsideShrink}
	lo, hi = lo.Add(shrink), hi.Sub(shrink)
	from, to := world.BlockAt(lo), world.BlockAt(hi)
	blocks := s.reg.Blocks
	var cc world.ChunkCache
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				pos := cube.Pos{x, y, z}
				b, ok := r.CachedBlock(&cc, pos, 0)
				if !ok {
					continue
				}
				if k := s.contactOf(b); k != contactNone && (c.contact == contactNone || k == contactCactus) {
					c.contact = k
				}
				c.eyeblossom = c.eyeblossom || s.farm != nil && s.farm.IsOpenEyeblossom(b)
				switch name := blocks.Name(b); {
				case isCampfireName(name):
					s.touchCampfire(&c.campfire, pos, b)
					continue
				case name == blockname.Fire:
					c.fire = max(c.fire, fireBlockDamage)
					continue
				case name == blockname.SoulFire:
					c.fire = max(c.fire, soulFireDamage)
					continue
				}
				if !c.campfire.candle && s.fire != nil && s.fire.IsCandle(b) && !s.fire.CandleLit(b) {
					c.campfire.candle, c.campfire.candlePos = true, pos
				}
				if m, _ := liquid.CachedMaterialAt(s.reg.Blocks, r, &cc, pos); m == registry.MaterialLava {
					c.lava = true
					if s.liquidTop(r, pos) > lo[1] {
						c.lavaBurn = true
					}
				}
			}
		}
	}
	return c
}

// liquidTop is the height of the surface of the liquid at pos: one ninth below the top of the
// block per level of depth, and a source one ninth below it.
func (s *Host) liquidTop(r *world.Region, pos cube.Pos) float32 {
	depth := int32(0)
	for layer := uint8(0); layer < 2; layer++ {
		if b, ok := r.Block(pos, layer); ok {
			if d, ok := s.reg.Blocks.States(b)[statename.LiquidDepth].(int32); ok {
				depth = d
				break
			}
		}
	}
	if depth >= liquid.FallingDepth {
		depth = 0
	}
	return float32(pos[1]) + 1 - float32(depth+1)/liquidLevels
}

// burnState is a player's on-fire timer, BDS's OnFire component.
type burnState struct {
	ticks int32
	shown bool
	// inLava is set while the player touches lava, where water puts no fire out.
	inLava bool
	// splashed is set by a water bottle until the fire has had its next step (burnDown).
	splashed bool
}

// OnFire returns how many ticks the player has left on fire. Runs: the player's region.
func (p *Player) OnFire() int32 { return p.burn.ticks }

// SetOnFire sets the player on fire for seconds, as BDS's setOnFire: each level of Fire
// Protection worn takes 15% off, and a longer fire already burning is kept. Runs: the
// player's region.
func (p *Player) SetOnFire(seconds int32) {
	// As BDS, a player in water or rain is not set on fire.
	if seconds <= 0 || p.dead() || p.entity != nil && p.Wet() {
		return
	}
	ticks := seconds * ticksPerSec
	if p.entity != nil && p.entity.Region() != nil {
		var ok bool
		if seconds, ok = p.s.combustAllowed(p.entity.Region(), p.entity.Position(), p, seconds); !ok || seconds <= 0 {
			return
		}
		ticks = seconds * ticksPerSec
	}
	if prot := p.fireProtection(); prot > 0 {
		share := min(max(1-float64(prot)*fireProtectionCut, 0), 1)
		ticks = int32(math.Round(float64(ticks) * share))
	}
	p.burn.ticks = max(p.burn.ticks, ticks)
	p.showBurning()
}

// Extinguish puts the player's fire out. Runs: the player's region.
func (p *Player) Extinguish() {
	p.burn.ticks = 0
	p.showBurning()
}

// fireProtection is the sum of the Fire Protection levels of the armour worn.
func (p *Player) fireProtection() int32 {
	var n int32
	for _, s := range p.inventory.armor {
		s.EachEnchant(func(id, lvl int16) {
			if id == item.EnchantFireProtection {
				n += int32(lvl)
			}
		})
	}
	return n
}

// fireImmune is BDS's isFireImmune for a player: creative and spectator, whom nothing but the
// void hurts. Assumed from the game modes, not read.
func (p *Player) fireImmune() bool { return p.invulnerable() }

// tickBurning is a player's tick of the shared hazards (mob_living.go): what it stands in hurts
// it and sets it on fire, and lava hurts it; its fire burns down later in the tick (burnDown). A berry bush also slows it.
// Runs: the player's region, once a tick.
func (p *Player) tickBurning() {
	if p.entity == nil || p.dead() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	lo, hi := p.bodyBox()
	moved := p.move.moved
	if p.invulnerable() {
		// Creative and spectator players take no contact damage.
		moved = mgl32.Vec3{}
	}
	p.s.hotBlockStep(r, p, lo, hi)
	c := p.s.touching(r, lo, hi)
	p.move.inBerry = c.contact == contactBerry
	if p.invulnerable() && c.contact == contactCactus {
		c.contact = contactNone
	}
	p.s.tickHazardsFrom(r, p, moved, c)
	p.burn.inLava = c.lava
	if c.lava {
		p.awardLavaSwim()
	}
	// Every tick, so a player who joins or stands still on a leaf tips it too.
	p.s.standOnDripleaf(r, lo)
	p.tickFrostWalk(r)
	p.tickSoulSpeed(r, p.move.moved != (mgl32.Vec3{}))
	p.s.armorKnockbackStep(&p.armorKB, &p.attributes[attrKnockbackResistance], p.inventory.armor[:])
	if p.entity.OnGround() && !p.spectating() {
		p.s.standOnOre(r, p.feet(), p.Sneaking())
		p.s.standOnEggs(r, p.feet(), playerVolume, entityname.Player, p.abilities.Flag(AbilityMine))
		p.s.standOnBrittleIce(r, p.feet(), p.vehicle != nil, false)
	}
}

// burnDown is the player's burnStep. A player nothing hurts is out at once. Runs: Late.
func (p *Player) burnDown(e *world.Entity) {
	defer func() { p.burn.splashed = false }()
	r := e.Region()
	if p.burn.ticks <= 0 || r == nil || p.dead() {
		return
	}
	defer p.guard()
	if p.invulnerable() {
		p.Extinguish()
		return
	}
	lo, hi := p.bodyBox()
	p.s.burnStep(r, p, lo, hi, p.burn.inLava)
}

// showBurning tells everyone, the player too, when the fire flag changes.
func (p *Player) showBurning() {
	on := p.burn.ticks > 0
	if on == p.burn.shown || p.entity == nil {
		return
	}
	p.burn.shown = on
	pk := actorDataAt(p.runtimeID, protocol.EntityMetadata{protocol.EntityDataKeyFlags: p.actorFlags()}, p.entity.Tick())
	p.entity.Send(pk)
	p.send(pk)
}

// tickBurning is a dropped item's tick of fire: fire and lava hurt it and set it on fire, and
// the fire burns down, hurting once a second. Fire-resistant items take nothing and their fire
// goes out four times as fast. Water puts it out unless it is in lava. Its health is 5, so an
// item in fire or lava is gone in five ticks.
func (i *ItemActor) tickBurning(r *world.Region, e *world.Entity, inWater bool) {
	at := e.Position()
	half := mgl32.Vec3{ItemHalfSize, ItemHalfSize, ItemHalfSize}
	c := i.s.touching(r, at.Sub(half), at.Add(half))
	if i.tickContact(e, c); i.taken {
		return
	}
	immune := i.s.game != nil && i.s.game.fireResistant[i.stack.Name]
	// BDS's item tick fizzes in lava; the lead heard the same in fire on BDS, which the code read so
	// far does not show.
	if (c.lava || c.fire > 0) && !immune {
		playSound(r, world.BlockAt(at), soundEvent{name: packet.SoundEventFizz, pos: at}, nil)
	}
	if !immune && c.burning() {
		if c.fire > 0 {
			i.loseHealth(e, c.fire)
		}
		if !i.taken && c.lavaBurn {
			i.loseHealth(e, fireBlockDamage)
		}
		if !i.taken {
			i.burnTicks = max(i.burnTicks, burnSeconds*ticksPerSec)
		}
	}
	if i.taken || i.burnTicks <= 0 {
		i.showBurning(e)
		return
	}
	switch {
	case inWater && !c.lava:
		i.burnTicks = 0
		fizzOut(r, at.Sub(half), at.Add(half))
	case immune:
		i.burnTicks -= immuneBurnOut
	default:
		if i.burnTicks%burnEvery == 0 {
			i.loseHealth(e, burnDamage)
		}
		i.burnTicks--
	}
	if !i.taken {
		i.showBurning(e)
	}
}

// loseHealth takes damage from the item's health; it is gone at none left.
func (i *ItemActor) loseHealth(e *world.Entity, damage float32) {
	i.s.postEntityGameEvent(e.Region(), gameevent.EntityDamage, e.Position(), i)
	i.health -= int32(damage)
	if i.health <= 0 {
		i.taken = true
		i.spillStored(e)
		e.Remove()
	}
}

// showBurning tells those who see the item when its fire flag changes.
func (i *ItemActor) showBurning(e *world.Entity) {
	on := i.burnTicks > 0 && !i.taken
	if on == i.burnShown {
		return
	}
	i.burnShown = on
	i.sendFlags(e)
}

// fizzOut is BDS's sound and smoke of a fire put out by water, for the box lo..hi: the fizz
// at its middle and the fizz particles from its corner, sized by its width and height.
func fizzOut(r *world.Region, lo, hi mgl32.Vec3) {
	mid := lo.Add(hi).Mul(0.5)
	at := world.BlockAt(mid)
	playSound(r, at, soundEvent{name: packet.SoundEventFizz, pos: mid, extra: -1}, nil)
	size := hi.Sub(lo)
	width := int32(math.Ceil(float64(size[0])))
	height := int32(math.Ceil(float64(size[1])))
	levelEvent(r, at, lo, packet.LevelEventParticlesFizzEffect, width+height<<fizzHeightShift)
}

// Cactus and sweet berry bush damage, from BDS 1.26.60. Each tick BDS's EntityInside system
// walks the blocks inside an entity's box (shrunk by 0.001, as for fire) and records the block
// that touched it; the actor's base tick then asks that block whether it hurts (a Block
// virtual) and, if so, deals 1 contact damage from it (an ActorDamageByBlockSource):
//
//   - Cactus always hurts. Its box is 1/16 inside its cell, so walking into one counts.
//   - A sweet berry bush hurts only mobs (players too) when it is past its first growth stage
//     and the mob moved more than 0.003 blocks along x or z that tick.
//
// Dropped items run the same base tick: their health is 5 and they have no hurt cooldown, so a
// cactus destroys an item in five ticks. Berry bushes leave items alone (not mobs).
// Jumping on a berry bush does nothing more in BDS; only farmland is trampled.

// DamageContact is BDS's ActorDamageCause for touching a cactus or berry bush.
const DamageContact DamageCause = mob.CauseContact

const (
	contactDamage  = 1
	berryMoveLimit = 0.003
)

// contactBlock is what a box touches that hurts by contact.
type contactBlock uint8

const (
	contactNone contactBlock = iota
	contactCactus
	contactBerry
)

// contactOf reports whether the block b hurts by contact: a cactus, or a berry bush past its
// first stage.
func (s *Host) contactOf(b uint32) contactBlock {
	switch s.reg.Blocks.Name(b) {
	case blockname.Cactus:
		return contactCactus
	case blockname.SweetBerryBush:
		if g, ok := s.reg.Blocks.States(b)[statename.Growth].(int32); ok && g > 0 {
			return contactBerry
		}
	}
	return contactNone
}

// eyeblossomPoison is how many ticks an open eyeblossom poisons a bee for.
const eyeblossomPoison = 25

// touchEyeblossom is an open eyeblossom's effect on what is in it: a bee is poisoned for a short
// while, again when that has run out, but not in a peaceful world. Measured on BDS 1.26.70.
func (m *Mob) touchEyeblossom() {
	if !m.class().eyeblossomPoisons || m.s.Difficulty() == DifficultyPeaceful {
		return
	}
	if _, has := m.m.Effects().Get(EffectPoison); !has {
		m.giveEffect(effect.Instance{ID: EffectPoison, Duration: eyeblossomPoison})
	}
}

// tickContact is a dropped item's contact damage: a cactus takes 1 from its health each tick.
func (i *ItemActor) tickContact(e *world.Entity, c burnContact) {
	if c.contact == contactCactus && !i.taken {
		i.loseHealth(e, contactDamage)
	}
}
