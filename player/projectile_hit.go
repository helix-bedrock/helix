package player

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// amethystChimes are the blocks that chime when a projectile hits them.
var amethystChimes = map[string]bool{
	blockname.AmethystBlock:     true,
	blockname.BuddingAmethyst:   true,
	blockname.AmethystCluster:   true,
	blockname.LargeAmethystBud:  true,
	blockname.MediumAmethystBud: true,
	blockname.SmallAmethystBud:  true,
}

// projectileHitBlock is what the block at pos does when anything BDS flies as a projectile
// hits it at at, BDS's onProjectileHit: a target gives power, a bell rings the way it faces
// (not for a wind charge, whose burst rings it), amethyst, its clusters and buds play their
// hit sound and the chime at the block's corner, a big dripleaf tilts, a chorus flower and
// a decorated pot break. arrow is set for what sticks in blocks, by is the player who sent the
// projectile, nil for none, and kind the projectile's type. A block that is not loaded
// here does nothing.
func (s *Host) projectileHitBlock(r *world.Region, pos cube.Pos, at mgl32.Vec3, arrow, wind bool, by *Player, kind string) {
	power, rang := s.HitTarget(r, pos, at, arrow), false
	if b, ok := r.Block(pos, 0); ok {
		name := s.reg.Blocks.Name(b)
		switch {
		case name == blockname.Bell:
			if ring := s.circuits.HitBell; ring != nil && !wind {
				rang = ring(r, pos, b)
			}
		case amethystChimes[name]:
			playSound(r, pos, s.blockSound(packet.SoundEventHit, blockVec(pos), b), nil)
			playSound(r, pos, soundEvent{name: packet.SoundEventAmethystBlockChime, pos: blockVec(pos), extra: -1}, nil)
		}
	}
	s.projectileFacts(r, by, kind, power, rang)
	if f := s.farm; f != nil {
		f.ProjectileHitDripleaf(r, pos)
		f.ProjectileHitChorus(r, pos, s.rules().ProjectilesCanBreakBlocks)
	}
	s.ProjectileHitPot(r, pos)
}

// hitBlockAt is projectileHitBlock for this projectile, and a trident's own: a lightning
// rod takes a channeling one, pointed dripstone breaks under one.
func (t *Projectile) hitBlockAt(r *world.Region, pos cube.Pos, at mgl32.Vec3) {
	t.s.projectileHitBlock(r, pos, at, t.spec.Stick, t.spec.WindBurst, t.owner, t.spec.ID)
	t.tridentOnRod(r, pos)
	t.tridentBreaksDripstone(r, pos)
}

// hitSound plays its sound of hitting something: on a block its ground sound, if it has one.
func (t *Projectile) hitSound(r *world.Region, at mgl32.Vec3, kind projectileHitKind) {
	name := t.spec.HitSound
	if kind != projectileHitEntity && t.spec.HitGroundSound != "" {
		name = t.spec.HitGroundSound
	}
	if name != "" {
		playSound(r, world.BlockAt(at), soundEvent{name: name, pos: at, extra: -1, entity: t.spec.ID}, nil)
	}
}

// projectileDamage is BDS's impact damage on what it may damage: the base, its
// speed times the multiplier, the bow's Power, rounded up if the definition says, then a
// critical hit's random extra.
func projectileDamage(spec ProjectileSpec, speed float32, power int32, critical bool) float32 {
	damage := spec.DamageMin + rand.Float32()*(spec.DamageMax-spec.DamageMin) + speed*spec.PowerMultiplier //nolint:gosec // damage, not a secret
	if power > 0 {
		damage *= float32(power)*powerPerLevel + powerBase
	}
	if spec.CeilDamage {
		damage = float32(math.Ceil(float64(damage)))
	}
	if critical {
		damage += rand.Float32() * (critShare*damage + critFlat) //nolint:gosec // damage, not a secret
	}
	return damage
}

