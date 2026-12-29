package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/eventname"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/actor/mob/bat"
	"github.com/helix-bedrock/helix/actor/mob/blaze"
	"github.com/helix-bedrock/helix/actor/mob/enderman"
	"github.com/helix-bedrock/helix/actor/mob/goat"
	"github.com/helix-bedrock/helix/actor/mob/npc"
	"github.com/helix-bedrock/helix/actor/mob/panda"
	"github.com/helix-bedrock/helix/actor/mob/parrot"
	"github.com/helix-bedrock/helix/actor/mob/slime"
	"github.com/helix-bedrock/helix/actor/mob/squid"
	"github.com/helix-bedrock/helix/actor/mob/wither"
	"github.com/helix-bedrock/helix/actor/mob/zombie"
	"github.com/helix-bedrock/helix/server/registry"
)

// The steps of the small mob families: what a mob asks its family's package (actor/mob/<family>)
// and what it does with the answer. The rules and numbers are in those packages; class.go says which
// types take which step.

// dataHorns is a goat's horn count in the actor data.
const dataHorns = protocol.EntityDataKeyGoatHornCount

// The level sound events played here, by number.
var (
	// soundFuse is the fuse sound.
	soundFuse = soundNumber(packet.SoundEventFuse)
	// soundBorn is the sound of a birth, soundSpawn of a mob that comes into the world without one.
	soundBorn  = soundNumber(packet.SoundEventBorn)
	soundSpawn = soundNumber(packet.SoundEventSpawn)
	// soundInWater is what is heard of one that comes with its head in water.
	soundInWater = soundNumber(packet.SoundEventAmbientInWater)
	// soundTakeoff is the takeoff sound.
	soundTakeoff = soundNumber(packet.SoundEventTakeoff)
)

// creeperTick is the creeper's own tick, before the mob's: its swell, and the hiss at its head as
// it is lit. Runs: think.
func (m *Mob) creeperTick() {
	if m.swell.Tick(m.flags.Has(behavior.FlagIgnited)) {
		m.do(op{kind: opSound, n: int32(soundFuse), at: m.Eyes()})
	}
}

// blazePreTravel sets a blaze's vertical speed for this tick. Runs before the body moves.
func (m *Mob) blazePreTravel() {
	if m.Dead() {
		return
	}
	m.blaze.Tick(m.v.rnd)
	t := m.rt.Env.Actor(m.v.r, m.target)
	if t == nil {
		m.body.Vel.Y = blaze.Sink(m.body.Vel.Y, m.body.OnGround)
		return
	}
	m.body.Vel.Y = m.blaze.Speed(m.AttachPos(attachHead).Y, t.AttachPos(attachHead).Y)
}

// startHorns gives a goat being made its horns.
func (m *Mob) startHorns() {
	if m.class.horns {
		m.setData(dataHorns, int32(goat.Horns))
	}
}

// rollHorns is the goat's part of reading its definition.
func (m *Mob) rollHorns() {
	if !m.class.horns {
		return
	}
	if n, ok := goat.Roll(int64(m.id), m.Baby()); ok {
		stateMob{m}.SetIntData(dataHorns, n)
	}
}

// GrewUp implements state.Grower.
func (s stateMob) GrewUp() { s.startHorns() }

// screamer reports a screaming goat.
func (m *Mob) screamer() bool {
	v, _ := m.lookupInt(protocol.EntityDataKeyVariant)
	return m.class.horns && v == goat.Screamer
}

// BreakHorn takes one of the goat's horns and returns the horn item's aux value, which its
// ID and whether it screams pick; false when it has none. Runs: Apply.
func (m *Mob) BreakHorn() (aux int32, ok bool) {
	n, _ := m.lookupInt(dataHorns)
	if !m.class.horns || n <= 0 {
		return 0, false
	}
	m.setData(dataHorns, n-1)
	return goat.HornKind(int64(m.id), m.screamer()), true
}

