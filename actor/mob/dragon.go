package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/mob/dragon"
	"github.com/helix-bedrock/helix/world"
)

// The ender dragon's own half, as BDS 1.26.70 runs it: its flight toward the goals' fly target, its
// head and wings hitting what they touch, the blocks it flies through, the end crystals that heal it
// and the damage it takes. The numbers and rules of all of it are in the package dragon below.
// Its goals live in the entity library (behavior.Dragon*); they reach this half through the
// dragon view below.

// dragonBreakEvent is the level event played where it broke blocks, dragonBreakPuff the number of
// its particle. The blocks themselves go without a sound, particles or drops.
const (
	dragonBreakEvent = packet.LevelEventParticleGenericSpawn
	dragonBreakPuff  = 65
)

// Crystal is an end crystal as the dragon sees it.
type Crystal = dragon.Crystal

// DragonHooks is what an engine that runs the ender dragon implements on its Hooks.
type DragonHooks interface {
	// EndCrystals appends the end crystals in r whose boxes touch b. It only reads: it runs
	// while mobs think.
	EndCrystals(r *world.Region, dst []Crystal, b behavior.Box) []Crystal
	// SpawnDragonBreath leaves the dragon's breath cloud at p. Runs: Apply.
	SpawnDragonBreath(m *Mob, p behavior.Vec3, radius float32, duration int32)
}

// dragonState is an ender dragon's own state.
type dragonState struct {
	// target is the point it flies to; zero is none.
	target behavior.Vec3
	// flames is how many times it breathed fire since it last landed.
	flames int32
	// flight is how it flies there, voice when it flaps and growls.
	flight dragon.Flight
	voice  dragon.Voice
	// graph is its node graph.
	graph dragon.Graph
	// heal is the end crystal healing it, healAt where it stands.
	heal   behavior.ID
	healAt behavior.Vec3
	// sitDamage is the damage taken while it sat, over every sit since it last took off for it.
	sitDamage float32
	// past is the yaw and height of its last ticks, which its parts trail along.
	past dragon.History
	// struck is the part the next hurt lands on, its body unless a projectile says otherwise.
	struck dragon.Part
	// dying is set once its death started.
	dying bool
	// crystalBuf is scratch for the crystal searches.
	crystalBuf []Crystal
	// hitBuf is scratch for the hit searches.
	hitBuf []behavior.Actor
}

// isDragon reports an ender dragon.
func (m *Mob) isDragon() bool { return m.drag != nil }

// dragonInit gives an ender dragon its state.
func (m *Mob) dragonInit() {
	if m.drag != nil {
		return
	}
	m.drag = &dragonState{flight: dragon.NewFlight(), voice: dragon.NewVoice(), heal: behavior.NoID, struck: dragon.PartBody, past: dragon.NewHistory()}
}

// DragonDying reports an ender dragon whose death has started: it keeps 1 health while it
// flies to the podium and rises, and its boss bar shows none.
func (m *Mob) DragonDying() bool { return m.drag != nil && m.drag.dying }

// DragonPodiumDeath reports an ender dragon killed in a fight that reached the podium and
// dies there, not one that /kill took to 0 health on the spot.
func (m *Mob) DragonPodiumDeath() bool {
	return m.DragonDying() && m.Dead() && m.lastCause != CauseSelfDestruct
}

// DeathTime is how many ticks the mob has been dead: 0 while alive. The dragon's death runs
// until [dragon.DeathTicks].
func (m *Mob) DeathTime() int32 { return m.deathTime }

// goalSelf is the mob as its goals see it: an ender dragon's goals need its dragon view.
func (m *Mob) goalSelf() behavior.Mob {
	if m.isDragon() {
		return dragonView{m}
	}
	return m
}

// dragonView is an ender dragon as its goals see it (behavior.Dragon).
type dragonView struct{ *Mob }

var _ behavior.Dragon = dragonView{}

// FlyTarget implements behavior.Dragon.
func (d dragonView) FlyTarget() behavior.Vec3 { return d.drag.target }