// source is who the projectile hurts as: its owner, or the mob that shot it ("fireballed by
// Ghast"), with no cause set.
func (t *Projectile) source() DamageSource {
	src := DamageSource{Attacker: t.owner}
	if t.owner == nil && t.shooter != nil && !t.shooter.gone {
		src.Mob, src.By, src.Name = t.shooter.m.Type(), t.shooter, t.shooter.displayName()
	}
	return src
}

// hitPlayer hurts and pushes a player. A definition that damages only one family, as a
// snowball does blazes, does no damage to a player but still pushes. The push is the first
// push of a melee hit along its flight, with Punch's extra; BDS's knockback for this was
// not read line by line. A hit in a game with no pvp does nothing to a player shot by one.
func (t *Projectile) hitPlayer(target *Player) {
	if t.owner != nil && t.owner != target && !t.s.rules().PVP {
		return
	}
	var damage float32
	if t.spec.DamageOnly == "" {
		damage = projectileDamage(t.spec, t.vel.Len(), t.power, t.critical)
	}
	if r := target.entity.Region(); r != nil && damage > 0 {
		damage += t.tridentHit(r, target, target.entity.Position())
	}
	g := t.s.game
	src := t.source()
	src.Cause, src.Projectile = causeProjectile, t.spec.ID
	hurt := damage > 0 && g.sys.Hurt(target, damage, src)
	if hurt {
		t.giveHitEffects(target.GiveEffect)
		if !target.creative() {
			t.hitFireFlame(target)
		}
	}
	if hurt && t.spec.StopOnHurt {
		t.tridentHurt()
	}
	if damage > 0 && !hurt && t.spec.Bounce {
		t.vel = t.vel.Mul(projectileBounce)
		t.spec.DestroyOnHit = false
		return
	}
	if (hurt || damage <= 0) && t.spec.Knockback {
		target.projectileKnockback(t.vel, t.punch)
	}
}

// HitEffect is one effect a projectile gives what it hurts, its length in ticks by difficulty.
type HitEffect struct {
	Name               string
	Amplifier          int32
	Easy, Normal, Hard int32
}

// giveHitEffects gives target the projectile's hit effects.
func (t *Projectile) giveHitEffects(give func(ActiveEffect)) {
	for _, h := range t.spec.HitEffects {
		e, ok := t.s.EffectNamed(h.Name)
		if !ok {
			continue
		}
		d := h.Normal
		switch t.s.level.Difficulty {
		case 1: // easy
			d = h.Easy
		case 3: // hard
			d = h.Hard
		}
		give(ActiveEffect{ID: e.ID, Amplifier: h.Amplifier, Duration: d})
	}
}

// hitMob hurts a mob as hitPlayer hurts a player: the projectile's damage (a definition that
// damages only one family damages only mobs of that family), with its shooter as the
// attacker, which also pushes the mob away from the shooter. BDS's knockback along the flight
// was not read; the hit's push stands in. Punch adds its extra push along the flight.
func (t *Projectile) hitMob(target *Mob) {
	var damage float32
	if t.spec.DamageOnly == "" || target.hasFamily(t.spec.DamageOnly) {
		damage = projectileDamage(t.spec, t.vel.Len(), t.power, t.critical)
	}
	if r := target.entity.Region(); r != nil && damage > 0 {
		damage += t.tridentHit(r, target, target.entity.Position())
	}
	var hurt bool
	target.struckBy = t.spec.ID
	defer func() { target.struckBy = "" }()
	switch {
	case damage <= 0:
	case t.owner == nil && t.shooter != nil && !t.shooter.gone:
		// A mob's projectile hurts as that mob, so the kill is its (a creeper's music disc).
		hurt = target.hurtBy(damage, t.shooter.m.ID(), causeProjectile) > 0
	default:
		hurt = target.TakeDamage(damage, DamageSource{Cause: causeProjectile, Attacker: t.owner})
	}
	if hurt && t.spec.StopOnHurt {
		t.tridentHurt()
	}
	if hurt {
		t.giveHitEffects(target.giveEffect)
		t.hitFireFlame(target)
	}
	if hurt && t.punch > 0 {
		// Punch, as BDS: the extra push of 1.6 a level, along the arrow's flight.
		target.pushExtra(float32(math.Atan2(float64(-t.vel[0]), float64(t.vel[2])))*180/math.Pi, t.punch)
	}
	if hurt && t.spec.ID == entityname.ShulkerBullet {
		target.m.ShulkerBulletHit()
	}
	if damage > 0 && !hurt && t.spec.Bounce {
		t.vel = t.vel.Mul(projectileBounce)
		t.spec.DestroyOnHit = false
	}
}

