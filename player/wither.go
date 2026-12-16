package player

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"
)

// The wither. Its definition only gives it goals and a boss bar; the boss itself is BDS's
// own class, matched here: the charge-up after it appears, three heads that shoot skulls,
// the blocks it breaks after a hurt, the armoured half that lands with a blast and charges,
// and a death that takes ten seconds and ends in a blast.

const (

	// witherSpawnTicks is how long a new wither charges up, and witherDeathTicks how long
	// its death takes.
	witherSpawnTicks = 200
	witherDeathTicks = 200
	// witherBlast is the power of its blasts: charged up, landed and dead.
	witherBlast = 7
	// witherStun is how long it holds still after it lands.
	witherStun = 80
	// witherShotTicks is the time between the middle head's shots at first.
	witherShotTicks = 20
	// witherRange is how far its side heads look for players, witherRangeY up and down.
	witherRange, witherRangeY = 30, 8
	// witherChargeDamage is what its charge deals, witherWindup the ticks before a charge
	// and witherChargeTicks the ticks it lasts.
	witherChargeDamage = 15
	witherWindup       = 20
	witherChargeTicks  = 10
	// witherSpeed is the movement speed BDS gives the wither when its charge-up ends, over
	// the 0.25 of its entity file.
	witherSpeed = 0.6
	// witherFollowRange is the follow range BDS gives the wither in code (its entity file has
	// none, so the default 16 would drop every target past 16 blocks that its target goal,
	// with max_dist 70, picks).
	witherFollowRange = 70
	// witherBreakTicks is the time from a hurt to the blocks around it breaking.
	witherBreakTicks = 20
	// witherLonely is how far players have to be for it to heal.
	witherLonely = 50
	// witherIdleShots is how many idle looks a side head takes before the blue skull.
	witherIdleShots = 15
	// witherBarEvery is how often, in ticks, players who came in range and have no bar yet
	// are shown it (BDS 1.21.3: once a second).
	witherBarEvery = 20

	soundWitherSpawn = "spawn"
	soundWitherShoot = "shoot"
	soundWitherBreak = "break.block"
	soundWitherDeath = "death"
)

// witherBoss is a wither's own state.
type witherBoss struct {
	// barWhole is the health, rounded up to whole points, the bar's viewers were last told.
	barWhole int32
	// spawn is the charge-up left; dying the death left, cause what killed it and flick the
	// pace its armour flickers at as it dies.
	spawn, dying, flick int32
	cause               DamageCause
	// stun holds it still; cooldown is the pause after a charge or dash.
	stun, cooldown int32
	// interval is the time between the middle head's shots and shot the time to the next.
	interval, shot int32
	// volleyShots counts middle-head shots since its last blue skull.
	volleyShots int
	// alternateVolley selects the longer pause every second armoured volley.
	alternateVolley bool
	// next is the tick each side head acts again, idle its looks without a target and
	// heads their targets.
	next  [2]int64
	idle  [2]int32
	heads [2]behavior.ID
	// breaking counts down to the blocks around it breaking.
	breaking int32
	// reach, counting to 0, starts a dash or a charge at a target it cannot get at.
	reach int32
	// windup counts down to a charge, charge is the charge left and dir where it goes.
	windup, charge int32
	charging       bool
	dir            mgl32.Vec3
	// landing is set from the moment it turns armoured until it lands.
	landing bool
	// phases is how often it can still turn armoured; half is the health it does at, step
	// the health lost that speeds its shots up and mark the health that was last at.
	phases           int32
	half, step, mark float32
	// aerial is its first half: flying above its target.
	aerial bool
	// hold is where it stays while it charges up, is stunned or dies.
	hold *mgl32.Vec3
	// spin is how far it turns each tick as it charges up.
	spin float32
	// sent is the actor data last sent.
	sent [5]int64
	// viewers are the players shown its bar, until they leave its range.
	viewers map[*Player]struct{}
	age     int32
}

// isWither reports a wither.
func (m *Mob) isWither() bool { return m.m.Type() == entityname.Wither }

// newWither is the state of a wither with its health as it is.
func (m *Mob) newWither() *witherBoss {
	mx := m.m.MaxHealth()
	w := &witherBoss{
		interval: witherShotTicks, shot: witherShotTicks, flick: 15, phases: 1, spin: 10,
		half: float32(int(mx) / 2), step: float32(int(mx) / 6), mark: mx, aerial: true,
		heads: [2]behavior.ID{behavior.NoID, behavior.NoID},
	}
	// Its death is run here, so the mob's own never ends.
	m.m.SetDeathTicks(math.MaxInt32)
	m.m.SetFollowRange(witherFollowRange)
	return w
}