// showSlimeJump tells the client of the jump or landing: the client squishes the slime and plays
// the sound of it. Runs: move, after the body moved.
func (m *Mob) showSlimeJump() {
	if !m.class.slime || m.body.OnGround == m.wasOnGround {
		return
	}
	m.setData(protocol.EntityDataKeyClientEvent, slime.ClientEvent(m.body.OnGround))
}

// queueSlimeSplit queues the split of a dead slime being removed. Runs: move.
func (m *Mob) queueSlimeSplit() {
	if m.class.litter.Least > 0 && m.Dead() && slime.Splits(m.Variant()) {
		m.do(op{kind: opSlimeSplit})
	}
}

// slimeSplit spawns the dead slime's children, born ones of its type named as it was. A child
// that cannot spawn is skipped, as in BDS. Runs: Apply.
func (m *Mob) slimeSplit() {
	h, ok := m.hooks.(SpawnHooks)
	if !ok {
		return
	}
	n, group := m.class.litter.Split(m.Variant(), m.v.rnd)
	for range n {
		c := h.SpawnEntity(m, m.typ, "", SpawnBorn)
		if c == nil {
			continue
		}
		if group != "" {
			c.AddGroup(group)
		}
		if m.nameTag != "" {
			c.SetNameTag(m.nameTag)
		}
	}
}

// startNPC gives an NPC being made its state and the name its type is shown by, which is no name tag.
func (m *Mob) startNPC(definition.InitMethod) {
	name := registry.ShownEntityName(m.typ)
	m.setData(dataName, name)
	m.npc = npc.New(m.rt.defs[m.typ].Components[entityname.Npc], name, m.setData)
}

// NPC is what an NPC says and looks like, nil for any other mob. Runs: anywhere.
func (m *Mob) NPC() *npc.State { return m.npc }

// startBat puts a new bat to rest.
func (m *Mob) startBat(definition.InitMethod) {
	m.flags.Set(behavior.FlagResting, true)
	m.bat.Start()
}

// batTick is a bat's step before it moves: a resting one hangs still from the block above,
// a flying one slows its rise and fall and is heard taking off.
func (m *Mob) batTick() {
	resting := m.flags.Has(behavior.FlagResting)
	takeoff := m.bat.Tick(resting)
	b := &m.body
	if resting {
		b.Vel = behavior.Vec3{}
		b.Pos.Y = float32(floor32(b.Pos.Y)) + 1 - b.Height
		b.Box = boxAt(b.Pos, b.Width, b.Height)
		return
	}
	b.Vel.Y = bat.Slow(b.Vel.Y)
	if takeoff {
		m.PlaySoundAt(soundTakeoff, m.Pos())
	}
}

// batThink is a bat's AI step: whether it rests or flies.
func (m *Mob) batThink() {
	if m.noAITick || m.Dead() {
		return
	}
	if !m.flags.Has(behavior.FlagResting) {
		if bat.Settles(m.v.rnd) && m.underBlock() {
			m.SetFlag(behavior.FlagResting, true)
		}
		return
	}
	if !m.underBlock() {
		m.SetFlag(behavior.FlagResting, false)
		return
	}
	if yaw, ok := bat.Turn(m.v.rnd); ok {
		m.headYaw = yaw
	}
	if m.playerWithin(bat.WakeSq) {
		m.SetFlag(behavior.FlagResting, false)
	}
}

// underBlock reports a solid, motion-blocking block in the cell above the bat's feet.
func (m *Mob) underBlock() bool {
	p := m.body.Pos
	in := m.v.blocks.Path(m.v.block(path.Pos{X: floor32(p.X), Y: floor32(p.Y) + 1, Z: floor32(p.Z)}, 0))
	return in.Solid && in.SolidBlocking
}

