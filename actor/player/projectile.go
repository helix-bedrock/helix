package player

import (
	"maps"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Projectiles, from BDS 1.26.60's ProjectileSystem, ProjectileComponent and the
// on hit subcomponents. What differs between them is read from each one's definition.
const (
	nameSnowball   = "minecraft:snowball"
	nameEgg        = "minecraft:egg"
	nameEnderPearl = "minecraft:ender_pearl"
	nameArrow      = "minecraft:arrow"
	// nameIceBall is both the item and the projectile it throws. Everything it does comes from
	// its definitions, as it does on BDS: no freezing, no family it hurts more, no cooldown.
	nameIceBall = "minecraft:ice_ball"

	// arrowGroupPlayer is the part of the arrow's definition a player's bow gives it.
	arrowGroupPlayer = "minecraft:player_arrow"

	// projectileLife is how many ticks one stuck in a block lasts; tridents stay.
	projectileLife = 1200
	// projectileReachMax and projectileReachStep make a target's box grow with the
	// projectile's age: nothing for projectileReachFrom ticks, then up to the most. Measured
	// on BDS 1.26.70: 0.05 on the 4th tick of flight, 0.3 from the 9th.
	projectileReachMax  = 0.3
	projectileReachStep = 0.05
	projectileReachFrom = 3
	// fallingReach is how much a falling block's box grows for a projectile: with it both ones
	// shot at a falling block on BDS 1.26.70 stop on the tick they did there.
	fallingReach = 0.3
	// projectileScan is how far around its path to look for what it may hit.
	projectileScan = 3
	// projectileClipLimit is how many blocks one tick's flight walks at most, BDS's 200.
	projectileClipLimit = 200
	// projectileTurn is how much of a turn its rotation makes each tick.
	projectileTurn = 0.2
	// projectileBounce is what is left of its speed, turned round, when it does no damage.
	projectileBounce = -0.1
	// pearlDamage is the fall damage of arriving by ender pearl,.
	pearlDamage = 5
	// pearlCooldown is how many ticks a player must wait between pearls.
	pearlCooldown = 20

	// punchPerLevel is what each level of its bow's Punch adds to its knockback.
	punchPerLevel = 1.6
	// bowUseTicks is how long a bow can be held drawn, its use duration. projectile.BowMinPull is the
	// least draw that shoots, and bowPullSpan how many ticks are a second in the draw's sum.
	bowUseTicks = 72000

	flameArrowTicks = 5 * ticksPerSec

	// dispenseProjectilePitch is the data of that sound, BDS's.
	dispenseProjectilePitch = 78642
	// dispenseLift is how far up a dispenser aims above its front.
	dispenseLift = 0.1
	// dispenseChargeSpread is how far a dispensed fire charge strays from straight ahead, on
	// each axis.
	dispenseChargeSpread = 0.05
	// popPitchSpread and popPitchScale make the random pitch of packet.LevelEventSoundInfinityArrowPickup.
	popPitchSpread = 0.7
	popPitchScale  = 2000

	projectileFlags = 1<<protocol.EntityDataFlagHasGravity | 1<<protocol.EntityDataFlagHasCollision

	// projectileKeyStuckTo is the block a stuck one is in, as BDS saves it; only while stuck.
	projectileKeyStuckTo = "StuckToBlockPos"
	// projectileKeyPlayer is BDS's "a player shot it" byte; projectileKeyCreative its
	// "only creative players may take it" byte.
	projectileKeyPlayer   = "player"
	projectileKeyCreative = "isCreative"
	// projectileKeyInGround, projectileKeyPickup and projectileKeyStuckAt are what Helix
	// saved before it wrote BDS's keys: still read, never written.
	projectileKeyInGround = "inGround"
	projectileKeyPickup   = "pickup"
	projectileKeyStuckAt  = "stuckAt"
	projectileKeyPotion   = "PotionId"
	projectileKeyAux      = "auxValue"
)

// arrowPickup says who may pick up a stuck arrow.
type arrowPickup uint8

const (
	// The zero value gives an arrow to whoever touches it.
	_ arrowPickup = iota
	// arrowPickupCreative is one shot in creative, or a crossbow's side arrow: whoever touches it clears it, for
	// nothing.
	arrowPickupCreative
	// arrowPickupInfinity is one shot with Infinity, cleared the same way.
	arrowPickupInfinity
)

// Projectile is anything flying as a projectile. Runs: owner of its entity.
type Projectile struct {
	s      *Host
	spec   ProjectileSpec
	entity *world.Entity
	vel    mgl32.Vec3
	rot    world.Rotation
	// reflector is the mob that last reflected it (reflect_projectiles), which it then passes
	// through.
	reflector *Mob
	// start is where it starts, kept for its launch before it is in the world.
	start mgl32.Vec3

	// plan is what its think step found of this tick's flight, when planned: the block in
	// its way. What it may hit of the entities is in found.
	plan    flightPlan
	planned bool

	// owner is who shot it, if anyone. It passes through its owner for its first
	// projectileOwnerGrace ticks of flight, as BDS does.
	owner *Player
	// shooter is the mob that shot it (a skeleton's arrow), nil for none. Like an owner,
	// it is passed through for the first ticks of flight. It is not an attacker yet.
	shooter *Mob
	// ownerID is the unique ID of who shot a loaded one, until findOwner finds them.
	ownerID behavior.ID
	// fromMob is set for one a mob shot, which nobody may pick up.
	fromMob bool
	// global is set for a global actor, as in BDS: one a player shot or threw, or one loaded
	// with the IsGlobal flag. It ticks every tick wherever it is, not only in a player's
	// simulation zone.
	global bool

	// age is how many ticks it has flown; stuckTicks how long it has been stuck.
	age, stuckTicks int32
	stuck           bool
	stuckAt         cube.Pos
	// stuckPoint is where it was when it stuck, set while pointKnown. As BDS, it stays stuck
	// while the block at stuckAt has a box there, even after a piston pushed it away from
	// that block (helix-bedrock/helix#10). pointKnown is false for one loaded from disk until
	// its first stuck tick, which takes where it is.
	stuckPoint mgl32.Vec3
	pointKnown bool
	shake      int32
	// loose is set for the one tick a stuck one flies after a piston pushed it or knocked it
	// loose: it hits what it is in, then lies down again where a block holds it, with no
	// landing (no shake or sound), as BDS's move puts its on ground flag back.
	loose bool
	// struck is set once it hit an entity, until it next lies in a block (lie): one with
	// ProjectileSpec.SingleTarget flies past all others till then. Like BDS, it is not saved.
	struck bool
	// slow is the slowdown a cobweb or powder snow it flew through left on it, zero for none.
	// As on BDS, its own flight neither uses nor clears it: the next push (a piston's) is
	// scaled by it and stops it (helix-bedrock/helix#64).
	slow shape.Slowdown

	// homing is set for a homing bullet, homeState where it is heading.
	homing    bool
	homeState homingState

	// critical, power, punch and pickup are from the bow that shot it.
	critical bool
	power    int32
	punch    float32
	// fireTicks is how long it still burns, in ticks: an arrow from a Flame bow starts at
	// flameArrowTicks, one through fire or lava catches fire for burnSeconds, and water or
	// rain puts it out. What a burning projectile hurts burns for projectileFireSeconds.
	fireTicks int32
	// flame is set for an arrow from a Flame bow.
	flame  bool
	pickup arrowPickup
	item   ItemStack
	// slot is the inventory slot a trident was thrown from, which it goes back to, tridentNoSlot for none.
	slot int32
	// pierce is how many more entities it may fly through (a crossbow's Piercing), and
	// pierced those it already went through, which it does not hit again.
	pierce  int32
	pierced []*world.Entity
	// trident is set for a thrown trident.
	trident *tridentState
	// climate is a thrown egg's climate variant, empty for temperate.
	climate string
	// potion is a thrown potion's ID, the item's meta.
	potion int16
	// aux is an arrow's aux value, the arrow item's meta: its potion's ID plus one, 0 for a
	// plain arrow. BDS keeps it as actor data 36 and saves it as auxValue.
	aux uint8

	// playerHit is a hit on a player that waits playerHitTicks of projectilePlayerHitDelay
	// before it lands, for one a player may turn back (ProjectileSpec.ReflectOnHurt, as BDS);
	// its entity is nil when none waits.
	// Like BDS, it is not saved.
	playerHit      projectileHit
	playerHitTicks int32

	// moves is what those who see it were last told of its movement.
	moves actorMoves
	// stuckMoveDue is the move BDS always sends on the tick after it sticks.
	stuckMoveDue bool
	// ticked and shown count off its start: BDS makes every projectile invisible when it is
	// made and visible at the end of its second tick.
	ticked, shown bool

	gone  bool
	saved map[string]any
	found []*world.Entity
}

// Entity returns its entity.
func (t *Projectile) Entity() *world.Entity { return t.entity }

// Spec returns what it does.
func (t *Projectile) Spec() ProjectileSpec { return t.spec }

// SetSpec changes what it does from now on.
func (t *Projectile) SetSpec(spec ProjectileSpec) { t.spec = spec }

// Velocity returns its speed in blocks a tick.
func (t *Projectile) Velocity() mgl32.Vec3 { return t.vel }

// SetVelocity changes its speed.
func (t *Projectile) SetVelocity(vel mgl32.Vec3) { t.vel = vel }

// SpawnProjectile adds spec's projectile to w at pos, flying along dir at speed. owner is who
// shot it, or nil. It fires no ProjectileLaunchEvent.
func (s *Host) SpawnProjectile(w world.Place, spec ProjectileSpec, pos, dir mgl32.Vec3, speed float32, owner *Player) *Projectile {
	t := s.newProjectile(spec, pos, dir, speed, owner)
	t.add(w)
	return t
}

// newProjectile is a projectile of spec at pos flying along dir at speed, shot by owner (nil
// for none). It is not in the world yet: what is set on it before launch or add puts it there
// reaches its first AddActor (a thrown potion's type, its shooter).
func (s *Host) newProjectile(spec ProjectileSpec, pos, dir mgl32.Vec3, speed float32, owner *Player) *Projectile {
	uncertainty := max(spec.UncertaintyBase-spec.UncertaintyPerDifficulty*float32(s.Difficulty()), 0)
	t := &Projectile{s: s, spec: spec, owner: owner, ownerID: behavior.NoID, slot: tridentNoSlot, global: owner != nil, vel: projectile.Aim(dir, speed, uncertainty), start: pos}
	t.rot = projectile.Facing(t.vel)
	return t
}

// add puts the projectile from newProjectile in w, turned along its velocity.
func (t *Projectile) add(w world.Place) {
	t.rot = projectile.Facing(t.vel)
	// Set before the entity goes live: its region may tick it before Add returns.
	t.entity = w.NewEntity(t.config(t.s.newUniqueID(), t.s.runtimeIDs.Add(1), t.start, t.rot))
	w.Add(t.entity)
}

func (t *Projectile) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	t.moves.start(pos, rot, t.spec.MoveDroppedTicks, t.spec.MoveFarDistance)
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: t, Spawn: t.spawnPackets, Move: t.movePacket, Think: t.think, Flight: t.tick, Save: t.saveEntity,
		TickAnywhere: t.global,
	}
}