// witherSpawned starts a wither that just appeared: less health on easy and normal, one
// health that fills as it charges up, and no hurting it until then.
func (m *Mob) witherSpawned() {
	switch m.s.Difficulty() {
	case 1:
		m.m.SetMaxHealth(m.m.MaxHealth() * 0.5)
	case 2:
		m.m.SetMaxHealth(m.m.MaxHealth() * 0.75)
	}
	m.wither = m.newWither()
	m.wither.spawn = witherSpawnTicks
	m.m.SetHealth(1)
	// BDS sends movement 0 all through the charge-up, then 0.6 when it ends (recorded on
	// 1.26.70); the definition's 0.25 is never seen.
	m.m.SetBaseSpeed(0)
}

// witherData adds the wither's actor data.
func (m *Mob) witherData(md protocol.EntityMetadata) {
	w := m.wither
	if w == nil {
		return
	}
	d := w.data(m)
	md[protocol.EntityDataKeyInvulnerableTicks] = int32(d[0]) //nolint:gosec // a tick count
	md[protocol.EntityDataKeyTargetA] = d[1]
	md[protocol.EntityDataKeyTargetB] = d[2]
	md[protocol.EntityDataKeyTargetC] = d[3]
	md[protocol.EntityDataKeyAerialAttack] = int16(d[4]) //nolint:gosec // 0 or 1
	// Spawning frames: BDS shows 200 when it is summoned and 0 to who joins after the
	// charge-up, and never sends a change of it (recorded on 1.26.70). 200 to who joins in
	// the middle of the charge-up is a guess. FlagsChanged leaves the key out.
	md[protocol.EntityDataKeySpawningFrames] = int32(0)
	if w.spawn > 0 {
		md[protocol.EntityDataKeySpawningFrames] = int32(witherSpawnTicks)
	}
}

// data is the wither's actor data: the ticks it cannot be hurt, its heads' targets (-1 for
// none) and whether it is in its flying half.
func (w *witherBoss) data(m *Mob) [5]int64 {
	d := [5]int64{int64(max(w.spawn, w.dying)), int64(m.m.Target()), int64(w.heads[0]), int64(w.heads[1]), 0}
	if w.aerial {
		d[4] = 1
	}
	return d
}

// setAerial changes which half the wither shows.
func (m *Mob) setAerial(on bool) {
	m.wither.aerial = on
	m.m.SetFlag(behavior.FlagPowered, !on)
}

// witherCentre returns the middle of the wither's collision box.
func (m *Mob) witherCentre() mgl32.Vec3 {
	_, h := m.m.Size()
	return mglVec(m.m.Pos()).Add(mgl32.Vec3{0, h / 2, 0})
}

// witherHead returns the central head position for index zero or a side head for one or two.
func (m *Mob) witherHead(head int) mgl32.Vec3 {
	p := mglVec(m.m.Pos())
	if head <= 0 {
		return p.Add(mgl32.Vec3{0, 3, 0})
	}
	a := float64(m.m.BodyYaw()+float32(180*(head-1))) * math.Pi / 180
	return p.Add(mgl32.Vec3{float32(math.Cos(a)) * 1.3, 2.2, float32(math.Sin(a)) * 1.3})
}

// witherBlast blows up at pos with the wither as the source; blocks break with mob griefing.
func (m *Mob) witherBlast(r *world.Region, pos mgl32.Vec3) {
	x := NewExplosion(pos, witherBlast)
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
	if m.wither == nil && m.witherNew {
		m.witherNew = false
		m.witherSpawned()
	}
	if m.wither == nil {
		m.wither = m.newWither()
		m.witherLoad()
	}
	w := m.wither
	w.age++
	m.witherStep(r)
	if m.gone {
		return
	}
	m.witherBar(r)
	if d := w.data(m); d != w.sent {
		w.sent = d
		m.FlagsChanged(m.m)
	}
}

// witherStep is one tick of the boss.
func (m *Mob) witherStep(r *world.Region) {
	w := m.wither
	if w.cooldown > 0 {
		w.cooldown--
	}
	if d, ok := m.m.TakeDashEnd(); ok {
		w.cooldown = d
	}
	if w.stun > 0 {
		if w.stun--; w.stun > 0 {
			m.witherHold(false)
			return
		}
	}
	if w.dying > 0 {
		m.witherHold(true)
		m.witherDying(r)
		return
	}
	if m.m.Dead() {
		return
	}
	if w.spawn > 0 {
		m.witherHold(true)
		m.witherCharging(r)
		return
	}
	w.hold = nil
	target := m.s.Actor(r, m.m.Target())
	m.witherAttack(r, target)
}

