package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob/wither"
	"github.com/helix-bedrock/helix/world"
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

// source is who the projectile hurts as: its owner, or the mob that shot it ("fireballed by
// Ghast"), with no cause set.
func (t *Projectile) source() DamageSource {
	src := DamageSource{Attacker: t.owner}
	if t.owner == nil && t.shooter != nil && !t.shooter.gone {
		src.Mob, src.By, src.Name = t.shooter.m.Type(), t.shooter, t.shooter.displayName()
	}
	return src
}

// impactDamage is what the projectile does to what it hits now, before armour.
func (t *Projectile) impactDamage() float32 {
	return t.spec.Damage(t.s.Rand(), t.vel.Len(), t.power, t.critical, t.s.Difficulty())
}

// hitPlayer hurts and pushes a player. A definition that damages only one family, as a
// snowball does blazes, does no damage to a player but still pushes. The push is the first
// push of a melee hit, away from where pushesFrom says, with Punch's extra along its flight. A hit in a game with no pvp does nothing to a player shot by one.
func (t *Projectile) hitPlayer(target *Player, at mgl32.Vec3) {
	if t.owner != nil && t.owner != target && !t.s.rules().PVP {
		return
	}
	var damage float32
	if t.spec.DamageOnly == "" {
		damage = t.impactDamage()
	}
	if r := target.entity.Region(); r != nil && damage > 0 {
		damage += t.tridentHit(r, target, target.entity.Position())
	}
	g := t.s.game
	src := t.source()
	src.Cause, src.Projectile = causeProjectile, t.spec.ID
	hurt := damage > 0 && g.sys.Hurt(target, damage, src)
	t.giveHitEffects(target.GiveEffect)
	if hurt {
		if !target.creative() {
			t.hitFireFlame(target)
		}
	}
	if hurt && t.spec.StopOnHurt {
		t.tridentHurt()
	}
	if damage > 0 && !hurt && t.spec.Bounce {
		t.bounce()
		return
	}
	if (hurt || damage <= 0) && t.spec.Knockback {
		from := at
		if damage > 0 {
			from = t.pushesFrom(target.entity.Region(), at)
		}
		target.projectileKnockback(target.feet().Sub(from), t.vel, t.push(target), t.punch)
	}
}

// pushesFrom is where a hit at at that hurt pushes away from, as measured on BDS 1.26.70: whoever
// shot it, or at when nobody did or that mob is gone. Runs: owner of r.
func (t *Projectile) pushesFrom(r *world.Region, at mgl32.Vec3) mgl32.Vec3 {
	switch {
	case t.owner != nil:
		at, _ = t.owner.placeFrom(r)
	case t.shooter != nil && !t.shooter.gone:
		at = t.shooter.entity.Position()
	}
	return at
}

// hitEffectMinTicks is the length a hit effect must pass to be given: a difficulty's length
// at or below it (the wither skull's 0 on easy) gives nothing.
const hitEffectMinTicks = 20

// giveHitEffects gives the mob or player a projectile hit its hit effects, as BDS does on
// every such hit, whether it hurt or not (a wither skull does no damage of its own, only its
// blast).
func (t *Projectile) giveHitEffects(give func(ActiveEffect)) {
	for _, h := range t.spec.HitEffects {
		e, ok := t.s.EffectNamed(h.Name)
		if !ok {
			continue
		}
		d := h.Normal
		switch t.s.Difficulty() {
		case DifficultyEasy:
			d = h.Easy
		case DifficultyHard:
			d = h.Hard
		}
		if d <= hitEffectMinTicks {
			continue
		}
		give(ActiveEffect{ID: e.ID, Amplifier: h.Amplifier, Duration: d})
	}
}

// hitMob hurts a mob as hitPlayer hurts a player: the projectile's damage (a definition that
// damages only one family damages only mobs of that family), with its shooter as the
// attacker. The push is away from the shooter, or from at, where it hit, when nobody shot it or the hit
// does no damage, as measured on BDS 1.26.70, where such a hit hurts and pushes too. Punch adds its extra
// push along the flight.
func (t *Projectile) hitMob(target *Mob, at mgl32.Vec3) {
	var damage float32
	if t.spec.DamageOnly == "" || target.hasFamily(t.spec.DamageOnly) {
		damage = t.impactDamage()
	}
	if r := target.entity.Region(); r != nil && damage > 0 {
		damage += t.tridentHit(r, target, target.entity.Position())
	}
	var hurt bool
	target.struckBy = t.spec.ID
	defer func() { target.struckBy = "" }()
	shooter := behavior.NoID
	if t.owner == nil && t.shooter != nil && !t.shooter.gone {
		shooter = t.shooter.m.ID()
	}
	switch {
	case damage <= 0:
		r := target.entity.Region()
		if r != nil && t.spec.Knockback && target.hurtHarmless(r, t.owner, shooter, causeProjectile) {
			by := t.pusher()
			target.knockAway(at, t.push(by), by.Tuning(TuneKnockbackLiftScale))
		}
	case t.owner == nil && t.shooter != nil && !t.shooter.gone:
		// A mob's projectile hurts as that mob, so the kill is its (a creeper's music disc).
		_, hurt = target.hurtBy(damage, shooter, causeProjectile)
	default:
		hurt = target.TakeDamage(damage, DamageSource{Cause: causeProjectile, Attacker: t.owner, NoPush: !t.spec.Knockback})
	}
	if hurt && t.owner == nil && t.spec.Knockback && target.stand == nil && !target.Dead() {
		target.knockAway(t.pushesFrom(target.entity.Region(), at), tunedPush(t.s), t.s.Tuning(TuneKnockbackLiftScale))
	}
	if hurt && t.spec.StopOnHurt {
		t.tridentHurt()
	}
	t.giveHitEffects(target.giveEffect)
	if hurt {
		t.hitFireFlame(target)
	}
	if hurt && t.punch > 0 {
		// Punch, as BDS: the extra push of 1.6 a level, along the arrow's flight.
		target.pushExtra(float32(degrees(math.Atan2(float64(-t.vel[0]), float64(t.vel[2])))), t.punch)
	}
	if hurt && t.spec.ID == entityname.ShulkerBullet {
		target.m.ShulkerBulletHit()
	}
	if damage > 0 && !hurt && t.spec.Bounce {
		t.bounce()
	}
}

