package mob

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/path"
)

// The mob as the goals see it: behavior.Actor, Mob, Targeter, Attacker and Creeper. Parts the
// minimal hookup does not have yet (riding, leashes, homes, effects, items) answer as a mob
// without them.

// ID is the entity's unique ID.
func (m *Mob) ID() behavior.ID { return m.id }

// RuntimeID is the ID clients know the mob by.
func (m *Mob) RuntimeID() uint64 { return m.rid }

// Pos is the entity's position.
func (m *Mob) Pos() behavior.Vec3 { return m.body.Pos }

// Box is the entity's collision box.
func (m *Mob) Box() behavior.Box { return m.body.Box }

// BaseBox is the collision box the mob's type gives it where it stands, before any event or
// scale: the space it needs to spawn.
func (m *Mob) BaseBox() behavior.Box {
	w, h := m.body.Width, m.body.Height
	if def := m.Definition(); def != nil {
		var o component.Object
		if raw, ok := def.Components[component.CollisionBoxName]; ok && json.Unmarshal(raw, &o) == nil {
			w, h = new(component.Context).CollisionBoxConfig(o).Size()
		}
	}
	return boxAt(m.body.Pos, w, h)
}

// Obstructed reports whether b meets the shape of a block or of an entity as solid as one.
func (m *Mob) Obstructed(b behavior.Box) bool { return goalWorld{&m.v}.BoxCollides(b) }

// FallDistance is how many blocks the mob has fallen since it last stood, was in water or was
// held.
func (m *Mob) FallDistance() float32 { return m.body.FallDistance }

// Alive reports that the entity is not removed and has health left.
func (m *Mob) Alive() bool { return !m.Dead() }

// Removed reports that the entity is being removed.
func (m *Mob) Removed() bool { return m.despawned }

// Pickable is false for entities goals must skip.
func (m *Mob) Pickable() bool { return !m.Dead() }

// Interacts matches BDS, true for every
// mob, dead or not.
func (m *Mob) Interacts() bool { return true }

// IsMob reports that the entity is a mob (player or AI mob).
func (m *Mob) IsMob() bool { return true }

// IsPlayer reports that the entity is a player.
func (m *Mob) IsPlayer() bool { return false }

// Flag reports whether the entity has an actor flag.
func (m *Mob) Flag(n int) bool { return m.flags.Has(n) }

// GameMode is the player's game mode, or -1 for other entities.
func (m *Mob) GameMode() int { return -1 }

// Team is the entity's team, 0 for none.
func (m *Mob) Team() int { return 0 }

// HeadRotation is the head pitch and yaw in degrees.
func (m *Mob) HeadRotation() (pitch, yaw float32) { return m.pitch, m.headYaw }

// BodyYaw is the body rotation in degrees.
func (m *Mob) BodyYaw() float32 { return m.bodyYaw }

// Invulnerable reports the creative invulnerable ability.
func (m *Mob) Invulnerable() bool { return false }

// HasHealth reports that the entity has a health attribute.
func (m *Mob) HasHealth() bool { return true }

// Targetable is false for entities that cannot be targeted.
func (m *Mob) Targetable() bool { return !m.flags.Has(behavior.FlagCannotTarget) }

// Monster reports the hostile-kind component that peaceful removes.
func (m *Mob) Monster() bool { return m.monster }

// ArmourCoverage is the share of armour slots that are filled, 0 to 1.
func (m *Mob) ArmourCoverage() float32 { return 0 }

// WearsHeadOf reports a player wearing the head of the mob type.
func (m *Mob) WearsHeadOf(string) bool { return false }

// Target is the entity's target, NoID for none.
func (m *Mob) Target() behavior.ID { return m.target }

// HijacksMount reports a rider that steers its mount itself.
func (m *Mob) HijacksMount() bool { return false }

// LastHurtByMob is the mob that last hurt this entity, NoID for none.
func (m *Mob) LastHurtByMob() behavior.ID { return m.lastHurtBy }