// spawnPackets show it to a player. Not yet compared with what BDS sends.
func (t *Projectile) spawnPackets(e *world.Entity) []packet.Packet {
	meta := protocol.EntityMetadata{
		protocol.EntityDataKeyFlags: t.flags(), protocol.EntityDataKeyWidth: t.spec.Width,
		protocol.EntityDataKeyHeight: t.spec.Height, protocol.EntityDataKeyScale: float32(1),
	}
	if id := t.shotBy(); id != behavior.NoID {
		meta[protocol.EntityDataKeyOwner] = int64(id)
	}
	if t.isPotion() {
		meta[protocol.EntityDataKeyAuxValueData] = t.potion
	} else if t.spec.ID == nameArrow {
		meta[protocol.EntityDataKeyAuxValueData] = t.aux
	}
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: t.spec.ID,
		Position: e.Position(), Velocity: t.vel, Pitch: t.rot.Pitch, Yaw: t.rot.Yaw, HeadYaw: t.rot.HeadYaw,
		EntityMetadata: meta, EntityProperties: t.entityProperties(),
	}}
}

func (t *Projectile) flags() int64 {
	f := int64(projectileFlags)
	if t.shown {
		f |= 1 << protocol.EntityDataFlagShowName
	} else {
		f |= 1 << protocol.EntityDataFlagInvisible
	}
	if t.critical {
		f |= 1 << protocol.EntityDataFlagCritical
	}
	if t.trident != nil && t.trident.returning {
		f |= 1 << protocol.EntityDataFlagReturnTrident
	}
	if burningProjectiles[t.spec.ID] || t.fireTicks > 0 {
		f |= 1 << protocol.EntityDataFlagOnFire
	}
	if t.spec.ID == nameLingeringPotion {
		f |= 1 << protocol.EntityDataFlagLingering
	}
	return f
}

