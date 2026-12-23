package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/server/registry"
)

// --- players as the mob runtime sees them ---

// playerActor is a player as a behavior.Actor. Runs: owner of the player's region, which
// is the region of the mobs asking.
type playerActor struct{ p *Player }

func (a playerActor) ID() behavior.ID { return behavior.ID(a.p.entity.UniqueID()) }

func (a playerActor) Pos() behavior.Vec3 { return vec(a.p.feet()) }

func (a playerActor) Box() behavior.Box {
	f := a.p.feet()
	return behavior.Box{
		Min: behavior.Vec3{X: f[0] - playerWidth/2, Y: f[1], Z: f[2] - playerWidth/2},
		Max: behavior.Vec3{X: f[0] + playerWidth/2, Y: f[1] + playerHeight, Z: f[2] + playerWidth/2},
	}
}

func (a playerActor) Eyes() behavior.Vec3 { return vec(a.p.EyePosition()) }

func (a playerActor) Alive() bool { return !a.p.dead() }

func (a playerActor) Removed() bool { return false }

func (a playerActor) Pickable() bool { return !a.p.dead() && !a.p.spectating() }

// Interacts matches BDS: not a spectator,
// dead or not.
func (a playerActor) Interacts() bool { return !a.p.spectating() }

// HasFamily is the is_family test on the player's type_family (player,
// mob), the same families mob filters give players.
func (a playerActor) HasFamily(f string) bool { return f == "player" || f == "mob" }

func (a playerActor) IsMob() bool { return true }

func (a playerActor) IsPlayer() bool { return true }

// Flag is one of the player's actor flags, as other players see them.
func (a playerActor) Flag(n int) bool {
	switch {
	case n < 0:
		return false
	case n < flagsPerSet:
		return uint64(a.p.actorFlags())>>n&1 != 0 //nolint:gosec // a bit set
	}
	return uint64(a.p.actorFlagsTwo())>>(n-flagsPerSet)&1 != 0 //nolint:gosec // a bit set
}

func (a playerActor) Type() string { return registry.Player }

func (a playerActor) GameMode() int { return int(a.p.gameMode) }

func (a playerActor) Riders() []behavior.ID { return nil }

func (a playerActor) Owner() behavior.ID { return behavior.NoID }

func (a playerActor) Team() int { return 0 }

func (a playerActor) Dimension() int { return int(a.p.s.dimensionID(a.p.dim)) }

func (a playerActor) HeadRotation() (pitch, yaw float32) {
	r := a.p.entity.Rotation()
	return r.Pitch, r.HeadYaw
}

func (a playerActor) BodyYaw() float32 { return a.p.entity.Rotation().Yaw }

// Yaw is the player's ActorRotationComponent yaw, which controlled_by_player turns a
// ridden mob towards.
func (a playerActor) Yaw() float32 { return a.p.entity.Rotation().Yaw }

// Vehicle is the mob the player rides, NoID for none or another vehicle.
func (a playerActor) Vehicle() behavior.ID {
	if o, ok := a.p.vehicle.(*Mob); ok {
		return o.m.ID()
	}
	return behavior.NoID
}

func (a playerActor) Invulnerable() bool { return a.p.invulnerable() }

func (a playerActor) HasHealth() bool { return true }

// Health and HasEffect are for the mobs' actor_health and has_mob_effect tests.
func (a playerActor) Health() float32 { return a.p.Health() }

func (a playerActor) HasEffect(id int32) bool {
	_, ok := a.p.Effect(id)
	return ok
}

// InWater and OnGround are for the mobs' in_water and on_ground tests: a drowned hunts a
// player by day only in water.
func (a playerActor) InWater() bool { return a.p.move.inWater }

func (a playerActor) OnGround() bool { return a.p.move.onGround }

func (a playerActor) Targetable() bool { return true }

func (a playerActor) Monster() bool { return false }

// ArmourCoverage is the share of the armour slots that hold something.
func (a playerActor) ArmourCoverage() float32 {
	worn := 0
	for i := range a.p.inventory.armor {
		if !a.p.inventory.armor[i].Empty() {
			worn++
		}
	}
	return float32(worn) / float32(len(a.p.inventory.armor))
}

func (a playerActor) WearsHeadOf(string) bool { return false }

func (a playerActor) Target() behavior.ID { return behavior.NoID }

func (a playerActor) HijacksMount() bool { return false }

func (a playerActor) LastHurtByMob() behavior.ID { return a.p.hurts.by }

func (a playerActor) LastHurtMob() (behavior.ID, int32) { return a.p.hurts.mob, a.p.hurts.stamp }

func (a playerActor) BlocksSpace() bool { return false }

func (a playerActor) AttachPos(loc int) behavior.Vec3 {
	return vec(a.p.AttachPos(AttachPoint(loc))) //nolint:gosec // BDS's actor locations
}

// PosDelta implements mob.MovingActor: the player's last movement, as BDS sets posDelta from
// the client's input.
func (a playerActor) PosDelta() behavior.Vec3 { return vec(a.p.move.velocity) }

// PrevPos implements mob.MovingActor: where the player's feet were before its last movement.
func (a playerActor) PrevPos() behavior.Vec3 { return vec(a.p.feet().Sub(a.p.move.moved)) }

// LeftVehicle implements mob.VehicleLeaver.
func (a playerActor) LeftVehicle() behavior.ID {
	if e := a.p.leftVehicle; e != nil {
		return behavior.ID(e.UniqueID())
	}
	return behavior.NoID
}

// ForgetVehicle implements mob.VehicleLeaver.
func (a playerActor) ForgetVehicle() { a.p.leftVehicle = nil }