// LastHurtByPlayer is the player that last hurt the mob, NoID for none.
func (m *Mob) LastHurtByPlayer() behavior.ID { return m.lastHurtByPlayer }

// LastHurtMob is the mob this entity last hurt and the time stamp of that hit, which changes with every hit.
func (m *Mob) LastHurtMob() (behavior.ID, int32) { return m.lastHurtMob, m.lastHurtStamp }

// BlocksSpace reports that nothing can teleport into the entity (boats, shulkers).
func (m *Mob) BlocksSpace() bool { return false }

// The points on a mob that sounds, aims, drops and game events start from, by BDS's numbers.
const (
	// attachFeet is the mob's position.
	attachFeet = 0
	// attachBody is the middle of its box.
	attachBody = 1
	// attachWeapon is the middle of its box too.
	attachWeapon = 2
	// attachHead is its head point (Head): ambient sounds, rams and block looks.
	attachHead = 3
	// attachDrop is ahead of and below the head: where shared items are thrown from.
	attachDrop = 4
	// attachBreathing is what it breathes with.
	attachBreathing = 7
	// attachMouth is where the eat game event is posted: a mob's is its eyes.
	attachMouth = 8
)

// AttachPos matches BDS's attach point for a location: feet at the position (mobs have no
// height offset), body and weapon at the box centre, head and breathing at their offsets
// (bodyPointsOf), drop ahead of and below the head
// (share.go), the rest at the eyes.
func (m *Mob) AttachPos(loc int) behavior.Vec3 {
	switch loc {
	case attachFeet:
		return m.body.Pos
	case attachBody, attachWeapon:
		b := m.body.Box
		return behavior.Vec3{X: (b.Max.X-b.Min.X)*0.5 + b.Min.X, Y: (b.Max.Y-b.Min.Y)*0.5 + b.Min.Y, Z: (b.Max.Z-b.Min.Z)*0.5 + b.Min.Z}
	case attachHead:
		return m.Head()
	case attachBreathing:
		return m.breathing()
	case attachDrop:
		return m.dropPos()
	}
	return m.Eyes()
}

// BodyCentre is the middle of the mob's box, where a transformation and its armour are heard.
func (m *Mob) BodyCentre() behavior.Vec3 { return m.AttachPos(attachBody) }

// Dimension is the ID of the mob's dimension.
func (m *Mob) Dimension() int {
	if m.v.r == nil {
		return 0
	}
	return int(m.rt.Env.DimensionID(m.v.r.Dimension()))
}

// Nav is the mob's navigation, nil without a navigation component.
func (m *Mob) Nav() behavior.Navigator {
	if m.nv == nil {
		return nil
	}
	return &m.navigate
}

// SetFlag sets an actor flag and tells those who see the mob when it changed.
func (m *Mob) SetFlag(n int, on bool) {
	if m.flags.Has(n) == on {
		return
	}
	m.flags.Set(n, on)
	m.traceFlag(n, on)
	m.flagsChanged()
}

// SetPanicking implements behavior.Mob.
func (m *Mob) SetPanicking(on bool) { m.panicking = on }

// WalkTargetValue matches BDS for the mob's C++ class (behavior.WalkTarget):
// how much random strolling, panic and the spawner like p. Runs: the mob's tick.
func (m *Mob) WalkTargetValue(p behavior.Pos) float32 {
	return behavior.WalkTarget(m.walk, &m.rt.Walk, goalWorld{&m.v}, p, m.FireImmune())
}

// LookAt points the look control at p unless a goal already did this tick.
func (m *Mob) LookAt(p behavior.Vec3, yawMax, pitchMax float32) {
	if m.lookSet {
		return
	}
	m.lookSet = true
	m.look.Has, m.look.Pos, m.look.YawSpeed, m.look.PitchSpeed = true, p, yawMax, pitchMax
}