// rotationByte is a rotation as BDS keeps it for a move: a signed byte, 256 to the turn.
func rotationByte(deg float32) int8 {
	wrapped := math.Mod(float64(deg)+180, 360)
	if wrapped < 0 {
		wrapped += 360
	}
	return int8(int32((wrapped - 180) / 360 * 256))
}

// movePacket sends its move as BDS's actor movement sync does. Nil: the sync sends its own.
func (t *Projectile) movePacket(e *world.Entity) packet.Packet {
	t.moves.update(e, t.vel)
	return nil
}

// tick is BDS's projectile tick: if stuck, whether the block still holds it; if not, what
// lies along this tick's flight, in order, then the move, the turn, slowing and gravity.
func (t *Projectile) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || t.gone {
		return
	}
	if t.s.checkVoid(e); t.gone {
		return
	}
	t.fly(r, e)
	if t.gone {
		return
	}
	t.tickFire(r, e)
	if !t.ticked {
		t.ticked = true
	} else if !t.shown {
		t.shown = true
		t.sendFlags(e)
	}
}

// tickFire is BDS's burning for a projectile other than the fireballs (which burn all the
// way): fire, soul fire or lava where it is lights it for burnSeconds unless it is in water
// or rain; water or rain puts it out with a fizz; else it burns down a tick. Those who see
// it are told when it starts or stops burning.
func (t *Projectile) tickFire(r *world.Region, e *world.Entity) {
	if burningProjectiles[t.spec.ID] {
		t.lightInside(r, e.Position())
		return
	}
	was := t.fireTicks > 0
	pos := e.Position()
	wet := t.s.inWater(r, pos) || t.s.inRain(r, pos)
	switch {
	case !wet && t.inFire(r, pos):
		t.fireTicks = max(t.fireTicks, burnSeconds*ticksPerSec)
	case t.fireTicks > 0 && wet:
		t.fireTicks = 0
		h := mgl32.Vec3{0.25, 0.25, 0.25}
		fizzOut(r, pos.Sub(h), pos.Add(h))
	case t.fireTicks > 0:
		t.fireTicks--
	}
	if (t.fireTicks > 0) != was && t.shown {
		t.sendFlags(e)
	}
	if t.fireTicks > 0 {
		t.lightInside(r, pos)
	}
}

