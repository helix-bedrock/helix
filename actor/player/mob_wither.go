package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/difficulty"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob/wither"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// The wither. Its definition only gives it goals and a boss bar; the boss itself is BDS's
// own class: the charge-up after it appears, three heads that shoot skulls, the blocks it
// breaks after a hurt, the armoured half that lands with a blast and charges, and a death
// that takes ten seconds and ends in a blast. Its state, numbers and rules are the package
// actor/mob/wither; what it does to the world is here.

// The wither's sounds.
const (
	soundWitherSpawn = packet.SoundEventSpawn
	soundWitherDeath = packet.SoundEventDeath
	soundWitherShoot = packet.SoundEventShoot
	soundWitherBreak = packet.SoundEventBreakBlock
)

// witherBoss is a wither in the engine.
type witherBoss struct {
	wither.Boss
	// bar is its boss bar.
	bar mobBossBar
	// cause is what killed it.
	cause DamageCause
}

// isWither reports a wither.
func (m *Mob) isWither() bool { return m.m.Type() == entityname.Wither }

// newWither is the state of a wither with its health as it is.
func (m *Mob) newWither() *witherBoss {
	w := &witherBoss{Boss: wither.New(m.m.MaxHealth())}
	// Its death is run here, so the mob's own never ends.
	m.m.SetDeathTicks(math.MaxInt32)
	m.m.SetFollowRange(wither.FollowRange)
	return w
}

// witherSpawned starts a wither that just appeared: less health on easy and normal, one
// health that fills as it charges up, and no hurting it until then.
func (m *Mob) witherSpawned() {
	m.m.SetMaxHealth(wither.SpawnHealth(m.m.MaxHealth(), difficulty.Level(m.s.Difficulty()))) //nolint:gosec // 0 to 3
	m.wither = m.newWither()
	m.wither.Spawn = wither.SpawnTicks
	m.m.SetHealth(1)
	m.m.SetBaseSpeed(m.wither.BaseSpeed())
}

// witherData adds the wither's actor data.
func (m *Mob) witherData(md protocol.EntityMetadata) {
	if m.wither != nil {
		m.wither.Data(md, m.m.Target())
	}
}

// setAerial changes which half the wither shows.
func (m *Mob) setAerial(on bool) {
	m.wither.Aerial = on
	m.m.SetFlag(behavior.FlagPowered, !on)
}

// witherCentre returns the middle of the wither's collision box.
func (m *Mob) witherCentre() mgl32.Vec3 {
	_, h := m.m.Size()
	return mglVec(m.m.Pos()).Add(mgl32.Vec3{0, h / 2, 0})
}

// witherHead returns the central head position for index zero or a side head for one or two.
func (m *Mob) witherHead(head int) mgl32.Vec3 {
	return mglVec(wither.Head(m.m.Pos(), m.m.BodyYaw(), head))
}

// witherBlast blows up at pos with the wither as the source: its eyes at the end of the charge-up
// and of its death, as on BDS 1.26.70, its middle head when it lands; blocks break with mob griefing,
// what is near is pushed but not hurt.
func (m *Mob) witherBlast(r *world.Region, pos mgl32.Vec3) {
	x := NewExplosion(pos, wither.BlastPower)
	x.DamageScale = wither.BlastDamage
	x.Source, x.Cause, x.Kind = m.entity, DamageEntityExplosion, ExplosionPlugin
	x.BreaksBlocks = m.s.MobGriefing()
	m.s.Explode(r, x)
}

// witherSound plays one of the wither's sounds at pos.
func (m *Mob) witherSound(name string, pos mgl32.Vec3) {
	m.entity.Send(soundEvent{name: name, pos: pos, extra: -1, entity: m.m.Type(), actor: m.entity.UniqueID()}.packet())
}

// tickWither is the wither's tick.
func (m *Mob) tickWither(r *world.Region) {
	if !m.isWither() || m.entity == nil || r == nil || m.gone {
		return
	}
	if m.wither == nil {
		m.wither = m.newWither()
		m.witherLoad()
	}
	w := m.wither
	w.Age++
	m.witherStep(r)
	if m.gone {
		return
	}
	m.bossBarTick(r, &w.bar, w.Age, wither.BarRange, packet.BossEventColourRebeccaPurple, m.m.HealthValue())
	if w.ShownChanged(m.m.Target()) {
		m.FlagsChanged(m.m)
	}
}

// witherStep is one tick of the boss.
func (m *Mob) witherStep(r *world.Region) {
	w := m.wither
	w.Cool()
	if d, ok := m.m.TakeDashEnd(); ok {
		w.Cooldown = d
	}
	if w.Stunned() {
		m.witherHold(false)
		m.witherHealAlone(r)
		return
	}
	if w.Dying > 0 {
		m.witherHold(true)
		m.witherDying(r)
		return
	}
	if m.m.Dead() {
		return
	}
	if w.Spawn > 0 {
		m.witherHold(true)
		m.witherCharging(r)
		return
	}
	w.Free()
	target := m.s.Actor(r, m.m.Target())
	m.witherAttack(r, target)
}