// bounce turns it back off what refused its hit. It lives and, as measured on BDS 1.26.70, falls past
// everything alive until it has lain in a block.
func (t *Projectile) bounce() {
	t.vel = t.vel.Mul(projectileBounce)
	t.spec.DestroyOnHit, t.spec.SingleTarget = false, true
}

// hitProjectile is hitting another projectile. As measured on BDS 1.26.70 that takes no damage, so
// an arrow bounces off it and lives; what a player shot turns one that reflects on hurt to
// fly along that player's view, as the player's own hit does (useOnProjectile), unless it
// only harms some family, as a snowball does. One nobody shot leaves it as it is.
func (t *Projectile) hitProjectile(target *Projectile) {
	if t.owner != nil && t.owner.entity != nil && t.spec.DamageOnly == "" && target.reflects() {
		_, rot := t.owner.placeFrom(t.entity.Region())
		target.deflect(rot.Direction(), t.owner)
	}
	if t.spec.Bounce {
		t.bounce()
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

// pusher is whose tuning the projectile's pushes have: its player's, or the server's.
func (t *Projectile) pusher() tuned {
	if t.owner != nil && t.owner.entity != nil {
		return t.owner
	}
	return t.s
}

// push is the first push of the projectile's hit: its definition's, or a normal hit's with by's tuning.
func (t *Projectile) push(by tuned) hitPush {
	if t.spec.Push != nil {
		return presetPush(*t.spec.Push)
	}
	return tunedPush(by)
}

// projectileKnockback pushes the player along away, and Punch along the projectile's flight.
func (p *Player) projectileKnockback(away, flight mgl32.Vec3, k hitPush, punch float32) {
	if p.entity == nil {
		return
	}
	resist, ok := p.knockbackLeft()
	if !ok {
		return
	}
	resist *= p.Tuning(TuneKnockbackTakenScale)
	vel := knockbackOf(p.move.velocity, away[0], away[2], k.push*resist, k.lift*resist, k.retain, p.Tuning(TuneKnockbackLiftScale), k.liftCap)
	if punch > 0 {
		vel = p.knockbackStep(vel, flight[0], flight[2], punch*p.Tuning(TuneKnockbackExtraPush)*resist, punch*p.Tuning(TuneKnockbackExtraLift)*resist)
	}
	p.move.velocity = vel
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: vel, Tick: p.entity.Tick()})
	p.flush()
}

// teleportOwner moves who threw it to where it landed, with BDS's fall damage. BDS finds the
// thrower anywhere in the pearl's dimension, however far: one in another region by now is
// moved at its own next tick. One read from a save (after a restart, or its chunk was
// unloaded since) moves nobody, as on BDS, even with its thrower online.
func (t *Projectile) teleportOwner(r *world.Region, at mgl32.Vec3) {
	p := t.owner
	if p == nil || p.dead() || p.entity == nil || t.saved != nil {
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
// off what it rides, landing beside it, then the pearl's sound where it left and where it
// arrived, then fall damage. One asleep stays in bed, unhurt. Runs: the player's region.
func (p *Player) pearlTeleport(at mgl32.Vec3) {
	if p.dead() || p.sleep.asleep || p.entity == nil || p.moving != nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	p.leaveVehicle()
	eyes, from := positionAt(at), p.entity.Position()
	// BDS's projectile teleport sends cause Projectile with the projectile's actor type as the
	// source; that number is not looked up yet, so the source is 0.
	if !p.teleportFeetCause(at, p.entity.Rotation(), packet.TeleportCauseProjectile) {
		return
	}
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
		ToggleBlocks: b.TogglesBlocks, NegatesFallDamage: b.NegatesFallDamage, launches: true, byProjectile: true, projectile: t.spec.ID,
	}
	if b.MaxResistance > 0 {
		// BDS's blast source is the projectile, so its cap applies.
		ex.MaxResistance, ex.CapResistance = b.MaxResistance, true
	}
	if t.spec.ID == entityname.WitherSkull || t.spec.ID == entityname.WitherSkullDangerous {
		// A wither skull's blast never breaks the blocks a wither never breaks.
		ex.Spares = wither.Spares
	}
	if ex.Sound == "" {
		ex.Sound = packet.SoundEventExplode
	}
	t.s.Explode(r, ex)
}

// Bottles o' enchanting, from BDS 1.26.60's GrantXpSubcomponent (parse, hit):
// the xp_bottle entity's grant_xp shows a potion splash in the bottle's colour and
// leaves experience orbs worth minXP plus a random number below maxXP - minXP.
const (
	// xpBottleColour is the splash's colour, BDS's (0.2196, 0.3647, 0.7765, 1) as ARGB.
	xpBottleColour uint32 = 0xff385dc6
)

// grantXP is the bottle breaking where it hit: the splash, then the orbs.
func (t *Projectile) grantXP(r *world.Region, at mgl32.Vec3) {
	t.splashShow(r, at, xpBottleColour, false)
	t.s.SpawnExperience(r, at, t.spec.XP(r.Rand()))
}