// lightInside matches BDS's campfires and candles for something burning inside them: a burning
// projectile in the block of an unlit campfire, candle or candle cake lights it.
func (t *Projectile) lightInside(r *world.Region, pos mgl32.Vec3) {
	if t.s.fire == nil {
		return
	}
	at := floorBlock(pos)
	b, ok := r.Block(at, 0)
	if !ok {
		return
	}
	if t.s.fire.IsCandle(b) {
		t.s.fire.LightCandle(r, at)
		return
	}
	if isCampfireName(t.s.reg.Blocks.Name(b)) {
		var c campfireTouch
		t.s.touchCampfire(&c, at, b)
		if c.unlit {
			t.s.fire.LightCampfire(r, at)
		}
	}
}

// inFire reports fire, soul fire or lava in the block at pos.
func (t *Projectile) inFire(r *world.Region, pos mgl32.Vec3) bool {
	b, ok := r.Block(floorBlock(pos), 0)
	if !ok {
		return false
	}
	return attach.IsFire(t.s.reg.Blocks, b) || attach.IsLava(t.s.reg.Blocks, b)
}

// fly is one tick of what it does. BDS tells clients only where it is: they fly it themselves
// from the velocity in AddActor, and BDS never sends one its velocity after that.
func (t *Projectile) fly(r *world.Region, e *world.Entity) {
	if t.stuckMoveDue {
		t.stuckMoveDue = false
		t.moves.sendNow(e)
	}
	if t.shake > 0 {
		e.Send(actorEventData(e.RuntimeID(), packet.ActorEventShake, t.shake))
		t.shake = 0
	}
	if t.tridentReturns(r, e) {
		t.planned = false
		return
	}
	if t.stuck {
		t.planned = false
		t.tickStuck(r, e)
		return
	}
	if t.waitsOnPlayerHit(r, e) {
		return
	}
	t.age++
	from := e.Position()
	// A cobweb or powder snow it is in leaves its slowdown before it moves, so the one it is
	// fired from inside counts too.
	boxLo, boxHi := t.box(e)
	t.slow.Add(t.s.shapes(), r, boxLo, boxHi)
	// A current pushes it before it moves, as BDS's actor tick does before its flight.
	t.vel = t.vel.Add(t.flowPush(r, e))
	t.homing = t.home(r, from)
	to := from.Add(t.vel)
	if !t.planned || t.plan.from != from || t.plan.to != to || t.plan.writes != r.BlockWrites() {
		t.planFlight(r, from, to)
	}
	hit, kind := t.nearestHit()
	t.planned = false
	pos := to
	if kind == projectileHitEntity && hit.player != nil && t.spec.ReflectOnHurt {
		// It flies its whole step on and the hit lands later (waitsOnPlayerHit).
		t.playerHit, t.playerHitTicks, kind = hit, 0, projectileHitNone
	}
	if kind != projectileHitNone {
		pos = hit.pos
		took := t.apply(r, e, hit, kind)
		if t.gone || t.stuck {
			return
		}
		// A refused hit, or an entity it flew through, leaves the flight as it was.
		if !took || kind == projectileHitEntity && t.wasPierced(hit.entity) {
			pos = to
		}
	}
	if t.gone {
		// A hit on a player that landed this tick ended it (waitsOnPlayerHit).
		return
	}
	rot := t.rot
	t.turn()
	// The next chunk is not loaded yet: it waits with its speed, and flies on once it is.
	if !e.Apply(world.Movement{Pos: pos, Rot: t.rot, Tick: e.Tick()}) {
		t.rot = rot
		t.age--
		return
	}
	// Its drag is that of where the tick began: one flying into water keeps its speed for the
	// move that brings it there, as on BDS.
	inertia := t.spec.Inertia
	if t.wet(r, from) {
		inertia = t.spec.LiquidInertia
	}
	if t.homing {
		// A homing bullet keeps the speed and way its steering gave it.
		t.homeAfter(r, pos)
		return
	}
	t.vel = t.vel.Mul(inertia)
	t.vel[1] -= t.spec.Gravity
	lo, hi := t.box(e)
	t.vel[1], _ = t.s.shapes().BubblePush(r, lo, hi, t.vel[1])
	t.insideHoney(r, e)
	if t.loose {
		t.loose = false
		// As BDS, it lies down again only where the ray of its next move meets a block right
		// where it is, as on the top of the block it lay on; one a piston lifted into a block
		// flies on and falls out of it (helix-bedrock/helix#70).
		if at, held := t.restsOn(r, pos); held {
			t.lie(at, pos)
			e.Apply(world.Movement{Pos: pos, Rot: t.rot, OnGround: true, Tick: e.Tick()})
		}
	}
}