// witherHold keeps the wither where it was when the hold began ([wither.Boss.Hold]).
func (m *Mob) witherHold(height bool) {
	b := m.m.Body()
	at, v := m.wither.Hold(b.Pos, b.Vel, height)
	b.Vel = v
	if b.Pos != at {
		m.m.SetPos(at)
	}
}

// witherLoad reads a loaded wither's state from its save; without one it is past its
// charge-up and in the half its health says.
func (m *Mob) witherLoad() {
	w := m.wither
	if w.Load(m.saved, m.m.HealthValue()) {
		// Saved as it died: the death goes on from there.
		m.died = true
		m.m.SetHealth(0)
	}
	m.setAerial(w.Aerial)
	m.m.SetBaseSpeed(w.BaseSpeed())
}

// witherCharging is a tick of the charge-up: it holds still, fills its health and ends
// with a blast.
func (m *Mob) witherCharging(r *world.Region) {
	w := m.wither
	// It spins faster and faster, with its spawn sound each time it comes round.
	yaw, round := w.Spin(m.m.BodyYaw())
	m.m.SetRotation(yaw, 0)
	if round {
		m.witherSound(soundWitherSpawn, mglVec(m.m.Pos()))
	}
	if w.ChargedUp() {
		m.m.SetBaseSpeed(w.BaseSpeed())
		m.setAerial(true)
		m.witherBlast(r, mglVec(m.m.Eyes()))
		m.witherSound(soundWitherSpawn, mglVec(m.m.Pos()))
	}
	m.m.SetHealth(m.m.HealthValue() + wither.Fill(m.m.MaxHealth()))
}

// witherDying is a tick of its death: its armour flickers faster and faster, then it blows
// up and leaves its drops.
func (m *Mob) witherDying(r *world.Region) {
	w := m.wither
	over, flickers := w.DieTick()
	if over {
		m.witherBlast(r, mglVec(m.m.Eyes()))
		m.entity.Send(actorEvent(m.entity.RuntimeID(), packet.ActorEventDeath))
		m.dropsOfDeath(r, w.cause)
		m.postDeathEvent(r)
		m.dropExperience(r)
		m.remove(m.entity)
		return
	}
	if flickers {
		m.setAerial(!w.Aerial)
	}
}

// witherDied starts the wither's death in place of a mob's. False for any other mob.
func (m *Mob) witherDied(cause DamageCause) bool {
	w := m.wither
	if w == nil {
		return false
	}
	w.cause = cause
	w.Die()
	m.m.AskDash(false)
	m.witherSound(soundWitherDeath, m.witherCentre())
	return true
}

// witherFly sets how the wither rises and falls: up to its target, five blocks above it in
// its flying half, straight down once armoured until it lands; and the run of a charge.
func (m *Mob) witherFly(target behavior.Actor) {
	w, b := m.wither, m.m.Body()
	to := wither.Course{Target: target != nil, Dashing: m.m.Dashing(), Wanted: m.m.WantedPos().Y}
	if target != nil {
		to.Y = wither.TargetPos(target).Y
	}
	b.Vel = w.Fly(b.Vel, b.Pos.Y, to)
	// The body here is the wither's yaw, which viewers draw its body from: it barely moves
	// sideways, so nothing else turns it, and a yaw left where the charge-up spin stopped
	// would hold the head (kept within reach of the body) away from its target.
	_, yaw, head, _ := m.m.Rotation()
	if target == nil {
		m.m.SetHeadYaw(wither.Settle(yaw, head))
		return
	}
	d := mglVec(wither.TargetPos(target)).Sub(mglVec(b.Pos))
	yaw, head = wither.Face(yaw, head, bearing(float64(d[0]), float64(d[2])))
	m.m.SetHeadYaw(head)
	m.m.SetYaw(yaw)
	m.m.SetBodyYaw(yaw)
}

// witherPlayersNear reports a player in the wither's box grown by dist every way.
func (m *Mob) witherPlayersNear(r *world.Region, dist float32) bool {
	b := m.m.Box()
	for _, e := range r.AppendEntities(nil) {
		p, ok := e.Owner().(*Player)
		if !ok || p.entity == nil {
			continue
		}
		if wither.Near(b, vec(p.feet()), dist) {
			return true
		}
	}
	return false
}

