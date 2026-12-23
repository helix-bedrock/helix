package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// VehicleDamageEvent is a boat or a minecart (Vehicle, a *Boat or a *Minecart) about to take a
// hit: from Attacker, or from an explosion with no Attacker. Damage may be changed. Cancel it
// and the vehicle neither shakes nor wears. Runs: the vehicle's region.
type VehicleDamageEvent struct {
	Cancellable
	Region  *world.Region
	Vehicle any
	// Pos is where the vehicle is.
	Pos      mgl32.Vec3
	Attacker *Player
	Damage   float32
}

// OnVehicleDamage listens to boats and minecarts hit.
func OnVehicleDamage(s *Setup, fn func(e *VehicleDamageEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.vehicleDamageEv, fn, p, opts...)
}

// VehicleDestroyEvent is a boat or a minecart (Vehicle) about to break: worn out by hits, or
// hit by Attacker in creative. Cancel it and it stays, worn out, and the next hit asks again.
// Runs: the vehicle's region.
type VehicleDestroyEvent struct {
	Cancellable
	Region  *world.Region
	Vehicle any
	// Pos is where the vehicle is.
	Pos      mgl32.Vec3
	Attacker *Player
}

// OnVehicleDestroy listens to boats and minecarts broken.
func OnVehicleDestroy(s *Setup, fn func(e *VehicleDestroyEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.vehicleDestroyEv, fn, p, opts...)
}

// vehicleDamaged fires the VehicleDamageEvent of v at pos hit for damage by by: the damage to
// take, and false if a listener refused it.
func (s *Host) vehicleDamaged(r *world.Region, v any, pos mgl32.Vec3, damage float32, by *Player) (float32, bool) {
	if s.game == nil || !s.game.vehicleDamageEv.Has() {
		return damage, true
	}
	e := VehicleDamageEvent{Region: r, Vehicle: v, Pos: pos, Attacker: by, Damage: damage}
	s.game.vehicleDamageEv.fire(&e)
	return e.Damage, !e.Cancelled()
}

// vehicleDestroyAllowed fires the VehicleDestroyEvent of v at pos broken by by: false if a
// listener refused it.
func (s *Host) vehicleDestroyAllowed(r *world.Region, v any, pos mgl32.Vec3, by *Player) bool {
	if s.game == nil || !s.game.vehicleDestroyEv.Has() {
		return true
	}
	e := VehicleDestroyEvent{Region: r, Vehicle: v, Pos: pos, Attacker: by}
	s.game.vehicleDestroyEv.fire(&e)
	return !e.Cancelled()
}

// HangingCause is why a painting comes down.
type HangingCause uint8

const (
	// HangingHit is a hit: a player's, or a plugin's Hurt.
	HangingHit HangingCause = iota
	// HangingExplosion is an explosion.
	HangingExplosion
	// HangingNoWall is the wall behind it gone, or a block in its way.
	HangingNoWall
)

// HangingBreakEvent is a painting about to come down for Cause; Player is who hit it, nil
// for none. Cancel it and it stays up: one with no wall asks again on its next look, a few
// seconds later. Runs: the painting's region.
type HangingBreakEvent struct {
	Cancellable
	Region   *world.Region
	Painting *Painting
	// Pos is where the painting is.
	Pos    mgl32.Vec3
	Player *Player
	Cause  HangingCause
}

// OnHangingBreak listens to paintings coming down.
func OnHangingBreak(s *Setup, fn func(e *HangingBreakEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.hangingBreakEv, fn, p, opts...)
}

// HangingPlaceEvent is a player about to hang a painting on Wall, facing Direction (0 south, 1
// west, 2 north, 3 east). Motive is the picture picked from those that fit; a listener may
// change it, and a painting that does not fit comes down on its first look. Cancel it and
// nothing hangs; the painting stays in hand. Runs: the player's region.
type HangingPlaceEvent struct {
	Cancellable
	Player    *Player
	Wall      cube.Pos
	Direction int32
	Motive    Motive
}

// OnHangingPlace listens to players hanging paintings.
func OnHangingPlace(s *Setup, fn func(e *HangingPlaceEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.hangingPlaceEv, fn, p, opts...)
}

// hangingBreakAllowed fires the HangingBreakEvent of o coming down for cause, hit by by: false
// if a listener refused it.
func (s *Host) hangingBreakAllowed(r *world.Region, o *Painting, by *Player, cause HangingCause) bool {
	if s.game == nil || !s.game.hangingBreakEv.Has() {
		return true
	}
	e := HangingBreakEvent{Region: r, Painting: o, Pos: o.entity.Position(), Player: by, Cause: cause}
	s.game.hangingBreakEv.fire(&e)
	return !e.Cancelled()
}

// hangingPlaceAllowed fires the HangingPlaceEvent of the player hanging m on wall facing dir:
// the motive to hang, and false if a listener refused it.
func (p *Player) hangingPlaceAllowed(wall cube.Pos, dir int32, m Motive) (Motive, bool) {
	ev := &p.s.game.hangingPlaceEv
	if !ev.Has() {
		return m, true
	}
	e := HangingPlaceEvent{Player: p, Wall: wall, Direction: dir, Motive: m}
	ev.fire(&e)
	return e.Motive, !e.Cancelled()
}