// witherHold keeps the wither where it was when the hold began, as BDS skips its movement
// while it charges up, is stunned or dies; it still falls unless height is set.
func (m *Mob) witherHold(height bool) {
	w, b := m.wither, m.m.Body()
	if w.hold == nil {
		p := mglVec(b.Pos)
		w.hold = &p
	}
	at := *w.hold
	if !height {
		at[1] = b.Pos.Y
		w.hold[1] = at[1]
	}
	vy := b.Vel.Y
	b.Vel = behavior.Vec3{}
	if !height {
		b.Vel.Y = vy
	}
	if mglVec(b.Pos) != at {
		m.m.SetPos(vec(at))
	}
}

// The wither's save tags, BDS's.
const (
	witherTagSpawn    = "SpawningFrames"
	witherTagInvul    = "Invul"
	witherTagAerial   = "AirAttack"
	witherTagPhase    = "Phase"
	witherTagMark     = "lastHealthInterval"
	witherTagInterval = "firerate"
	witherTagDying    = "dyingFrames"
)

// witherSave writes the wither's state to its save.
func (m *Mob) witherSave(data map[string]any) {
	w := m.wither
	if w == nil {
		return
	}
	aerial := uint8(0)
	if w.aerial {
		aerial = 1
	}
	data[witherTagSpawn], data[witherTagInvul] = w.spawn, w.spawn
	data[witherTagAerial], data[witherTagPhase] = aerial, w.phases
	data[witherTagMark], data[witherTagInterval] = int32(w.mark), w.interval
	data[witherTagDying] = w.dying
}

// witherLoad reads a loaded wither's state from its save; without one it is past its
// charge-up and in the half its health says.
func (m *Mob) witherLoad() {
	w := m.wither
	defer func() {
		if w.spawn == 0 {
			// Its charge-up is over, so it has the speed that ends it.
			m.m.SetBaseSpeed(witherSpeed)
		} else {
			m.m.SetBaseSpeed(0)
		}
	}()
	num := func(k string) (int32, bool) {
		switch v := m.saved[k].(type) {
		case int32:
			return v, true
		case uint8:
			return int32(v), true
		}
		return 0, false
	}
	aerial, ok := num(witherTagAerial)
	if !ok {
		m.setAerial(m.m.HealthValue() > w.half)
		if !w.aerial {
			w.phases = 0
		}
		return
	}
	m.setAerial(aerial != 0)
	w.spawn, _ = num(witherTagSpawn)
	w.phases, _ = num(witherTagPhase)
	if v, ok := num(witherTagMark); ok && v > 0 {
		w.mark = float32(v)
	}
	if v, ok := num(witherTagInterval); ok && v > 0 {
		w.interval = v
	}
	if v, ok := num(witherTagDying); ok && v > 0 {
		// Saved as it died: the death goes on from there.
		w.dying, m.died = v, true
		m.m.SetHealth(0)
	}
}

// witherCharging is a tick of the charge-up: it holds still, fills its health and ends
// with a blast.
func (m *Mob) witherCharging(r *world.Region) {
	w := m.wither
	// It spins faster and faster, with its spawn sound each time it comes round.
	w.spin += 0.2
	was := m.m.BodyYaw()
	yaw := wrapDegrees(was - w.spin)
	m.m.SetRotation(yaw, 0)
	if was < 0 && yaw >= 0 {
		m.witherSound(soundWitherSpawn, mglVec(m.m.Pos()))
	}
	if w.spawn--; w.spawn == 0 {
		m.m.SetBaseSpeed(witherSpeed)
		m.setAerial(true)
		m.witherBlast(r, m.witherCentre())
		m.witherSound(soundWitherSpawn, mglVec(m.m.Pos()))
	}
	m.m.SetHealth(m.m.HealthValue() + float32(math.Ceil(float64(m.m.MaxHealth())*0.005)))
}

// witherDying is a tick of its death: its armour flickers faster and faster, then it blows
// up and leaves its drops.
func (m *Mob) witherDying(r *world.Region) {
	w := m.wither
	if w.dying--; w.dying == 0 {
		m.witherBlast(r, m.witherCentre())
		m.entity.Send(actorEvent(m.entity.RuntimeID(), packet.ActorEventDeath))
		m.dropsOfDeath(r, w.cause)
		m.postDeathEvent(r)
		m.dropExperience(r)
		m.remove(m.entity)
		return
	}
	if w.dying%w.flick == 0 {
		m.setAerial(!w.aerial)
		if w.flick > 1 {
			w.flick--
		}
	}
}