// SetFlyTarget implements behavior.Dragon.
func (d dragonView) SetFlyTarget(p behavior.Vec3) { d.drag.target = p }

// CrystalsAlive implements behavior.Dragon.
func (d dragonView) CrystalsAlive() int32 { return dragon.CrystalsKnown }

// FlameCount implements behavior.Dragon.
func (d dragonView) FlameCount() int32 { return d.drag.flames }

// SetFlameCount implements behavior.Dragon.
func (d dragonView) SetFlameCount(n int32) { d.drag.flames = n }

// SetSitting implements behavior.Dragon: it sets the sitting flag and stops the dragon.
func (d dragonView) SetSitting(on bool) {
	d.SetFlag(behavior.FlagSitting, on)
	d.body.Vel = behavior.Vec3{}
}

// Nodes implements behavior.Dragon.
func (d dragonView) Nodes() []behavior.Pos {
	d.drag.graph.Build(dragonGround{&d.v})
	return d.drag.graph.Nodes[:]
}

// ClosestNode implements behavior.Dragon.
func (d dragonView) ClosestNode() int {
	p := d.body.Pos
	return d.closestNode(floor32(p.X), floor32(p.Y), floor32(p.Z))
}

// DragonPath implements behavior.Dragon.
func (d dragonView) DragonPath(dst []behavior.Pos, from, to int, final behavior.Pos, hasFinal bool) []behavior.Pos {
	return d.dragonPath(dst, from, to, final, hasFinal)
}

// SetAirSpeed implements behavior.Dragon.
func (d dragonView) SetAirSpeed(v float32) { d.body.AirSpeed = v }

// SetTurnSpeed implements behavior.Dragon.
func (d dragonView) SetTurnSpeed(v float32) { d.drag.flight.TurnSpeed = v }

// HeadLook implements behavior.Dragon.
func (d dragonView) HeadLook(float32) behavior.Vec3 {
	return dragon.Look(d.yaw, d.pitch, d.Flag(behavior.FlagSitting))
}

// HeadBox implements behavior.Dragon.
func (d dragonView) HeadBox() behavior.Box { p := d.dragonPose(); return p.Head() }

// YawSpeed implements behavior.Dragon.
func (d dragonView) YawSpeed() float32 { return d.drag.flight.YawSpeed }

// SetYawSpeed implements behavior.Dragon.
func (d dragonView) SetYawSpeed(v float32) { d.drag.flight.YawSpeed = v }

// StartLanding implements behavior.Dragon.
func (d dragonView) StartLanding() { d.fire(componentname.OnStartLanding, nil) }

// StartTakeoff implements behavior.Dragon.
func (d dragonView) StartTakeoff() { d.fire(componentname.OnStartTakeoff, nil) }

// Health implements behavior.Dragon: the exact health.
func (d dragonView) Health() float32 { return d.hp.Value() }

// ShootFireball implements behavior.Dragon: its shooter's projectile at t.
func (d dragonView) ShootFireball(t behavior.Actor) {
	if t == nil || d.states == nil || d.states.Shooter == nil {
		return
	}
	cfg := d.states.Shooter
	var rnd behavior.Random
	if d.v.rnd != nil {
		rnd = d.v.rnd
	}
	def, aux, _ := cfg.Pick(&d.stateEnv, t, rnd)
	if def == "" {
		return
	}
	d.do(op{kind: opShoot, id: t.ID(), name: def, n: aux, amount: cfg.Power, other: behavior.ID(cfg.Sound)})
}

// SpawnBreath implements behavior.Dragon: the cloud spawns at Apply.
func (d dragonView) SpawnBreath(p behavior.Vec3, radius float32, duration int32, _ string) {
	d.do(op{kind: opDragonBreath, at: p, amount: radius, n: duration})
}

// Particle implements behavior.Dragon. BDS's server sends nothing for the particles of the
// flight to the podium, so neither does Helix.
func (dragonView) Particle(int32, behavior.Vec3) {}

// dragonGround is the world as the dragon's node graph reads it.
type dragonGround struct{ *view }

