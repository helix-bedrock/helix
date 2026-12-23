package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// The mace, from BDS 1.26.60's MaceItem: its attack bonus,
// part of the base damage that Strength, Weakness and a critical hit then scale (the
// attack's damage), and its hurtEnemy: wear 1, and
// after a fall of more than 1.5 blocks the smash. Density and Breach are item_enchant.go's.
//
// Wind Burst bursts at the attacker after a smash. Not done: the smash for mobs holding a
// mace. BDS skips pushing the
// attacker's own tamed pets; nothing is tamed yet.

// The mace's numbers.
const (
	// maceSmashFall is the fall a smash needs; maceHeavyFall the fall above which the
	// landing sound is the heavy one.
	maceSmashFall = 1.5
	maceHeavyFall = 5
	// The bonus: 4 a block up to 3, 2 a block up to 8, 1 a block beyond.
	maceFirstBlocks = 3
	maceFirstRate   = 4
	maceMidBlocks   = 8
	maceMidRate     = 2
	// maceReach is how far around the target the smash pushes; macePush scales the push
	// by how much nearer than maceReach the entity is; maceLift is the push upward.
	maceReach = 2.5
	macePush  = 0.6
	maceLift  = 0.6
	// windBurstRadius is Wind Burst's burst size; windBurstPower its knockback by level
	// (1 to 3), as BDS's enchantment gives it.
	windBurstRadius = 3
	// enchantWindBurst is BDS's Wind Burst enchantment ID.
	enchantWindBurst = int16(38)
	// nameArmorStand is never pushed by a smash.
	nameArmorStand = "minecraft:armor_stand"
)

// MaceBonus is the mace's extra damage for an attacker that has fallen fall blocks.
func MaceBonus(fall float32) float32 {
	switch {
	case fall <= maceSmashFall:
		return 0
	case fall <= maceFirstBlocks:
		return fall * maceFirstRate
	case fall <= maceMidBlocks:
		return maceFirstBlocks*maceFirstRate + (fall-maceFirstBlocks)*maceMidRate
	}
	return maceFirstBlocks*maceFirstRate + (maceMidBlocks-maceFirstBlocks)*maceMidRate + fall - maceMidBlocks
}

// maceSmash is the mace's hurtEnemy after p hit target: with the attacker not gliding and
// fallen more than 1.5 blocks, its fall stops (speed down cleared, fall distance gone, so the
// landing hurts from here), the smash sound plays where it is, dust rises at the target's
// feet when the target is on the ground or in a liquid, and every other player and mob
// within 2.5 blocks of the target's box is pushed away from it. Runs: the region.
func (p *Player) maceSmash(r *world.Region, target *world.Entity) {
	fall := p.FallDistance()
	if p.inventory.Held().Name != itemname.Mace || fall <= maceSmashFall || p.Moving(MoveGliding) || target == nil {
		return
	}
	v := p.Velocity()
	p.move.fall = 0
	p.move.wind.smash(p.entity.Position()[1])
	p.SetVelocity(mgl32.Vec3{v[0], 0, v[2]})
	p.showSmash(r, target, fall)
	p.smashPush(r, target)
	p.windBurstSmash(r)
}

// windBurstPower is Wind Burst's knockback by level, 1 to 3.
var windBurstPower = [...]float32{1.25, 1.8, 2.25}

// windBurstSmash is Wind Burst after a smash: a burst of wind at the attacker that hurts
// nothing and breaks nothing but throws the attacker (and what is near) up and away, and
// spares the attacker the landing. Above level 3 the level 3 knockback is used.
func (p *Player) windBurstSmash(r *world.Region) {
	lvl := heldEnchant(p.inventory.Held(), enchantWindBurst)
	if lvl <= 0 {
		return
	}
	p.move.wind.active = false
	k := windBurstPower[min(int(lvl), len(windBurstPower))-1]
	p.s.Explode(r, &Explosion{
		Pos: p.feet(), Radius: windBurstRadius, Kind: ExplosionWindCharge, Attacker: p,
		AllowUnderwater: true, MaxResistance: noResistance, KnockbackScale: k,
		Cause: DamageEntityExplosion, Particle: packet.LevelEventParticlesWindExplosion, Sound: packet.SoundEventWindChargeBurst,
		ToggleBlocks: true, NegatesFallDamage: true,
	})
}

// showSmash plays the smash sound where the attacker is, heavier for a longer fall onto a
// grounded target, and raises dust at the target's feet when it is on the ground or in a
// liquid.
func (p *Player) showSmash(r *world.Region, target *world.Entity, fall float32) {
	feet := target.Position()
	if t, ok := target.Owner().(*Player); ok {
		feet = t.AttachPos(AttachFeet)
	}
	grounded := target.OnGround()
	sound := packet.SoundEventMaceSmashAir
	if grounded {
		sound = packet.SoundEventMaceSmashGround
		if fall > maceHeavyFall {
			sound = packet.SoundEventMaceHeavySmashGround
		}
	}
	playSound(r, p.eyeBlock(), soundEvent{name: sound, pos: p.entity.Position(), extra: -1, entity: entityname.Player}, nil)
	if grounded || p.s.liquidAtFeet(r, feet) {
		levelEvent(r, world.BlockAt(feet), feet, packet.LevelEventParticleSmashAttackGroundDust, 0)
	}
}

// smashPush pushes every other player and mob within the mace's reach of the target's box
// away from the target, more the nearer it is.
func (p *Player) smashPush(r *world.Region, target *world.Entity) {
	b, ok := target.Owner().(Blastable)
	if !ok {
		return
	}
	lo, hi, ok := b.BlastBox()
	if !ok {
		return
	}
	reach := mgl32.Vec3{maceReach, maceReach, maceReach}
	lo, hi = lo.Sub(reach), hi.Add(reach)
	for _, o := range r.AppendEntitiesIn(nil, lo[0], lo[2], hi[0], hi[2]) {
		if o == target || o == p.entity {
			continue
		}
		m, ok := o.Owner().(Moving)
		if !ok || !smashPushes(o) {
			continue
		}
		pos := o.Position()
		if pos[0] < lo[0] || pos[0] > hi[0] || pos[1] < lo[1] || pos[1] > hi[1] || pos[2] < lo[2] || pos[2] > hi[2] {
			continue
		}
		d := pos.Sub(target.Position())
		dist := d.Len()
		push := (maceReach - dist) * macePush
		var dx, dz float32
		if dist >= minPushDist {
			dx, dz = d[0]/dist, d[2]/dist
		}
		m.SetVelocity(m.Velocity().Add(mgl32.Vec3{dx * push, maceLift, dz * push}))
	}
}

// smashPushes reports whether a smash pushes o: players not spectating and mobs other
// than armour stands.
func smashPushes(o *world.Entity) bool {
	switch e := o.Owner().(type) {
	case *Player:
		return e.mode() != GameModeSpectator
	case *Mob:
		return e.m.Type() != nameArmorStand
	}
	return false
}

// minPushDist is the distance under which a smash pushes only upward.
const minPushDist = 0.0001

// liquidAtFeet reports water or lava in the block at a position.
func (s *Host) liquidAtFeet(r *world.Region, at mgl32.Vec3) bool {
	liq, ok := s.liquidIn(r, world.BlockAt(at))
	if !ok {
		return false
	}
	m := s.reg.Blocks.Properties(liq).Material
	return m == registry.MaterialWater || m == registry.MaterialLava
}