// witherDied starts the wither's death in place of a mob's. False for any other mob.
func (m *Mob) witherDied(cause DamageCause) bool {
	w := m.wither
	if w == nil {
		return false
	}
	w.dying, w.cause = witherDeathTicks, cause
	w.charging, w.stun, w.windup, w.charge = false, 0, 0, 0
	m.m.AskDash(false)
	m.witherSound(soundWitherDeath, m.witherCentre())
	return true
}

// witherTargetPos returns the actor coordinates used for flight and aim in BDS
// 1.26.70. A player stores its position at eye height and a mob at its feet.
func witherTargetPos(a behavior.Actor) mgl32.Vec3 {
	if a.IsPlayer() {
		return mglVec(a.Eyes())
	}
	return mglVec(a.Pos())
}

// witherFly sets how the wither rises and falls: up to its target, five blocks above it in
// its flying half, straight down once armoured until it lands; and the run of a charge.
func (m *Mob) witherFly(target behavior.Actor) {
	w, b := m.wither, m.m.Body()
	b.Vel.Y *= 0.6
	if target != nil {
		ty, y := witherTargetPos(target)[1], b.Pos.Y
		switch {
		case m.m.Dashing():
			// A dash flies straight to the height the move control aims at.
			b.Vel.Y = m.m.WantedPos().Y - y
		case (ty <= y || w.landing) && (!w.aerial || ty+5 <= y):
			if w.landing {
				b.Vel.Y--
			}
		default:
			v := max(b.Vel.Y, 0)
			b.Vel.Y = (0.5-v)*0.6 + v
		}
	}
	if w.charge > 0 {
		b.Vel.X, b.Vel.Z = w.dir[0]*2, w.dir[2]*2
		if w.charge--; w.charge == 0 {
			w.charging, w.dir, w.cooldown = false, mgl32.Vec3{}, witherChargeTicks*2
			b.Vel.X, b.Vel.Z = 0, 0
		}
	}
	// The body here is the wither's yaw, which viewers draw its body from: it barely moves
	// sideways, so nothing else turns it, and a yaw left where the charge-up spin stopped
	// would hold the head (kept within reach of the body) away from its target.
	_, yaw, head, _ := m.m.Rotation()
	head, yaw = wrapDegrees(head), wrapDegrees(yaw)
	if target == nil {
		m.m.SetHeadYaw(wrapDegrees(head + max(-45, min(45, wrapDegrees(yaw-head)))))
		return
	}
	d := witherTargetPos(target).Sub(mglVec(b.Pos))
	bearing := float32(math.Atan2(float64(d[2]), float64(d[0]))*180/math.Pi) - 90
	head = wrapDegrees(head + max(-10, min(10, wrapDegrees(bearing-head))))
	yaw = wrapDegrees(yaw + max(-45, min(45, wrapDegrees(head-yaw))))
	m.m.SetHeadYaw(head)
	m.m.SetYaw(yaw)
	m.m.SetBodyYaw(yaw)
}

// canShoot reports that nothing keeps the wither's heads from shooting.
func (m *Mob) witherCanShoot() bool {
	w := m.wither
	return w.reach == 0 && !m.m.WantsDash() && !w.charging && w.windup == 0 && w.cooldown <= 0
}