// ColumnLoaded reports whether the chunk that holds the column x, z is loaded.
func (g dragonGround) ColumnLoaded(x, z int32) bool { return g.loaded(path.Pos{X: x, Z: z}) }

// AboveTopSolid is the height above the highest solid block of a column.
func (g dragonGround) AboveTopSolid(x, z int32) int32 { return goalWorld(g).AboveTopSolid(x, z) }

// SeaLevel is the height of the sea.
func (g dragonGround) SeaLevel() int32 { return goalWorld(g).SeaLevel() }

// closestNode is the node of its graph nearest (x, y, z), node 0 when none is near.
func (m *Mob) closestNode(x, y, z int32) int {
	m.drag.graph.Build(dragonGround{&m.v})
	return m.drag.graph.Closest(x, y, z, dragon.CrystalsKnown)
}

// dragonPath is the path over its graph from node from to node to, see [dragon.Graph.Path].
func (m *Mob) dragonPath(dst []behavior.Pos, from, to int, final behavior.Pos, hasFinal bool) []behavior.Pos {
	m.drag.graph.Build(dragonGround{&m.v})
	return m.drag.graph.Path(dst, from, to, final, hasFinal, dragon.CrystalsKnown)
}

// dragonPose is how the dragon is held now, for the boxes of its parts.
func (m *Mob) dragonPose() dragon.Pose {
	return dragon.Pose{
		Pos: m.body.Pos, Height: m.body.Height, Yaw: m.yaw, YawSpeed: m.drag.flight.YawSpeed,
		Sitting: m.Flag(behavior.FlagSitting), Past: &m.drag.past,
	}
}

// dragonStep is the dragon's own part of the tick, after the physics every mob runs carried it
// on with the speed its last flight step left: its crystals, its flight toward the fly target
// and its hits. So it moves twice a tick, and the friction of the air slows it in between.
func (m *Mob) dragonStep() {
	d := m.drag
	if d == nil {
		return
	}
	d.past.Record(m.yaw, m.body.Pos.Y)
	m.dragonCrystals()
	if d.target != (behavior.Vec3{}) {
		m.dragonFly()
	}
	m.body.Box = boxAt(m.body.Pos, m.body.Width, m.body.Height)
	pose := m.dragonPose()
	if !pose.Sitting {
		if m.hurtTime == 0 {
			m.dragonHits(dragon.WingReach(pose.Wing(1)), dragon.WingDamage)
			m.dragonHits(dragon.WingReach(pose.Wing(-1)), dragon.WingDamage)
		}
		m.dragonHits(dragon.BiteReach(pose.Head()), dragon.HeadDamage)
		m.dragonHits(dragon.BiteReach(pose.Neck()), dragon.HeadDamage)
	}
	// Blocks break while perched too, so the torches on the exit portal pillar go.
	d.flight.InWall = m.dragonWalls()
}

// dragonSounds plays its flap and growl, then moves the wing beat on by last tick's move.
func (m *Mob) dragonSounds() {
	d := m.drag
	if d == nil {
		return
	}
	sitting := m.Flag(behavior.FlagSitting)
	var rnd behavior.Random
	if m.v.rnd != nil {
		rnd = m.v.rnd
	}
	flaps, growls := d.voice.Sounds(sitting, m.flags.Has(behavior.FlagSilent), rnd)
	if flaps {
		m.PlaySoundAt(SoundFlap, m.AttachPos(attachBody))
	}
	if growls {
		m.PlaySoundAt(SoundMad, m.AttachPos(attachHead))
	}
	d.voice.Beat(m.body.PrevPos, m.body.Pos, sitting, d.flight.InWall)
}

// dragonFly moves the dragon one tick toward its fly target.
func (m *Mob) dragonFly() {
	b := &m.body
	f := dragon.Body{Pos: b.Pos, Vel: b.Vel, Yaw: m.yaw}
	m.drag.flight.Fly(&f, m.drag.target, b.AirSpeed)
	b.Pos, b.Vel = f.Pos, f.Vel
	m.yaw, m.bodyYaw, m.headYaw = f.Yaw, f.Yaw, f.Yaw
}