// playerWithin reports a player, spectators apart, closer than the squared distance.
func (m *Mob) playerWithin(distSq float32) bool {
	if m.v.r == nil {
		return false
	}
	m.pushNear = m.rt.Env.Players(m.v.r, m.pushNear[:0])
	found := false
	for _, a := range m.pushNear {
		q := a.Pos()
		dx, dy, dz := q.X-m.body.Pos.X, q.Y-m.body.Pos.Y, q.Z-m.body.Pos.Z
		if a.Interacts() && dx*dx+dy*dy+dz*dz < distSq {
			found = true
			break
		}
	}
	m.dropNear()
	return found
}

// batHurt wakes a resting bat.
func (m *Mob) batHurt(int, float32, behavior.Actor) (stop bool) {
	m.SetFlag(behavior.FlagResting, false)
	return false
}

// MonsterType reports the types BDS counts as monsters (its Monster actor type), the ones a
// conduit attacks.
func MonsterType(typ string) bool { return classOf(typ).monster }

// isParrot reports that the mob is a parrot, which has the parrot class's rules: it imitates
// monsters, sits down only on the ground, is not pulled into a vehicle while it sits, and takes no
// damage but the void's while it rides (a player's shoulder).
func (m *Mob) isParrot() bool { return m.class.parrot }

// parrotAmbient is the parrot's ambient sound: none while silent, else a nearby monster
// imitated now and then, else its ambient sound, which is now and then a random imitation.
func (m *Mob) parrotAmbient() {
	if m.flags.Has(behavior.FlagSilent) || m.imitateNearby() {
		return
	}
	if r := m.v.rnd; r != nil {
		if sound, ok := parrot.Random(r); ok {
			m.playSoundNamed(sound, m.AttachPos(attachHead))
			return
		}
	}
	m.ambientSound()
}

// imitateNearby imitates one of the monsters near the parrot, picked at random, once in a while;
// false when it did not.
func (m *Mob) imitateNearby() bool {
	r := m.v.rnd
	if r == nil || m.v.r == nil || !parrot.TriesNearby(r) {
		return false
	}
	b := m.body.Box
	lo := behavior.Vec3{X: b.Min.X - parrot.Reach, Y: b.Min.Y - parrot.Reach, Z: b.Min.Z - parrot.Reach}
	hi := behavior.Vec3{X: b.Max.X + parrot.Reach, Y: b.Max.Y + parrot.Reach, Z: b.Max.Z + parrot.Reach}
	all := m.rt.Env.Entities(m.v.r, m.imitateNear[:0], m.id, behavior.Box{Min: lo, Max: hi})
	near := all[:0]
	for _, a := range all {
		if MonsterType(a.Type()) {
			near = append(near, a)
		}
	}
	defer func() { clear(all); m.imitateNear = all[:0] }()
	if len(near) == 0 {
		return false
	}
	sound, ok := parrot.Imitation(near[r.NextInt(int32(len(near)))].Type())
	if !ok {
		return false
	}
	m.playSoundNamed(sound, m.AttachPos(attachHead))
	return true
}

// parrotShielded reports that a riding parrot takes no damage of the cause: all but the
// void's and that of /kill.
func (m *Mob) parrotShielded(cause int) bool {
	return m.isParrot() && m.ride.vehicle != behavior.NoID && cause != CauseVoid && cause != CauseSelfDestruct
}

// SetSitting implements state.Sitter: a parrot sits down only on the ground; standing up
// always works.
func (m *Mob) SetSitting(on bool) {
	if on && m.isParrot() && !m.body.OnGround {
		return
	}
	m.SetFlag(behavior.FlagSitting, on)
}

// CanBePulledIn reports that a vehicle that takes those it touches may take the mob: a
// parrot only on the ground and not sitting.
func (m *Mob) CanBePulledIn() bool {
	return !m.isParrot() || m.body.OnGround && !m.flags.Has(behavior.FlagSitting)
}

// gameEventSitChange is the game event the camel posts when it sits or stands. Not
// confirmed by name against BDS (its table reads as entity_damage, entity_act is the other
// candidate); refine at the end.
const gameEventSitChange = "entity_act"