// witherAttack is the fighting part of the tick.
func (m *Mob) witherAttack(r *world.Region, target behavior.Actor) {
	w, b := m.wither, m.m.Body()
	hard := m.s.Difficulty() >= 2
	if (b.OnGround || m.m.InWater()) && w.landing {
		m.witherBlast(r, m.witherHead(0))
		w.landing, w.stun = false, witherStun
		if m.s.Difficulty() != 1 {
			for range 3 {
				if o, ok := m.s.newMob(entityname.WitherSkeleton, mglVec(b.Pos), 0, definition.InitSpawned, ""); ok && o.spawnAllowed(r, SpawnSummoned) {
					o.add(r.Dimension())
				}
			}
		}
	}
	if w.shot--; w.shot <= 0 {
		if target != nil && m.witherCanShoot() {
			m.witherShoot(0, witherTargetPos(target), w.nextVolleyShot())
		}
		w.shot = w.interval
	}
	tick := r.CurrentTick()
	for i := range w.heads {
		if tick < w.next[i] || !m.witherCanShoot() {
			continue
		}
		w.next[i] = tick + 10 + int64(mobRand{}.IntN(10))
		if hard {
			if w.idle[i]++; w.idle[i] > witherIdleShots+1 {
				w.idle[i] = 0
				if i == 0 {
					rnd := func(n float32) float32 { return (mobRand{}.Float32()*2 - 1) * n }
					m.witherShoot(1, mglVec(b.Pos).Add(mgl32.Vec3{rnd(10), rnd(5), rnd(10)}), true)
				}
			}
		}
		m.witherSideHead(r, i, tick, hard)
	}
	if w.breaking > 0 {
		if w.breaking--; w.breaking == 0 {
			m.witherBreak(r, 1, true)
		}
	}
	if w.reach > 0 {
		if w.reach--; w.reach == 0 {
			switch {
			case w.aerial:
				m.m.AskDash(true)
			default:
				w.windup = witherWindup
				if target != nil {
					if d := witherTargetPos(target).Sub(mglVec(b.Pos)); d.Len() > 1e-4 {
						w.dir = d.Normalize()
					}
				}
			}
		}
	}
	if w.charging {
		m.witherBreak(r, 2, false)
		m.witherRam(r)
	}
	if w.windup > 0 {
		if w.windup--; w.windup == 0 && target != nil {
			w.charge, w.charging = witherChargeTicks, true
		}
	}
	if w.age%20 == 0 && !m.witherPlayersNear(r, witherLonely) {
		m.m.SetHealth(m.m.HealthValue() + 1)
	}
}

// nextVolleyShot advances the middle head after it has acquired a shot. BDS
// 1.26.70 ends each four-shot volley with a blue skull and schedules its maneuver.
func (w *witherBoss) nextVolleyShot() bool {
	w.volleyShots++
	if w.volleyShots < 4 {
		return false
	}
	w.volleyShots = 0
	w.reach = 40
	if !w.aerial {
		w.alternateVolley = !w.alternateVolley
		if !w.alternateVolley {
			w.reach = 0
			w.cooldown = 60
		}
	}
	return true
}

// witherSideHead is a side head's turn: without a target it picks a player in range that
// the middle head is not after; with one it shoots at it (not on easy) as long as it is
// alive, in range and in sight.
func (m *Mob) witherSideHead(r *world.Region, i int, tick int64, hard bool) {
	w := m.wither
	if w.heads[i] == behavior.NoID {
		var near []*Player
		pos := mglVec(m.m.Pos())
		for _, e := range r.AppendEntities(nil) {
			p, ok := e.Owner().(*Player)
			if !ok || p.entity == nil || p.dead() {
				continue
			}
			d := p.feet().Sub(pos)
			if abs32(d[0]) <= witherRange && abs32(d[2]) <= witherRange && abs32(d[1]) <= witherRangeY {
				near = append(near, p)
			}
		}
		for range min(len(near), 10) {
			p := near[mobRand{}.IntN(len(near))]
			if id := behavior.ID(p.entity.UniqueID()); !p.invulnerable() && id != m.m.Target() {
				w.heads[i] = id
				break
			}
		}
		return
	}
	a := m.s.Actor(r, w.heads[i])
	p, _ := m.s.entityByID(r, w.heads[i]).(*Player)
	if a == nil || !a.Alive() || p != nil && p.invulnerable() || mglVec(a.Pos()).Sub(mglVec(m.m.Pos())).Len() > witherRange || !m.m.CanSee(a) {
		w.heads[i] = behavior.NoID
		return
	}
	if hard {
		m.witherShoot(i+1, witherTargetPos(a), false)
		w.next[i] = tick + 40 + int64(mobRand{}.IntN(20))
		w.idle[i] = 0
	}
}

// witherShoot fires a skull from a head at a point; the blue one flies slower and breaks
// more.
func (m *Mob) witherShoot(head int, at mgl32.Vec3, blue bool) {
	def := entityname.WitherSkull
	if blue {
		def = entityname.WitherSkullDangerous
	}
	spec, ok := m.s.ProjectileSpec(def)
	if !ok {
		return
	}
	from := m.witherHead(head)
	from[1] = m.m.Eyes().Y + spec.Offset[1]
	at[1] -= 0.5
	dir := at.Sub(from)
	flat := float32(math.Hypot(float64(dir[0]), float64(dir[2])))
	if flat < 1e-7 {
		return
	}
	from[0] += dir[0] / flat
	from[2] += dir[2] / flat
	m.witherSound(soundWitherShoot, mglVec(m.m.Pos()))
	skull := m.s.newProjectile(spec, from, dir, spec.Power, nil)
	skull.shooter = m
	skull.launch(m.entity.Region())
}