// dragonCrystals heals the dragon from the crystal it
// is bound to and finds a new one now and then. BDS does it no harm when its crystal is
// destroyed.
func (m *Mob) dragonCrystals() {
	h, ok := m.hooks.(DragonHooks)
	if !ok || m.v.r == nil {
		return
	}
	d := m.drag
	if d.heal != behavior.NoID {
		d.crystalBuf = h.EndCrystals(m.v.r, d.crystalBuf[:0], dragon.CrystalBox(d.healAt))
		alive := false
		for _, c := range d.crystalBuf {
			alive = alive || c.ID == d.heal
		}
		if !alive {
			d.heal = behavior.NoID
		} else if m.ticks%dragon.HealEvery == 0 && m.hp.Value() < m.hp.Max() {
			m.hp.SetValue(min(m.hp.Value()+1, m.hp.Max()))
		}
	}
	if m.v.rnd == nil || m.v.rnd.NextInt(dragon.CrystalChance) != 0 {
		return
	}
	d.crystalBuf = h.EndCrystals(m.v.r, d.crystalBuf[:0], dragon.SearchBox(m.body.Box))
	d.heal = behavior.NoID
	if c, ok := dragon.Nearest(d.crystalBuf, m.body.Pos); ok {
		d.heal, d.healAt = c.ID, c.Pos
	}
}

// touchable reports what the dragon's wings and head hurt, as in BDS: a player who is not in
// creative or spectator mode. Mobs, other dragons too, are left alone.
func touchable(a behavior.Actor) bool { return a.IsPlayer() && a.Alive() && !a.Invulnerable() }

// dragonHits hurts the players in b, which one of its parts reaches. They are knocked back as by
// any attack; BDS adds no push of the wings' own for a player.
func (m *Mob) dragonHits(b behavior.Box, damage float32) {
	d := m.drag
	d.hitBuf = m.rt.Env.Entities(m.v.r, d.hitBuf[:0], m.id, b)
	for _, a := range d.hitBuf {
		if touchable(a) {
			m.do(op{kind: opHurtOther, id: a.ID(), other: m.id, n: CauseEntityAttack, amount: damage})
		}
	}
}

// dragonWalls breaks the blocks the head, neck and body are in, in that order, and reports
// whether one of them is in a block it could not break. The first part that hits such a
// block stops the check, so the parts after it break nothing that tick.
func (m *Mob) dragonWalls() bool {
	wall := false
	pose := m.dragonPose()
	for _, b := range [...]behavior.Box{
		pose.Head(),
		pose.Neck(),
		pose.Body(),
	} {
		hit, broke := m.dragonBreak(b)
		wall = wall || hit
		if broke && m.v.rnd != nil {
			r := m.v.rnd
			at := behavior.Vec3{
				X: b.Min.X + r.NextFloat()*(b.Max.X-b.Min.X),
				Y: b.Min.Y + r.NextFloat()*(b.Max.Y-b.Min.Y),
				Z: b.Min.Z + r.NextFloat()*(b.Max.Z-b.Min.Z),
			}
			m.LevelEventData(dragonBreakEvent, at, dragonBreakPuff)
		}
		if wall {
			break
		}
	}
	return wall
}

// DragonParts is how many part boxes an ender dragon has, [dragon.PartCount].
const DragonParts = dragon.PartCount

// DragonPartBoxes writes an ender dragon's part boxes into dst, in the order head, neck,
// body, the three tail parts and the two wings, and reports false for any other mob.
func (m *Mob) DragonPartBoxes(dst *[DragonParts]behavior.Box) bool {
	if m.drag == nil || !m.drag.past.Started() {
		return false
	}
	pose := m.dragonPose()
	pose.Boxes(dst)
	return true
}