// camelSitTick runs the camel's sitting events when it sits down, gets up or grows. Runs: think.
func (m *Mob) camelSitTick() {
	sitting := m.flags.Has(behavior.FlagSitting)
	if !m.camel.Changed(sitting, m.flags.Has(behavior.FlagBaby)) {
		return
	}
	if sitting {
		m.Event(eventname.StartSitting, behavior.NoID)
	} else {
		m.Event(eventname.StopSitting, behavior.NoID)
	}
	m.postGameEvent(gameEventSitChange, m.bodyCentre())
}

// endermanTick is the enderman's own AI step: water hurts it, and it lets go of a target a player
// made it angry at once that player is dead. Runs: think.
//
// BDS also clears an enderman's jumping flag before each AI step; Helix clears every mob's
// after handing it to physics each tick, so the enderman matches without code of its own.
func (m *Mob) endermanTick() {
	if m.aggroedByPlayer {
		if t := m.actor(m.target); t != nil && !t.Alive() {
			m.SetTarget(behavior.NoID)
			m.aggroedByPlayer = false
		}
	}
	if m.TouchesWater() {
		m.do(op{kind: opHurt, n: CauseDrowning, amount: enderman.WaterHurt})
	}
	if m.actor(m.target) == nil {
		m.aggroedByPlayer = false
	}
}

// endermanHurt is the enderman before the damage of a hit, even one the hurt time then ignores: a
// player's hit marks it, and most it would live through teleport it. The teleports are
// minecraft:teleport's, as in BDS, so a riding enderman, which has no teleport component, stays.
// Runs: whoever hurts the mob.
func (m *Mob) endermanHurt(_ int, amount float32, attacker behavior.Actor) (stop bool) {
	if attacker != nil && attacker.IsPlayer() {
		m.aggroedByPlayer = true
	}
	if w := m.stateEnv.World; w != nil && enderman.Dodges(w.Random(), float32(m.Health()), amount) {
		m.randomTeleport()
	}
	return false
}

// endermanHurtEffects is the enderman after damage was dealt: it teleports when it lived through
// the hit. Runs: whoever hurts the mob.
func (m *Mob) endermanHurtEffects(dealt float32) {
	if enderman.Flees(float32(m.Health()), dealt) {
		m.randomTeleport()
	}
}

// The panda's synched sit and lie amounts: how far into sitting down (or lying down) the
// client draws it, 0 to 1, and last tick's value.
const (
	dataSitAmount     = protocol.EntityDataKeySittingAmount
	dataSitAmountPrev = protocol.EntityDataKeySittingAmountPrevious
	dataLayAmount     = protocol.EntityDataKeyLayingAmount
	dataLayAmountPrev = protocol.EntityDataKeyLayingAmountPrevious
)

// rollTick is the panda's own tick: it moves the sitting transition along, moves the lie amount
// and counts a roll.
func (m *Mob) rollTick() {
	m.sitTick()
	prev := m.floatData(dataLayAmount)
	m.setData(dataLayAmountPrev, prev)
	m.setData(dataLayAmount, panda.Lie(prev, m.flags.Has(behavior.FlagLayingDown)))
	m.panda.Roll(m.flags.Has(behavior.FlagRolling))
}

// sitTick moves the sit amount while the sitting transition flag is set. The flag clears once the
// amount reaches either end, and the tick after, last tick's amount catches up.
func (m *Mob) sitTick() {
	if !m.flags.Has(behavior.FlagTransitionSitting) {
		if m.panda.Settled {
			m.panda.Settled = false
			m.setData(dataSitAmountPrev, m.floatData(dataSitAmount))
		}
		return
	}
	prev := m.floatData(dataSitAmount)
	m.setData(dataSitAmountPrev, prev)
	sitting := m.flags.Has(behavior.FlagSitting)
	amount, there := panda.Sit(prev, sitting)
	if there {
		m.SetSitting(!sitting)
	}
	m.setData(dataSitAmount, amount)
	if amount >= 1 || amount <= 0 {
		m.SetFlag(behavior.FlagTransitionSitting, false)
		m.panda.Settled = true
	}
}