// witherBreak breaks the blocks in the wither's box grown by grow, with their drops, when
// mob griefing is on. Some blocks never break, and obsidian only when it is set.
func (m *Mob) witherBreak(r *world.Region, grow int, obsidian bool) {
	if !m.s.MobGriefing() {
		return
	}
	b := m.m.Box()
	// BDS takes the box's cells rounded toward zero, not down.
	fl := func(f float32) int { return int(f) }
	blocks, air, broke := m.s.reg.Blocks, m.s.reg.Blocks.Air(), false
	for x := fl(b.Min.X) - grow; x <= fl(b.Max.X)+grow; x++ {
		for z := fl(b.Min.Z) - grow; z <= fl(b.Max.Z)+grow; z++ {
			for y := fl(b.Min.Y) - grow; y <= fl(b.Max.Y)+grow; y++ {
				at := cube.Pos{x, y, z}
				id, ok := r.Block(at, 0)
				if !ok || id == air || !witherBreaks(blocks.Name(id), obsidian) {
					continue
				}
				m.s.MobDestroyBlock(r, behavior.Pos{X: int32(x), Y: int32(y), Z: int32(z)}, m.m)
				broke = true
			}
		}
	}
	if broke {
		m.witherSound(soundWitherBreak, m.witherCentre())
	}
}

// witherProof are the blocks a wither never breaks, BDS's fixed list. Liquids are not on it:
// its break removes water and lava like any block.
var witherProof = map[string]struct{}{
	blockname.Bedrock: {}, blockname.EndPortal: {}, blockname.EndPortalFrame: {},
	blockname.CommandBlock: {}, blockname.RepeatingCommandBlock: {}, blockname.ChainCommandBlock: {},
	blockname.Barrier: {}, blockname.InvisibleBedrock: {}, blockname.BorderBlock: {},
	blockname.Allow: {}, blockname.Deny: {}, blockname.Chalkboard: {}, blockname.Camera: {},
	blockname.StructureBlock: {}, blockname.StructureVoid: {}, blockname.ReinforcedDeepslate: {},
}

// witherSpares reports a block a wither skull's blast never breaks: the same list, with
// obsidian allowed.
func witherSpares(name string) bool {
	_, ok := witherProof[name]
	return ok
}

// witherBreaks reports whether a wither breaks the block; obsidian only when it is set.
func witherBreaks(name string, obsidian bool) bool {
	if _, ok := witherProof[name]; ok {
		return false
	}
	return obsidian || name != blockname.Obsidian
}

// witherRam hurts every other mob and player in the charging wither's way.
func (m *Mob) witherRam(r *world.Region) {
	b := m.m.Box()
	lo := mgl32.Vec3{b.Min.X - 1, b.Min.Y - 4, b.Min.Z - 1}
	hi := mgl32.Vec3{b.Max.X + 1, b.Max.Y + 4, b.Max.Z + 1}
	in := func(p mgl32.Vec3) bool {
		return p[0] >= lo[0] && p[0] <= hi[0] && p[1] >= lo[1]-2 && p[1] <= hi[1] && p[2] >= lo[2] && p[2] <= hi[2]
	}
	for _, e := range r.AppendEntitiesIn(nil, lo[0], lo[2], hi[0], hi[2]) {
		switch o := e.Owner().(type) {
		case *Mob:
			if o != m && o.entity != nil && !o.Dead() && o.stand == nil && in(mglVec(o.m.Pos())) {
				m.hitMob(r, o, witherChargeDamage, true)
			}
		case *Player:
			if o.entity != nil && !o.dead() && in(o.feet()) {
				m.hitPlayer(r, o, witherChargeDamage, true)
			}
		}
	}
}

// witherPlayersNear reports a player in the wither's box grown by dist every way.
func (m *Mob) witherPlayersNear(r *world.Region, dist float32) bool {
	b := m.m.Box()
	for _, e := range r.AppendEntities(nil) {
		p, ok := e.Owner().(*Player)
		if !ok || p.entity == nil {
			continue
		}
		f := p.feet()
		if f[0] >= b.Min.X-dist && f[0] <= b.Max.X+dist && f[1] >= b.Min.Y-dist && f[1] <= b.Max.Y+dist && f[2] >= b.Min.Z-dist && f[2] <= b.Max.Z+dist {
			return true
		}
	}
	return false
}