// LookBusy reports a look request made earlier this tick.
func (m *Mob) LookBusy() bool { return m.lookSet }

// MaxHeadXRot is how far the head turns up or down, in degrees.
func (m *Mob) MaxHeadXRot() float32 { return 40 }

// LastHurtBy is the entity that last hurt the mob and the tick it did.
func (m *Mob) LastHurtBy() (behavior.ID, uint64) { return m.lastHurtBy, m.lastHurtTick }

// ClearLastHurtBy forgets the entity that last hurt the mob.
func (m *Mob) ClearLastHurtBy() { m.lastHurtBy = behavior.NoID }

// LastDamageCause is the cause of the last damage, -1 for none.
func (m *Mob) LastDamageCause() int { return m.lastCause }

// PlaySound plays a sound at the mob's eyes.
func (m *Mob) PlaySound(sound int) {
	if sound != behavior.NoSound {
		m.do(op{kind: opSound, n: int32(sound), at: m.Eyes()}) //nolint:gosec // sound IDs fit
	}
}

// PlaySoundAt plays a sound at p.
func (m *Mob) PlaySoundAt(sound int, p behavior.Vec3) {
	if sound != behavior.NoSound {
		m.do(op{kind: opSound, n: int32(sound), at: p}) //nolint:gosec // sound IDs fit
	}
}

// plainSound plays the level sound event with a name at p, naming no mob.
func (m *Mob) plainSound(name string, p behavior.Vec3) {
	m.do(op{kind: opPlainSound, name: name, at: p})
}

// playSoundNamed plays the level sound event with a name at p.
func (m *Mob) playSoundNamed(name string, p behavior.Vec3) {
	if n, ok := m.rt.sounds[name]; ok {
		m.PlaySoundAt(n, p)
	}
}

// Event fires a definition event on the mob.
func (m *Mob) Event(name string, other behavior.ID) {
	var o behavior.Actor
	if other != behavior.NoID && m.v.r != nil {
		o = m.rt.Env.Actor(m.v.r, other)
	}
	m.inst.Execute(name, m.tester(o))
}

// Dwelling is the village dwelling the mob is bound to and whether the mob is inside its restriction, when it has one.
func (m *Mob) Dwelling() (behavior.Pos, bool, bool) { return behavior.Pos{}, false, false }

// InLava reports that the mob touches lava where its last move ended: it floats up in it, and stroll
// does not snap to the ground.
func (m *Mob) InLava() bool { return m.body.WasInLava }

// InWater reports that the mob was in water in its last move.
func (m *Mob) InWater() bool { return m.body.WasInWater }

// UnderWater reports the head under water (the float goal's dismount).
func (m *Mob) UnderWater() bool { return m.body.HeadInWater }

// FloatJump asks the jump control for a float jump this tick.
func (m *Mob) FloatJump() { m.jump.Jumping = true }

// WeakenNextJump makes the mob's next liquid jump the weaker one.
func (m *Mob) WeakenNextJump() { m.body.Jump.Pending = true }

// ClientPredictedVehicle is false: the engine takes a client-predicted horse's place
// itself (actor/player/mob_ride.go).
func (m *Mob) ClientPredictedVehicle() bool { return false }

// HeardVibration reports the tick of the last vibration the mob heard, when it heard one.
func (m *Mob) HeardVibration() (uint64, bool) { return m.heardTick, m.hasHeard }

// SetPersistent stops the mob from despawning.
func (m *Mob) SetPersistent() { m.persistent = true }

// OnGround reports that the mob stands on the ground.
func (m *Mob) OnGround() bool { return m.body.OnGround }

// OnFire reports that the mob burns.
func (m *Mob) OnFire() bool { return m.fireTicks > 0 }

// Velocity is the mob's motion in blocks per tick.
func (m *Mob) Velocity() behavior.Vec3 { return m.body.Vel }