// projectilePlayerHitDelay is how many ticks after a hit on a player one with
// ProjectileSpec.ReflectOnHurt stands still; the hit lands in the tick after them, as BDS.
const projectilePlayerHitDelay = 5

// waitsOnPlayerHit is the tick of one whose hit on a player waits (playerHit): it stands
// still, true, for projectilePlayerHitDelay ticks. In the next the hit lands if the
// player is still in the world, and the tick goes on with its flight from where it stands
// even when that hit ended it, as BDS's: so a wind charge that hits a player bursts a
// second time on a block within its next step (helix-bedrock/helix#71).
func (t *Projectile) waitsOnPlayerHit(r *world.Region, e *world.Entity) bool {
	if t.playerHit.entity == nil {
		return false
	}
	if t.playerHitTicks < projectilePlayerHitDelay {
		t.playerHitTicks++
		t.planned = false
		return true
	}
	hit := t.playerHit
	t.playerHit, t.playerHitTicks = projectileHit{}, 0
	if !hit.entity.Removed() && hit.entity.Region() != nil {
		t.apply(r, e, hit, projectileHitEntity)
	}
	return false
}

// sendFlags tells those who see it its flags.
func (t *Projectile) sendFlags(e *world.Entity) {
	e.Send(actorData(e.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyFlags: t.flags()}))
}