// witherHurting is whether a hurt gets through to the wither: never falling or drowning,
// another wither's, anything but the void and /kill while it charges up, anything once it
// is dying, or an arrow or trident in its armoured half. A black skull that hits it stuns it.
func (m *Mob) witherHurting(cause DamageCause, by behavior.ID) bool {
	w := m.wither
	if w == nil {
		return true
	}
	if cause == DamageFall || cause == DamageDrowning || w.dying > 0 {
		return false
	}
	r := m.entity.Region()
	if r != nil && cause != DamageSelfDestruct {
		if o, ok := m.s.entityByID(r, by).(*Mob); ok && o.isWither() {
			return false
		}
	}
	if w.spawn > 0 && cause == DamageEntityAttack && r != nil {
		// A melee hit while it charges up throws the attacker back. BDS passes the height
		// difference where the z difference belongs; that is kept.
		if a := m.s.Actor(r, by); a != nil {
			p, q := m.m.Pos(), a.Pos()
			m.Knockback(m.m, by, behavior.Knockback{Power: witherPush, Height: witherPush, HeightCap: witherPush, Extra: 0.5, DirX: p.X - q.X, DirZ: p.Y - q.Y})
		}
	}
	out := cause == DamageVoid || cause == DamageSelfDestruct
	if w.spawn > 0 && !out {
		return false
	}
	if !w.aerial && cause == causeProjectile && (m.struckBy == nameArrow || m.struckBy == entityname.ThrownTrident) {
		return false
	}
	if m.struckBy == entityname.WitherSkull {
		w.stun = witherStun
	}
	return true
}

// witherPush is the strength of the push a charging-up wither gives its attacker: the
// usual knockback's, assumed.
const witherPush = 0.4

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
	if w.breaking <= 0 {
		w.breaking = witherBreakTicks
	}
	h := m.m.HealthValue()
	if m.s.Difficulty() != 1 && h < w.mark-w.step {
		w.mark -= w.step
		w.interval = max(w.interval/2, 1)
	}
	if h <= w.half && w.phases > 0 {
		w.phases--
		m.setAerial(false)
		w.landing, w.interval = true, witherShotTicks
		m.m.AskDash(false)
	}
	if by != behavior.NoID && by == m.m.Target() {
		if a := m.s.Actor(r, by); a != nil && (!m.m.CanSee(a) || mglVec(a.Pos()).Sub(mglVec(m.m.Pos())).Len() > witherRange) {
			w.reach = 1
		}
	}
}

// witherBar keeps the wither's boss bar on the clients in its hud range, as BDS 1.21.3 does
// (read from its boss code; the 1.26.70 copy is unnamed and not checked): a player who comes
// in range is shown the bar once, at the next round of witherBarEvery ticks; the bar is taken
// from one who leaves the range or the dimension on the tick it happens; and the health goes
// to everyone with the bar on each tick its whole points change. An earlier capture showed
// the bar sent again every second: the capture client never answered it, so BDS kept
// offering it. A real client answers and is not sent it again.
func (m *Mob) witherBar(r *world.Region) {
	w := m.wither
	uid, pos := m.entity.UniqueID(), mglVec(m.m.Pos())
	health := m.m.HealthValue() / max(m.m.MaxHealth(), 1)
	for p := range w.viewers {
		// One in another region is out of range: regions keep further apart than the bar
		// reaches, and its position and sight belong to its own region's tick.
		if p.entity == nil || p.entity.Region() != r || p.feet().Sub(pos).Len() >= witherBarRange || !p.entity.Sees(m.entity) {
			witherSend(r, p, &packet.BossEvent{BossEntityUniqueID: uid, EventType: packet.BossEventHide})
			delete(w.viewers, p)
		}
	}
	if whole := int32(math.Ceil(float64(m.m.HealthValue()))); whole != w.barWhole {
		w.barWhole = whole
		for p := range w.viewers {
			p.entity.SendTo(&packet.BossEvent{BossEntityUniqueID: uid, EventType: packet.BossEventHealthPercentage, HealthPercentage: health})
		}
	}
	if w.age%witherBarEvery != witherBarFirst {
		return
	}
	var show *packet.BossEvent
	for _, e := range r.AppendEntities(nil) {
		p, ok := e.Owner().(*Player)
		// Only to who has been shown the wither: a bar that reaches the client before the
		// wither is never moved as its health changes.
		if !ok || p.entity == nil || p.feet().Sub(pos).Len() >= witherBarRange || !p.entity.Sees(m.entity) {
			continue
		}
		if _, ok := w.viewers[p]; ok {
			continue
		}
		if show == nil {
			show = &packet.BossEvent{
				BossEntityUniqueID: uid, EventType: packet.BossEventShow, BossBarTitle: strings.TrimPrefix(m.displayName(), "%"),
				HealthPercentage: health, Colour: packet.BossEventColourRebeccaPurple,
			}
		}
		if w.viewers == nil {
			w.viewers = make(map[*Player]struct{})
		}
		w.viewers[p] = struct{}{}
		p.entity.SendTo(show)
	}
}