// SetVelocity sets the mob's motion in blocks per tick.
func (m *Mob) SetVelocity(v behavior.Vec3) {
	m.traceVel("set", v)
	m.body.Vel = v
}

// NoActionTime is how many ticks ago the mob last did something.
func (m *Mob) NoActionTime() int32 { return m.noActionTime }

// HelmetEmpty reports that nothing is worn in the head slot.
func (m *Mob) HelmetEmpty() bool { return true }

// Speed is the mob's movement speed.
func (m *Mob) Speed() float32 { return m.speedAttr.Value() }

// UnderwaterSpeed is the mob's movement speed under water.
func (m *Mob) UnderwaterSpeed() float32 { return m.underwaterSpeed }

// FollowRange is the follow_range attribute.
func (m *Mob) FollowRange() float32 { return m.followRange.Value() }

// PrevRotation is the mob's pitch and yaw of the last tick.
func (m *Mob) PrevRotation() (pitch, yaw float32) { return m.prevPitch, m.prevYaw }

// Yaw is the mob's yaw, the one swim steering turns.
func (m *Mob) Yaw() float32 { return m.yaw }

// SetYaw sets the mob's yaw.
func (m *Mob) SetYaw(yaw float32) { m.yaw = yaw }

// Breathable reports that the mob breathes.
func (m *Mob) Breathable() bool { return true }

// AirSupply is the mob's air supply, in ticks.
func (m *Mob) AirSupply() int16 { return 300 }

// VerticalCollision reports that the mob's last move hit something above or below.
func (m *Mob) VerticalCollision() bool { return m.body.VerticalCollision }

// Persistent reports that the mob does not despawn.
func (m *Mob) Persistent() bool { return m.persistent }

// OverWater is in water, or water is the first non-air block below.
func (m *Mob) OverWater() bool {
	if m.body.WasInWater {
		return true
	}
	if m.v.r == nil {
		return false
	}
	p := behavior.Pos{X: floor32(m.body.Pos.X), Y: floor32(m.body.Pos.Y) - 1, Z: floor32(m.body.Pos.Z)}
	w := goalWorld{&m.v}
	for ; p.Y > w.MinHeight(); p.Y-- {
		b := w.LiquidBlock(p)
		if b.Material != materialAir {
			return b.Material == materialWater
		}
	}
	return false
}

// Move adds to the mob's move request.
func (m *Mob) Move(v behavior.Vec3) {
	m.traceVel("added", v)
	m.body.Vel.X += v.X
	m.body.Vel.Y += v.Y
	m.body.Vel.Z += v.Z
}

// MoveWanted reports the move control's wanted position.
func (m *Mob) MoveWanted() (wanted, ok bool) { return m.ctl.HasWanted, m.hasMove }

// SetMoveWanted gives the move control a wanted position and speed; without a move control it does nothing.
func (m *Mob) SetMoveWanted(p behavior.Vec3, speed float32) {
	if m.hasMove {
		m.ctl.SetWantedPosition(p, speed)
	}
}

// ClearMoveWanted drops the move control's wanted position.
func (m *Mob) ClearMoveWanted() {
	if m.hasMove {
		m.ctl.ClearWanted()
	}
}

// --- Targeter ---

// CanSee is a clear line from the mob's eyes to the other's eyes.
func (m *Mob) CanSee(a behavior.Actor) bool {
	if m.v.r == nil {
		return false
	}
	return goalWorld{&m.v}.ClearLine(m.Eyes(), a.Eyes())
}

// CanAttack matches BDS as far as the hookup goes: alive, not itself, and not a player
// in creative or spectator.
func (m *Mob) CanAttack(a behavior.Actor) bool {
	if a == nil || !a.Alive() || a.ID() == m.id {
		return false
	}
	if a.IsPlayer() {
		g := a.GameMode()
		if g == behavior.GameModeDefault {
			g = m.rt.Env.DefaultGameMode()
		}
		return g != behavior.GameModeCreative && g != behavior.GameModeSpectator && !a.Invulnerable()
	}
	return true
}