// witherHurting is whether a hurt gets through to the wither: never falling or drowning,
// another wither's, anything but the void and /kill while it charges up, anything once it
// is dying, or any hurt of the projectile cause in its armoured half, with or without a projectile.
// A black skull that hits it stuns it, and each hurt it lets through brings the blue skull of a side
// head nearer.
func (m *Mob) witherHurting(cause DamageCause, by behavior.ID) bool {
	w := m.wither
	if w == nil {
		return true
	}
	if cause == DamageFall || cause == DamageDrowning || w.Dying > 0 {
		return false
	}
	r := m.entity.Region()
	if r != nil && cause != DamageSelfDestruct {
		if o, ok := m.s.entityByID(r, by).(*Mob); ok && o.isWither() {
			return false
		}
	}
	if w.Spawn > 0 && cause == DamageEntityAttack && r != nil {
		// A player's melee hit while it charges up throws that player back; other attackers
		// are not pushed. BDS passes the height difference where the z difference belongs;
		// that is kept.
		if a, ok := m.s.entityByID(r, by).(*Player); ok && a != nil {
			p, q := m.m.Pos(), a.entity.Position()
			m.Knockback(m.m, by, behavior.Knockback{Power: wither.Push, Height: wither.Push, HeightCap: wither.Push, Extra: wither.PushKeeps, DirX: p.X - q.X(), DirZ: p.Y - q.Y()})
		}
	}
	out := cause == DamageVoid || cause == DamageSelfDestruct
	if w.Spawn > 0 && !out {
		return false
	}
	if !w.Aerial && cause == causeProjectile {
		return false
	}
	if m.struckBy == entityname.WitherSkull {
		w.Stun()
	}
	w.Hurting()
	return true
}

// witherHurt is what a hurt that landed does to the wither: the blocks around it break a
// second later, its shots speed up with every sixth of its health lost (not on easy), at
// half health it turns armoured and comes down, and a target it cannot get at makes it
// dash or charge.
func (m *Mob) witherHurt(r *world.Region, dealt float32, by behavior.ID) {
	w := m.wither
	if w == nil || m.m.Dead() {
		return
	}
	if p, ok := m.s.entityByID(r, by).(*Player); ok && p != nil {
		m.m.AddDamage(by, int32(dealt))
	}
	if w.Hurt(m.m.HealthValue(), m.s.Difficulty() != DifficultyEasy) {
		m.setAerial(false)
		m.m.AskDash(false)
	}
	if a := m.s.Actor(r, by); a != nil && by == m.m.Target() && (!m.m.CanSee(a) || mglVec(a.Pos()).Sub(mglVec(m.m.Pos())).Len() > wither.Range) {
		w.Reach()
	}
}

// witherSend sends pk to p: at once when p is in r, the wither's region, else through p's
// own region at its next tick, as only that region may send to it.
func witherSend(r *world.Region, p *Player, pk packet.Packet) {
	e := p.entity
	if e == nil {
		return
	}
	if r != nil && e.Region() == r {
		e.SendTo(pk)
		return
	}
	p.Run(func(p *Player) {
		if p.entity != nil {
			p.entity.SendTo(pk)
		}
	})
}

// buildWither builds a wither if the skull placed at pos completes one ([wither.Parts]): the
// blocks go and the wither appears just above the bottom block's floor in a puff of particles.
// Nothing is built on peaceful.
func (s *Host) buildWither(r *world.Region, pos cube.Pos) {
	name := s.blockNames(r)
	if !wither.SkullBuilds(name(pos), pos[1], r.Dimension().Range()[0]) || s.Difficulty() == DifficultyPeaceful {
		return
	}
	parts, yaw, ok := wither.Parts(name, isSoulGround, pos)
	if !ok {
		return
	}
	o := s.buildPattern(r, parts[:], entityname.Wither, wither.BuildLift, yaw, definition.InitSpawned, "")
	if o == nil {
		return
	}
	feet, at := parts[len(parts)-1], o.entity.Position()
	s.awardNear(r, at, witherAwardReach, protocol.AchievementSpawnTheWither)
	for range wither.BuildPuffs {
		puff := at.Add(mgl32.Vec3{mobRand{}.Float32(), mobRand{}.Float32()*wither.PuffHeight - wither.PuffDrop, mobRand{}.Float32()})
		levelEvent(r, feet, puff, packet.LevelEventParticleGenericSpawn, wither.PuffSize)
	}
}

// witherRose leaves a wither rose where an actor that dealer killed died, as BDS's death of any
// actor: when the wither or one of its skulls dealt the killing hurt (not the wither effect), the
// rose grows in the block at the feet if that is air, the rose survives there and mob griefing is
// on; else it lies there as an item, still and at once to be picked up, whatever the mob loot rule
// says.
func (s *Host) witherRose(r *world.Region, at mgl32.Vec3, dealer string) {
	if r == nil || !wither.LeavesRose(dealer) {
		return
	}
	rose, ok := s.reg.Blocks.Block(blockname.WitherRose)
	if !ok {
		return
	}
	pos := floorBlock(at)
	if b, ok := r.Block(pos, 0); ok && b == s.reg.Blocks.Air() && s.farm != nil && s.farm.MayPlace(r, pos, rose) &&
		s.MobGriefing() && r.SetBlock(pos, 0, rose) {
		r.UpdateNeighbours(pos)
		return
	}
	s.spawnItemFor(r, s.freshStack(ItemStack{Name: blockname.WitherRose, Count: 1}), at, mgl32.Vec3{}, 0, 0)
}