// turn moves its rotation a part of the way to where it now flies.
func (t *Projectile) turn() {
	to := projectile.Facing(t.vel)
	t.rot.Pitch += direction.WrapDegrees(to.Pitch-t.rot.Pitch) * projectileTurn
	t.rot.Yaw += direction.WrapDegrees(to.Yaw-t.rot.Yaw) * projectileTurn
	t.rot.HeadYaw = t.rot.Yaw
}

// wet reports whether it counts as in water standing at pos: BDS looks at the middle of its
// box, so one whose box only dips into the top of a water block is still dry.
func (t *Projectile) wet(r *world.Region, pos mgl32.Vec3) bool {
	return t.s.inWater(r, pos.Add(mgl32.Vec3{0, t.spec.Height / 2, 0}))
}

// inWater reports whether the block at pos holds water; a bubble column counts, as on BDS,
// where a projectile in one drags as in water.
func (s *Host) inWater(r *world.Region, pos mgl32.Vec3) bool {
	b, ok := r.Block(world.BlockAt(pos), 0)
	if !ok {
		return false
	}
	if _, column := s.shapes().BubbleColumn(b); column {
		return true
	}
	return attach.IsWater(s.reg.Blocks, b)
}

// checkSeparated is BDS's look for its owner: once its path grown by a block holds no part
// of its owner, it may hit its owner.
// think does the costly part of finding what this tick's flight hits: the search through
// blocks, and which entities near its path it may hit at all (see thought). Which of those
// it hits is decided in its Flight, where the others are by then.
func (t *Projectile) think(e *world.Entity) {
	r := e.Region()
	if r == nil || t.gone || t.stuck {
		return
	}
	from := e.Position()
	t.planFlight(r, from, from.Add(t.vel))
	t.planned = true
}

const (
	projectileHitNone projectileHitKind = iota
	projectileHitBlock
	projectileHitEntity
)