// PlayersTargetable is the level rule that lets mobs target players.
func (m *Mob) PlayersTargetable() bool { return true }

// --- Attacker ---

// HasAttack reports the minecraft:attack component, which melee goals need.
func (m *Mob) HasAttack() bool { return m.hasAttack }

// Ignite sets the target alight. Melee calls it from AttackResult, which runs in Apply.
func (m *Mob) Ignite(id behavior.ID, seconds int32) {
	if m.hooks != nil {
		m.hooks.Ignite(m, id, seconds)
	}
}

// Swing swings the mob's arm.
func (m *Mob) Swing() { m.do(op{kind: opSwing}) }

// Attack hits a with the mob's attack, in Apply when the mob is thinking; then hears the
// result there.
func (m *Mob) Attack(a behavior.Actor, then behavior.AttackResult) {
	m.do(op{kind: opAttack, id: a.ID(), then: then})
}

// --- BlockEater (behavior.eat_block, a sheep growing its wool back) ---

// ActorEvent sends an actor event about the mob; the eat goal's head-down animation.
func (m *Mob) ActorEvent(id, data int32) { m.do(op{kind: opActorEvent, n: id, data: data}) }

// standProbe is how far under its box BDS looks for what a mob stands on.
const standProbe = 0.2

// StandingOn matches BDS: the block
// whose collision meets a flat box 0.2 under the mob's box and reaches highest, of equally high
// ones the one whose middle is nearest the flat box's, else the block the mob is in.
func (m *Mob) StandingOn() behavior.Pos {
	b := m.body.Box
	y := b.Min.Y - standProbe
	probe := path.Box{Min: path.Vec3{X: b.Min.X, Y: y, Z: b.Min.Z}, Max: path.Vec3{X: b.Max.X, Y: y, Z: b.Max.Z}}
	m.standBoxes = physWorld{&m.v}.CollisionBoxes(m.standBoxes[:0], probe)
	cx, cz := (b.Min.X+b.Max.X)/2, (b.Min.Z+b.Max.Z)/2
	at, top, best := m.body.Pos, float32(-math.MaxFloat32), float32(0)
	for _, bx := range m.standBoxes {
		if bx.Max.Y < top {
			continue
		}
		dx, dy, dz := (bx.Min.X+bx.Max.X)/2-cx, (bx.Min.Y+bx.Max.Y)/2-y, (bx.Min.Z+bx.Max.Z)/2-cz
		if d := dx*dx + dy*dy + dz*dz; bx.Max.Y > top || d < best {
			at, top, best = bx.Min, bx.Max.Y, d
		}
	}
	return behavior.Pos{X: floor32(at.X), Y: floor32(at.Y), Z: floor32(at.Z)}
}

// --- Creeper ---

// SwellDir is which way the mob swells.
func (m *Mob) SwellDir() int32 { return m.swell.Dir }

// SetSwellDir sets which way the mob swells.
func (m *Mob) SetSwellDir(d int32) { m.swell.Dir = d }

// The parts of a mob the goals ask for at runtime; a missing method would silently drop
// every goal that needs it.
var (
	_ behavior.Attacker = (*Mob)(nil)
	_ behavior.Creeper  = (*Mob)(nil)
	_ definition.Host   = (*Mob)(nil)
	_ definition.Tester = tester{}
)

// Teleport moves the mob as BDS does: viewers get the move as a teleport
// (TakeTeleport), so they snap the mob to its new place and rotation instead of walking it
// there. A sleeping villager is laid in its bed this way.
func (m *Mob) Teleport(p behavior.Vec3) {
	m.SetPos(p)
	m.teleported = true
}

// TakeTeleport reports whether the mob teleported since the last call, and clears it.
// Runs: apply.
func (m *Mob) TakeTeleport() bool {
	t := m.teleported
	m.teleported = false
	return t
}