// witherBarFirst is the tick of its life, counted from 1, on which the wither first shows its
// bar, and from then on every witherBarEvery ticks. BDS 1.26.70 sends the first bar on the
// third tick, after the AddActor (recorded): a bar sent on the first tick reached the client
// before the wither itself, and the client never moved it as the wither healed.
const witherBarFirst = 3

// witherBarRange is the wither's hud_range.
const witherBarRange = 55

// witherGone takes the boss bar from everyone as the wither leaves.
func (m *Mob) witherGone() {
	if m.wither == nil || m.entity == nil {
		return
	}
	r := m.entity.Region()
	for p := range m.wither.viewers {
		witherSend(r, p, &packet.BossEvent{BossEntityUniqueID: m.entity.UniqueID(), EventType: packet.BossEventHide})
	}
	m.wither.viewers = nil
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

// Building a wither, matching BDS: a wither skeleton skull placed completes the pattern
//
//	^^^
//	###
//	~#~
//
// with ^ the skulls, # soul sand or soul soil and ~ air, standing or lying any way round.
// The blocks go, the wither appears just above the bottom block's floor in a puff of
// particles, turned a quarter when its arms run north to south. Nothing is built on
// peaceful.
const (
	// witherBuildLift is how far above the bottom block's floor it appears and
	// witherBuildPuffs how many particles show it.
	witherBuildLift  = 0.05
	witherBuildPuffs = 120
)

// buildWither builds a wither if the skull placed at pos completes one.
func (s *Host) buildWither(r *world.Region, pos cube.Pos) {
	name := func(p cube.Pos) string {
		b, ok := r.Block(p, 0)
		if !ok {
			return ""
		}
		return s.reg.Blocks.Name(b)
	}
	if name(pos) != blockname.WitherSkeletonSkull || s.Difficulty() == 0 {
		return
	}
	soul := func(p cube.Pos) bool { n := name(p); return n == blockname.SoulSand || n == blockname.SoulSoil }
	air := s.reg.Blocks.Name(s.reg.Blocks.Air())
	faces := [6]cube.Face{cube.FaceUp, cube.FaceDown, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast}
	for _, up := range faces {
		down := up.Opposite()
		for _, arm := range [3]cube.Face{cube.FaceEast, cube.FaceSouth, cube.FaceUp} {
			if arm == up || arm == down {
				continue
			}
			// The skull placed may be any of the three.
			for _, mid := range [3]cube.Pos{pos, pos.Side(arm), pos.Side(arm.Opposite())} {
				a, b := mid.Side(arm), mid.Side(arm.Opposite())
				if name(mid) != blockname.WitherSkeletonSkull || name(a) != blockname.WitherSkeletonSkull || name(b) != blockname.WitherSkeletonSkull {
					continue
				}
				body := mid.Side(down)
				feet := body.Side(down)
				la, lb := body.Side(arm), body.Side(arm.Opposite())
				if !soul(body) || !soul(feet) || !soul(la) || !soul(lb) || name(feet.Side(arm)) != air || name(feet.Side(arm.Opposite())) != air {
					continue
				}
				yaw := float32(0)
				if arm == cube.FaceSouth {
					yaw = 90
				}
				at := mgl32.Vec3{float32(feet[0]) + 0.5, float32(feet[1]) + witherBuildLift, float32(feet[2]) + 0.5}
				o, ok := s.newMob(entityname.Wither, at, yaw, definition.InitSpawned, "")
				if !ok || !o.spawnAllowed(r, SpawnBuilt) {
					return
				}
				for _, p := range [7]cube.Pos{mid, a, b, body, la, lb, feet} {
					s.breakForGolem(r, p)
				}
				o.add(r.Dimension())
				for range witherBuildPuffs {
					puff := at.Add(mgl32.Vec3{mobRand{}.Float32(), mobRand{}.Float32()*3.9 - 2, mobRand{}.Float32()})
					levelEvent(r, feet, puff, packet.LevelEventParticleGenericSpawn, 15)
				}
				return
			}
		}
	}
}