// apply is what a hit does, BDS's on hit subcomponents as far as built.
func (t *Projectile) apply(r *world.Region, e *world.Entity, hit projectileHit, kind projectileHitKind) bool {
	t.findOwner(r)
	if !t.hitAllowed(r, hit, kind) {
		return false
	}
	if kind == projectileHitEntity {
		// BDS tells the block of every hit that a projectile hit it, and a hit on an entity
		// names no block, which leaves the one at 0 0 0: a target there gives power, a bell
		// there rings and a pot there breaks whenever a projectile hits an entity, if that block is loaded here.
		t.hitBlockAt(r, cube.Pos{}, hit.pos)
	}
	if kind == projectileHitEntity && hit.mob != nil {
		if t.reflector == hit.mob {
			return false
		}
		if t.reflectedBy(hit.mob) {
			return true
		}
	}
	if kind == projectileHitEntity && hit.mob != nil && hit.mob.m.DodgeProjectile() {
		// An enderman teleported away: BDS's onHit stops before any of the hit's effects.
		return true
	}
	t.hitSound(r, hit.pos, kind)
	if kind == projectileHitEntity && hit.projectile != nil && t.spec.ID == entityname.ShulkerBullet && hit.projectile.spec.ID == entityname.ShulkerBullet {
		// Shulker bullets that hit each other are both destroyed.
		if be := hit.projectile.entity; be != nil {
			hit.projectile.remove(be)
		}
		t.remove(e)
		return true
	}
	if kind == projectileHitEntity {
		t.struck = true
		switch {
		case hit.crystal != nil:
			hit.crystal.Hurt(t.owner)
		case hit.vehicle != nil:
			t.hitVehicle(r, hit.vehicle)
		case hit.mob != nil:
			t.hitMob(hit.mob, hit.pos)
		case hit.projectile != nil:
			t.hitProjectile(hit.projectile)
		case hit.falling:
			// A falling block takes no harm.
		default:
			t.hitPlayer(hit.player, hit.pos)
		}
		t.hitFire(r, hit, kind)
		t.arrowEffects(e, hit)
		// BDS's Piercing (gives the arrow the level and level + 1 hits): it flies
		// on through the entity.
		if t.pierce > 0 {
			t.pierce--
			t.pierced = append(t.pierced, hit.entity)
			return true
		}
		if t.spec.DestroyOnHit {
			t.remove(e)
		}
	} else {
		t.hitBlockAt(r, hit.block, hit.pos)
		t.lightTNT(r, hit.block)
		t.hitFire(r, hit, kind)
		if burningProjectiles[t.spec.ID] {
			// It ends here, so what it burns inside of is lit now: the block the flight came
			// through, not the one whose face it hit, or the block it left by its far face.
			back := hit.normal
			if back.Dot(t.vel) > 0 {
				back = back.Mul(-1)
			}
			t.lightInside(r, hit.pos.Add(back.Mul(hitStandOff)))
		}
		if t.spec.Stick {
			t.stickIn(e, hit)
			return true
		}
	}
	t.hatch(r, hit.pos)
	t.hitParticles(r, hit.pos, kind)
	if t.isPotion() {
		t.potionHit(r, e, hit, kind)
	} else {
		t.effectCloud(r, e)
	}
	if t.spec.GrantXP {
		t.grantXP(r, hit.pos)
	}
	if t.spec.WindBurst {
		t.windBurst(r, hit, kind)
		t.remove(e)
		return true
	}
	if t.spec.HitExplodes {
		t.hitExplode(r, hit.pos)
		t.remove(e)
		return true
	}
	if t.spec.TeleportOwner {
		t.teleportOwner(r, hit.pos)
	}
	if t.spec.RemoveOnHit {
		t.remove(e)
	}
	return true
}

// remove takes it out of the world.
func (t *Projectile) remove(e *world.Entity) {
	t.gone = true
	e.Remove()
}

// Homing, as BDS's projectile homing: the bullet flies at homingSpeed along one axis at a time
// towards its target, easing homingTurn of the way to that each tick; it picks the next way
// when the steps run out, it reaches the target's row on that axis, or the way is blocked.
const (
	homingTurn     = 0.2
	homingSpeed    = 0.15
	homingGrow     = 1.025
	homingFall     = 0.04
	homingNear     = 4
	homingRetries  = 5
	homingStepTick = 10
	homingStepMax  = 5
)