// The wolf's actor events, and the game event of its shake.
const (
	eventShakeWetness  = packet.ActorEventShakeWetness
	eventShakeStop     = packet.ActorEventWetnessStop
	gameEventEntityAct = "entity_act"
	// wolfBodyHeightShare is how far up its height the game event is posted.
	wolfBodyHeightShare = 0.5
)

// wolfTick runs the wolf's shake. Runs: think.
func (m *Mob) wolfTick() {
	if m.Dead() {
		return
	}
	wetNow := m.Wet()
	stopped, first := m.wolf.Tick(wetNow)
	if stopped {
		m.do(op{kind: opActorEvent, n: eventShakeStop})
	}
	if first {
		at := m.body.Pos
		at.Y += m.body.Height * wolfBodyHeightShare
		m.postGameEvent(gameEventEntityAct, at)
	}
	if !m.wolf.Ready() || wetNow || !m.body.OnGround || m.nv != nil && !m.nv.Done() {
		return
	}
	m.wolf.Start()
	m.do(op{kind: opActorEvent, n: eventShakeWetness})
}

// wolfHurt is the wolf's own part of a hit that landed, after the mob's (matches BDS): a
// wild wolf hurt by an entity restarts its minecraft:angry timer, and a tame wolf hit by an
// entity with the same owner (another of its owner's pets) forgets who hurt it, so it does
// not turn on it.
func (m *Mob) wolfHurt(attacker behavior.Actor, _ float32) {
	if attacker == nil {
		return
	}
	tamed := m.Flag(behavior.FlagTamed)
	switch {
	case !tamed:
		m.RestartAngry()
	case tamed && attacker.Owner() == m.owner:
		m.lastHurtBy, m.lastHurtByTime = behavior.NoID, 0
	}
}

// pigmanHurt turns every zombified piglin near a hurt one that lives on whoever hurt it, whatever
// they were after. One of them that did it is turned on itself, which calms it, so a group whose
// members hit each other fights the last that did.
func (m *Mob) pigmanHurt(attacker behavior.Actor, _ float32) {
	r := m.v.r
	if attacker == nil || r == nil || m.Dead() {
		return
	}
	g := behavior.Vec3{X: zombie.PigmanCallReach, Y: zombie.PigmanCallReach, Z: zombie.PigmanCallReach}
	b := m.Box()
	for _, a := range m.rt.Env.Entities(r, nil, m.id, behavior.Box{Min: sub3(b.Min, g), Max: add3(b.Max, g)}) {
		if a.Type() != m.typ {
			continue
		}
		o := m.rt.Env.Mob(r, a.ID())
		if o == nil || o.Dead() {
			continue
		}
		o.SetTarget(attacker.ID())
		o.growlIn = o.rnd.NextInt(zombie.PigmanSoundDelay)
		o.rememberHurtBy(attacker.ID(), uint64(r.CurrentTick())) //nolint:gosec // ticks are not negative
		o.snapshot()
	}
}

// pigmanTick plays the growl of a zombified piglin that was turned on somebody. Runs: think.
func (m *Mob) pigmanTick() {
	if m.growlIn <= 0 {
		return
	}
	if m.growlIn--; m.growlIn == 0 {
		m.PlaySoundAt(SoundMad, m.AttachPos(attachHead))
	}
}

// squidHurt is a squid's ink, which every hit by an entity lets out, on land as well. Runs: whoever
// hurts the mob.
func (m *Mob) squidHurt(_ int, _ float32, attacker behavior.Actor) (stop bool) {
	if attacker != nil {
		m.do(op{kind: opActorEvent, n: packet.ActorEventSquidFleeing})
	}
	return false
}