// hittableProjectiles are the kinds of projectile that other projectiles hit; the rest are flown
// through. Measured on BDS 1.26.70.
var hittableProjectiles = map[string]bool{
	entityname.WindChargeProjectile: true, entityname.BreezeWindChargeProjectile: true,
	entityname.Fireball: true, entityname.WitherSkull: true, entityname.WitherSkullDangerous: true,
	entityname.ShulkerBullet: true, entityname.LlamaSpit: true,
}

// hitProjectile is hitting another projectile. As measured on BDS 1.26.70 that takes no damage, so
// an arrow bounces off it and lives; what a player shot turns one that reflects on hurt to
// fly along that player's view, as the player's own hit does (useOnProjectile), unless it
// only harms some family, as a snowball does. One nobody shot leaves it as it is.
func (t *Projectile) hitProjectile(target *Projectile) {
	if t.owner != nil && t.owner.entity != nil && t.spec.DamageOnly == "" && target.spec.ReflectOnHurt && target.age >= target.spec.ReflectTicks {
		target.deflect(t.owner.entity.Rotation().Direction(), t.owner)
	}
	if t.spec.Bounce {
		t.vel = t.vel.Mul(projectileBounce)
		t.spec.DestroyOnHit = false
	}
	if t.spec.StopOnHurt {
		t.tridentHurt()
	}
}

// hitFireFlame sets what a burning arrow (Flame, or lit by fire or lava) hurt on fire for
// projectileFireSeconds, as BDS lights an entity a burning arrow hurts. A target in water
// or rain is not lit (SetOnFire).
func (t *Projectile) hitFireFlame(target Living) {
	if t.fireTicks > 0 {
		target.SetOnFire(projectileFireSeconds)
	}
}

// projectileKnockback pushes the player along a flight.
func (p *Player) projectileKnockback(flight mgl32.Vec3, punch float32) {
	if p.entity == nil {
		return
	}
	resist := max(1-p.attributes.get(attrKnockbackResistance), 0) * p.Tuning(TuneKnockbackTakenScale)
	vel := p.knockbackStep(p.move.velocity, flight[0], flight[2], p.Tuning(TuneKnockbackPush)*resist, p.Tuning(TuneKnockbackLift)*resist)
	if punch > 0 {
		vel = p.knockbackStep(vel, flight[0], flight[2], punch*p.Tuning(TuneKnockbackExtraPush)*resist, punch*p.Tuning(TuneKnockbackExtraLift)*resist)
	}
	p.move.velocity = vel
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: vel, Tick: p.entity.Tick()})
	p.flush()
}

// teleportOwner moves who threw it to where it landed, with BDS's fall damage. BDS finds the
// thrower anywhere in the pearl's dimension, however far: one in another region by now is
// moved at its own next tick.
func (t *Projectile) teleportOwner(r *world.Region, at mgl32.Vec3) {
	p := t.owner
	if p == nil || p.dead() || p.entity == nil {
		return
	}
	if p.entity.Region() == r {
		p.pearlTeleport(at)
		return
	}
	dim := r.Dimension()
	p.Run(func(p *Player) {
		if p.dim == dim {
			p.pearlTeleport(at)
		}
	})
}