// DragonLostCrystal tells an ender dragon that the player blamed, NoID for none, broke a crystal of its
// fight. The one it heals from hurts its head, by hurt. In flight it turns on the player and flies on.
func (m *Mob) DragonLostCrystal(crystal, blamed behavior.ID, hurt func()) {
	if m.drag.heal == crystal {
		m.drag.heal = behavior.NoID
		m.DragonStruck(dragon.PartHead, hurt)
	}
	if blamed != behavior.NoID && !m.Flag(behavior.FlagSitting) {
		m.SetTarget(blamed)
		m.fire(componentname.OnStartTakeoff, nil)
	}
}

// DragonStruck runs hurt, a hurt by what hit one part of an ender dragon. Every other hurt, a melee
// hit too, counts as one on its body.
func (m *Mob) DragonStruck(part dragon.Part, hurt func()) {
	m.drag.struck = part
	hurt()
	m.drag.struck = dragon.PartBody
}

// dragonBreak breaks the blocks in b. hit reports a block it could not break, broke one
// it broke.
func (m *Mob) dragonBreak(b behavior.Box) (hit, broke bool) {
	grief := m.rt.Env.MobGriefing()
	reg := m.v.blocks.reg
	for x := floor32(b.Min.X); x <= floor32(b.Max.X); x++ {
		for y := floor32(b.Min.Y); y <= floor32(b.Max.Y); y++ {
			for z := floor32(b.Min.Z); z <= floor32(b.Max.Z); z++ {
				p := path.Pos{X: x, Y: y, Z: z}
				name := reg.Name(m.v.block(p, 0))
				if dragon.FliesThrough(name) {
					continue
				}
				if !grief || dragon.Withstands(name) {
					hit = true
					continue
				}
				broke = true
				m.do(op{kind: opSetBlock, pos: behavior.Pos{X: x, Y: y, Z: z}, placed: behavior.PlacedBlock{Name: blockname.Air}, id: m.id})
			}
		}
	}
	return hit, broke
}

// dragonHurt is the dragon's own say on damage: it notices only damage from a player or a
// block explosion, none while dying, and a projectile bounces off it while it sits.
// /kill's self destruct always goes through, even while it flies to the podium to die.
// It reports the damage left and whether any is.
func (m *Mob) dragonHurt(amount float32, cause int, attacker behavior.Actor) (float32, bool) {
	d := m.drag
	if cause == CauseSelfDestruct {
		return amount, true
	}
	if d.dying || amount < dragon.MinDamage || cause == CauseSuffocation {
		return 0, false
	}
	if (attacker == nil || !attacker.IsPlayer()) && cause != CauseBlockExplosion {
		return 0, false
	}
	if m.Flag(behavior.FlagSitting) && cause == CauseProjectile {
		return 0, false
	}
	return dragon.Hit(d.struck, amount), true
}

// dragonSatHurt adds the health the sitting dragon really lost to a hit (after the hurt
// cooldown and armor, from before to after its death check) to its sitting damage, as BDS
// does; past a quarter of its health it takes off. Hits the cooldown swallowed add nothing.
func (m *Mob) dragonSatHurt(before float32) {
	if !m.isDragon() || !m.Flag(behavior.FlagSitting) {
		return
	}
	d := m.drag
	d.sitDamage += before - m.hp.Value()
	if dragon.TakesOff(d.sitDamage, m.hp.Max()) {
		d.sitDamage = 0
		m.fire(componentname.OnStartTakeoff, nil)
	}
}

// dragonDies starts the dragon's death when the damage would kill it: it keeps 1 health
// and its death goal flies it to the podium. /kill's self destruct skips this, as in BDS:
// the dragon dies where it is. It reports that it did.
func (m *Mob) dragonDies(attacker behavior.Actor, cause int) bool {
	if !m.isDragon() || m.drag.dying || !m.Dead() || cause == CauseSelfDestruct {
		return false
	}
	m.drag.dying = true
	m.hp.SetValue(1)
	m.fire(componentname.OnDeath, attacker)
	return true
}

// The level sound events played here, by number.
var (
	// soundDeath is the death sound.
	soundDeath = soundNumber(packet.SoundEventDeath)
	// SoundFlap is the flap sound.
	SoundFlap = soundNumber(packet.SoundEventFlap)
)