// squidPreStep clears a squid's strafe and up input before its AI runs, so only the swim direction
// moves it sideways.
func (m *Mob) squidPreStep() {
	if m.body.Squid {
		m.body.Input.X, m.body.Input.Y = 0, 0
	}
}

// squidStep moves a squid and turns its body towards the movement.
func (m *Mob) squidStep() {
	if !m.body.Squid {
		return
	}
	in := m.body.WasInWater
	m.body.Vel, m.swimDir = squid.Move(m.body.Vel, m.swimDir, in)
	dir := m.swimDir
	if in {
		dir = m.body.Vel
	}
	var level float32
	m.bodyYaw, m.squidPitch, level = squid.Turn(m.bodyYaw, m.squidPitch, dir)
	m.yaw, m.pitch = m.bodyYaw, m.squidPitch
	if in {
		squid.Particle(level, m.v.rnd)
	}
}

// What a boss that runs in the engine and its goals tell each other through the mob
// (behavior.Dasher, behavior.DamageTracker), and the numbers the engine sets on it.

// witherState is the dash request and the damage tally of a wither.
type witherState struct {
	dash  wither.Dash
	tally wither.Tally
	// deathTicks, above 0, replaces how long the dead mob stays.
	deathTicks int32
}

// WantsDash implements behavior.Dasher.
func (m *Mob) WantsDash() bool { return m.wither.dash.Wanted }

// StartDash implements behavior.Dasher.
func (m *Mob) StartDash() { m.wither.dash.Running = true }

// EndDash implements behavior.Dasher.
func (m *Mob) EndDash(delay int32) { m.wither.dash.End(delay) }

// ScaleAirSpeed implements behavior.Dasher.
func (m *Mob) ScaleAirSpeed(f float32) { m.body.AirSpeed *= f }

// Damagers implements behavior.DamageTracker: the tally in the order entities first hurt it.
func (m *Mob) Damagers(dst []behavior.Damager) []behavior.Damager {
	return append(dst, m.wither.tally...)
}

// AskDash sets whether the mob asks its dash goal for a dash. Runs: the mob's region,
// outside its think.
func (m *Mob) AskDash(on bool) { m.wither.dash.Wanted = on }

// Dashing reports a dash the goal is running.
func (m *Mob) Dashing() bool { return m.wither.dash.Running }

// TakeDashEnd reports, once, the delay a dash that ended asked for.
func (m *Mob) TakeDashEnd() (delay int32, ok bool) { return m.wither.dash.TakeEnd() }

// AddDamage adds damage by the entity to the tally Damagers gives.
func (m *Mob) AddDamage(by behavior.ID, damage int32) { m.wither.tally.Add(by, damage) }

// SetDeathTicks sets how many ticks the mob stays once dead before it is removed, for a
// boss whose death takes longer; 0 is the usual time.
func (m *Mob) SetDeathTicks(n int32) { m.wither.deathTicks = n }

// SetMaxHealth replaces the health attribute's base maximum; health above it is cut to it.
func (m *Mob) SetMaxHealth(v float32) {
	m.setHealthMax(v)
	m.rolled[rollHealth] = rolledAttr{pending: v, has: true}
}

// SetFollowRange replaces the follow_range attribute: how far a target may get before the
// target goals drop it, in blocks.
func (m *Mob) SetFollowRange(v float32) { m.followRange.SetBase(v) }

// SetBaseSpeed replaces the movement attribute's base value; its modifiers still apply.
func (m *Mob) SetBaseSpeed(v float32) {
	m.speedAttr.SetBase(v)
}

var (
	_ behavior.Dasher        = (*Mob)(nil)
	_ behavior.DamageTracker = (*Mob)(nil)
)

// arrivalSound is the sound of a mob that starts with the init method.
func arrivalSound(method definition.InitMethod) int {
	switch method {
	case definition.InitBorn:
		return soundBorn
	case definition.InitSpawned:
		return soundSpawn
	}
	return behavior.NoSound
}