// pearlTeleport moves the player to at, where its pearl landed, as BDS's projectile teleport:
// the pearl's sound where it left and where it arrived, then fall damage. Runs: the player's
// region.
func (p *Player) pearlTeleport(at mgl32.Vec3) {
	if p.dead() || p.entity == nil || p.moving != nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	eyes := at.Add(mgl32.Vec3{0, posHeight, 0})
	rot := p.entity.Rotation()
	from := p.entity.Position()
	if !p.entity.Apply(world.Movement{Pos: eyes, Rot: rot, Tick: p.entity.Tick()}) {
		return
	}
	p.move.fall = 0
	p.moveZones(eyes)
	p.send(&packet.MovePlayer{
		EntityRuntimeID: p.runtimeID, Position: eyes, Pitch: rot.Pitch, Yaw: rot.Yaw, HeadYaw: rot.HeadYaw,
		Mode: packet.MoveModeTeleport, Tick: p.entity.Tick(),
		// The client disconnects on a teleport without its cause (see teleportFeet). BDS's
		// projectile teleport sends cause Projectile with the projectile's
		// actor type as the source; that number is not looked up yet, so the source is 0.
		TeleportData: protocol.Option(protocol.TeleportData{TeleportCause: packet.TeleportCauseProjectile}),
	})
	// BDS's projectile teleport plays the pearl's sound, LevelEvent 1032, where
	// the player left and where they arrived. Both go after the teleport, so the client hears
	// the arrival where it now is; the player gets the arrival themselves, as the chunk they
	// landed in may not be in their view yet.
	levelEvent(r, world.BlockAt(from), from, packet.LevelEventSoundTeleportEnderPearl, 0)
	arrive := &packet.LevelEvent{EventType: packet.LevelEventSoundTeleportEnderPearl, Position: eyes}
	r.Broadcast(world.BlockAt(eyes), arrive, p.viewer)
	p.send(arrive)
	p.flush()
	if p.s.fallHurts() {
		p.s.game.sys.Hurt(p, pearlDamage, DamageSource{Cause: DamageFall})
	}
}

// wasPierced is whether it already flew through o.
func (t *Projectile) wasPierced(o *world.Entity) bool {
	for _, p := range t.pierced {
		if p == o {
			return true
		}
	}
	return false
}

// hitExplode blows the projectile up where it hit, as the minecraft:explode its hit event
// adds does: the blast is its shooter's.
func (t *Projectile) hitExplode(r *world.Region, at mgl32.Vec3) {
	b := t.spec.Blast
	ex := &Explosion{
		Pos: at, Radius: b.Power, Kind: ExplosionPlugin, Attacker: t.owner, Shooter: t.shooter,
		Fire: b.CausesFire, BreaksBlocks: b.BreaksBlocks && (!b.Griefing || t.s.MobGriefing()), AllowUnderwater: b.AllowUnderwater,
		MaxResistance: noResistance, DamageScale: b.DamageScale, KnockbackScale: b.KnockbackScale,
		Cause: DamageEntityExplosion, Particle: burstParticle(b.ParticleEffect), Sound: b.SoundEffect,
		ToggleBlocks: b.TogglesBlocks, NegatesFallDamage: b.NegatesFallDamage, launches: true, byProjectile: true,
	}
	if b.MaxResistance > 0 {
		// BDS's blast source is the projectile, so its cap applies.
		ex.MaxResistance, ex.CapResistance = b.MaxResistance, true
	}
	if t.spec.ID == entityname.WitherSkull || t.spec.ID == entityname.WitherSkullDangerous {
		// A wither skull's blast never breaks the blocks a wither never breaks.
		ex.Spares = witherSpares
	}
	if ex.Sound == "" {
		ex.Sound = packet.SoundEventExplode
	}
	t.s.Explode(r, ex)
}