func (t *Projectile) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if t.gone {
		return chunk.Entity{}, false
	}
	data := maps.Clone(t.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos := e.Position()
	data[nbtkey.Identifier] = t.spec.ID
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{t.vel[0], t.vel[1], t.vel[2]}
	data[nbtkey.Rotation] = []float32{t.rot.Yaw, t.rot.Pitch}
	data[actorKeyIsGlobal] = nbtnum.Bool(t.global)
	delete(data, projectileKeyInGround)
	delete(data, projectileKeyPickup)
	delete(data, projectileKeyStuckAt)
	delete(data, projectileKeyStuckTo)
	if t.stuck {
		data[projectileKeyStuckTo] = []int32{int32(t.stuckAt[0]), int32(t.stuckAt[1]), int32(t.stuckAt[2])} //nolint:gosec // block positions fit
	}
	data[nbtkey.OnGround] = flagByte(t.stuck)
	t.saveOwner(data)
	t.saveTrident(data)
	if t.isPotion() {
		data[projectileKeyPotion] = t.potion
	} else if t.spec.ID == nameArrow {
		data[projectileKeyAux] = t.aux
	}
	if t.climate != "" {
		data[mobKeyProperties] = map[string]any{propClimate: t.climate}
	}
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// savedCubePos reads a saved block position: a list of three ints, or an int array.
func savedCubePos(v any) (cube.Pos, bool) {
	switch l := v.(type) {
	case []int32:
		if len(l) == 3 {
			return cube.Pos{int(l[0]), int(l[1]), int(l[2])}, true
		}
	case [3]int32:
		return cube.Pos{int(l[0]), int(l[1]), int(l[2])}, true
	}
	return cube.Pos{}, false
}

// isProjectile reports whether the entity type id is a projectile: its definition has the
// projectile component. Such a type is never a mob, so nothing can target or hurt it as one.
// Runs: anywhere.
func (s *Host) isProjectile(id string) bool {
	_, ok := s.projectileSpec(id, "")
	return ok
}

// savedAsMob reports a projectile's save that has a health attribute, which only mobs have.
// Helix used to load skulls, fireballs and other projectiles it did not list as mobs, and
// saved them back as ones.
func savedAsMob(data map[string]any) bool {
	l, _ := data[nbtkey.Attributes].([]any)
	for _, a := range l {
		if m, ok := a.(map[string]any); ok && m[nbtkey.Name] == attrHealthName {
			return true
		}
	}
	return false
}

// isPotion reports a thrown potion.
func (t *Projectile) isPotion() bool {
	return t.spec.ID == nameSplashPotion || t.spec.ID == nameLingeringPotion
}

// loadProjectile brings back a saved one, still its shooter's (see loadOwner). One that was saved
// as a mob is dropped: its flight is lost, and it would hang where it is or go off there.
func (s *Host) loadProjectile(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity, id string) bool {
	if savedAsMob(saved.Data) {
		return true
	}
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	group := ""
	if id == nameArrow {
		group = savedArrowGroup(saved.Data)
	}
	spec, ok := s.projectileSpec(id, group)
	if !ok {
		return false
	}
	t := &Projectile{s: s, spec: spec, saved: saved.Data, slot: tridentNoSlot, global: savedGlobal(saved.Data)}
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		t.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		t.rot = world.Rotation{Yaw: v[0], HeadYaw: v[0], Pitch: v[1]}
	}
	// BDS's keys: the block it is stuck in, and who may take it.
	if at, ok := savedCubePos(saved.Data[projectileKeyStuckTo]); ok && savedStuck(saved.Data) {
		t.stuck, t.stuckAt = true, at
	}
	t.loadOwner(saved.Data)
	// What Helix saved before.
	if v, isByte := saved.Data[projectileKeyInGround].(uint8); isByte {
		t.stuck = v != 0
	}
	if v, isByte := saved.Data[projectileKeyPickup].(uint8); isByte {
		t.pickup = arrowPickup(v)
	}
	if at, ok := savedCubePos(saved.Data[projectileKeyStuckAt]); ok {
		t.stuckAt = at
	}
	t.loadTrident(saved.Data)
	if v, isShort := saved.Data[projectileKeyPotion].(int16); isShort {
		t.potion = v
	}
	if v, isByte := saved.Data[projectileKeyAux].(uint8); isByte {
		t.aux = v
	}
	if props, isMap := saved.Data[mobKeyProperties].(map[string]any); isMap {
		t.climate, _ = props[propClimate].(string)
	}
	t.entity = r.AddLoadedEntity(at, t.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, t.rot))
	return true
}
