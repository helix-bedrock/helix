package mob

import (
	"encoding/json"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/game/ride"
)

// Riding, as BDS 1.26.60. A mob with minecraft:rideable is a vehicle: Helix's ride package
// keeps its seats, as it does for minecarts and boats, and both players and mobs sit in
// them. A riding mob does not move by itself (BDS's movement systems leave out entities
// with a PassengerComponent): its vehicle puts it in its seat after the vehicle's own move,
// in Apply. The engine shows links and lands riders that get off (RideHooks).

// flagRiding is the actor flag of an entity in a seat.
const flagRiding = protocol.EntityDataFlagRiding

// flagRotationLockedToVehicle is minecraft:rotation_locked_to_vehicle's flag: the rider
// faces where its vehicle faces.
const flagRotationLockedToVehicle = protocol.EntityDataFlagRotationLockedToVehicle

// The vehicle's riding rules: dismount_mode's names.
const (
	dismountOnTopCenter = "on_top_center"
	dismountLookDir     = "look_direction"
)

// RideHooks is what an engine with riding implements on its Hooks. Runs: Apply.
type RideHooks interface {
	// Linked tells those who see the vehicle that the rider with the ID got on or off.
	Linked(vehicle *Mob, rider behavior.ID, on bool)
	// Landed puts a mob that got off where BDS's ExitVehicleSystem lands it.
	Landed(vehicle, rider *Mob)
	// EjectPlayer takes the player with the ID off the vehicle and lands it.
	EjectPlayer(vehicle *Mob, rider behavior.ID)
	// SpawnRider spawns a mob of the type at the vehicle, starting with the event (none
	// when empty), as minecraft:addrider does; nil when it could not.
	SpawnRider(vehicle *Mob, typ, event string) *Mob
}

// PlayerMountHooks is what an engine whose players carry mobs (parrots on their shoulders)
// implements on its Hooks. A player keeps those seats itself, as the ride package's
// Vehicle, and places its riders after its own move.
type PlayerMountHooks interface {
	// AcceptsPlayerRider is the player's canAddPassenger for the mob. Runs: the think phase
	// too, so it only reads.
	AcceptsPlayerRider(rider *Mob, player behavior.ID) bool
	// MountPlayer seats the mob on the player and shows the link; false when it could not.
	// Runs: Apply.
	MountPlayer(rider *Mob, player behavior.ID) bool
	// DismountPlayer takes the mob out of the player's seats and shows the link gone. Runs:
	// Apply, or the region's goroutine.
	DismountPlayer(rider *Mob, player behavior.ID)
}

// riding is a mob's riding state.
type riding struct {
	// rules and seats are the mob's own vehicle, nil seats without minecraft:rideable.
	rules ride.Rules
	seats *ride.Vehicle
	// riders are the IDs of who sits in the seats, kept with them.
	riders []behavior.ID
	// vehicle is what the mob rides, NoID for nothing; onPlayer is set when it is a player.
	vehicle  behavior.ID
	onPlayer bool
	// left is the vehicle the mob last got off while the two still touch, NoID for none: BDS's
	// previous vehicle, which neither pushes nor picks up the mob until they part.
	left behavior.ID
	// ridersQueued is minecraft:addrider waiting for the mob to be in the world (SeatRiders), at
	// the latest for its first think.
	ridersQueued bool
	// mountPath is find_mount's path to its mount.
	mountPath *path.Path
	// driven is set while a player's client moves the mob (a ridden horse); the mob then
	// skips its own move for the tick.
	driven bool
	// addRiders is set until minecraft:addrider's riders were spawned; a loaded mob does
	// not spawn them again.
	addRiders bool
	// loaded are the riders of the mob's save still to get on: each does once it is in
	// the region.
	loaded []behavior.ID
}

// Seats is the mob's vehicle, nil when it has no minecraft:rideable. Runs: the region's
// goroutine, outside the think phase.
func (m *Mob) Seats() *ride.Vehicle { return m.ride.seats }

// RideID implements ride.Rider.
func (m *Mob) RideID() int64 { return int64(m.id) }

// RideBody implements ride.Rider: a mob's position is its feet.
func (m *Mob) RideBody() ride.Body {
	b := ride.Body{Width: m.body.Width, Height: m.body.Height, Families: m.families}
	if !m.flags.Has(behavior.FlagBaby) {
		b.RidingOffset = m.class.adultSeat
	}
	return b
}

// adultSeatOffset is how much lower than its seat an adult of these types sits: the zombies,
// skeletons, piglins and illagers that BDS gives the offset.
const adultSeatOffset = -0.5

// Riders implements behavior.Actor.
func (m *Mob) Riders() []behavior.ID { return m.ride.riders }

// Vehicle implements behavior.Actor.
func (m *Mob) Vehicle() behavior.ID { return m.ride.vehicle }

// flagServerDismount tells clients that only the server says when a rider leaves, and where it goes: with every
// dismount_mode but the usual one. Measured on BDS 1.26.70.
const flagServerDismount = protocol.EntityDataFlagDoesServerAuthOnlyDismount

// readRideable builds the mob's seats from minecraft:rideable, keeping who sits in them.
func (m *Mob) readRideable() {
	if m.states == nil || m.states.Rideable == nil {
		if m.ride.seats != nil && len(m.ride.seats.Riders()) > 0 {
			m.do(op{kind: opEjectRiders})
		}
		m.ride.seats = nil
		m.SetFlag(flagServerDismount, false)
		return
	}
	rideRules(m.states.Rideable.Config(), &m.ride.rules)
	m.SetFlag(flagServerDismount, m.ride.rules.Dismount != ride.DismountDefault)
	if m.ride.seats == nil {
		m.ride.seats = ride.New(&m.ride.rules)
	}
	m.ride.seats.SetScale(m.scale)
	if m.ride.addRiders && m.states.AddRider != nil {
		m.ride.addRiders = false
		// A mob read before it is in the world (a spawner's, a spawn egg's) gets its riders
		// at its first think, when the engine can place them.
		if !m.thinking {
			m.ride.ridersQueued = true
			return
		}
		m.do(op{kind: opAddRiders})
	}
}

// RideRules turns minecraft:rideable into the ride package's rules, for a vehicle the
// engine keeps itself (a player's shoulders).
func RideRules(c state.RideableConfig, r *ride.Rules) { rideRules(c, r) }

// rideRules turns minecraft:rideable into the ride package's rules.
func rideRules(c state.RideableConfig, r *ride.Rules) {
	r.SeatCount, r.ControllingSeat = int(c.SeatCount), int(c.ControllingSeat)
	r.CrouchingSkipInteract, r.RiderCanInteract, r.PullIn = c.CrouchingSkipInteract, c.RiderCanInteract, c.PullInEntities
	r.MaxWidth, r.Families = c.PassengerMaxWidth, c.FamilyTypes
	switch c.DismountMode {
	case dismountOnTopCenter:
		r.Dismount = ride.DismountOnTopCenter
	case dismountLookDir:
		r.Dismount = ride.DismountLookDirection
	default:
		r.Dismount = ride.DismountDefault
	}
	r.Seats = r.Seats[:0]
	for _, s := range c.Seats {
		seat := ride.Seat{
			Position:  mgl32.Vec3{s.Position.X, s.Position.Y, s.Position.Z},
			MinRiders: int(s.MinRiderCount), MaxRiders: int(s.MaxRiderCount),
			LockRotation: s.LockRiderRotation != state.NoRotationLock,
		}
		// Without max_rider_count the seat is in use up to a full vehicle.
		if seat.MaxRiders == 0 {
			seat.MaxRiders = r.SeatCount
		}
		if seat.LockRotation {
			seat.LockDegrees = s.LockRiderRotation
		}
		// rotate_rider_by may be Molang; only a number is read so far.
		var by float32
		if len(s.RotateRiderBy) > 0 && json.Unmarshal(s.RotateRiderBy, &by) == nil {
			seat.Rotates, seat.RotateBy = true, by
		}
		r.Seats = append(r.Seats, seat)
	}
}

// ridersChanged copies the seats' riders into their IDs.
func (m *Mob) ridersChanged() {
	m.ride.riders = m.ride.riders[:0]
	if m.ride.seats == nil {
		return
	}
	for _, r := range m.ride.seats.Riders() {
		m.ride.riders = append(m.ride.riders, behavior.ID(r.RideID()))
	}
}

// AddRider seats a rider the engine puts on the mob (a player), as canAddPassenger allows.
// Runs: the region's goroutine, outside the think phase.
func (m *Mob) AddRider(r ride.Rider, a behavior.Actor) bool {
	if !m.CanAddRider(r, a) || !m.ride.seats.Add(r) {
		return false
	}
	m.ridersChanged()
	m.riderTrigger(m.states.Rideable.Config().OnRiderEnter)
	return true
}

// CanAddRider reports whether AddRider would seat r, whose actor is a, now: the mob is
// rideable, lets a on and has a seat r fits. Runs: the region's goroutine, outside the think
// phase.
func (m *Mob) CanAddRider(r ride.Rider, a behavior.Actor) bool {
	return m.ride.seats != nil && m.states != nil && m.states.Rideable != nil && m.stateEnv.Self != nil &&
		m.states.Rideable.CanAddPassenger(&m.stateEnv, a) && m.ride.seats.CanAdd(r)
}

// RemoveRider takes a rider the engine seated off. Runs: the region's goroutine, outside
// the think phase.
func (m *Mob) RemoveRider(r ride.Rider) {
	if m.ride.seats == nil || !m.ride.seats.Remove(r) {
		return
	}
	m.ridersChanged()
	if m.states != nil && m.states.Rideable != nil {
		m.riderTrigger(m.states.Rideable.Config().OnRiderExit)
	}
}

// riderTrigger fires on_rider_enter or on_rider_exit on the vehicle.
func (m *Mob) riderTrigger(t *definition.Trigger) {
	if t != nil {
		m.Trigger(t, m.tester(nil), nil)
	}
}

// Driven moves the mob where the client of the player steering it put it, as BDS takes a
// client-predicted horse's place, and keeps the mob's own move off this tick. Runs: the
// region's goroutine, outside the think phase.
func (m *Mob) Driven(pos behavior.Vec3, yaw float32) {
	m.ride.driven = true
	m.standLanded(pos.Y - m.body.Pos.Y)
	m.body.PrevPos = m.body.Pos
	m.body.Pos = pos
	m.body.Box = boxAt(pos, m.body.Width, m.body.Height)
	m.body.Vel = behavior.Vec3{}
	m.body.FallDistance = 0
	m.yaw, m.bodyYaw, m.headYaw = yaw, yaw, yaw
}

// ridingStill reports that the mob does not move by itself this tick: it rides something,
// or a player's client moves it.
func (m *Mob) ridingStill() bool {
	if m.ride.driven {
		m.ride.driven = false
		return true
	}
	return m.ride.vehicle != behavior.NoID
}

// StartRiding implements behavior.MountSeeker: the mob gets on at Apply.
func (m *Mob) StartRiding(mount behavior.ID) { m.do(op{kind: opStartRiding, id: mount}) }

// GiveUpRiding implements behavior.MountSeeker: the mob gets off at Apply.
func (m *Mob) GiveUpRiding() { m.do(op{kind: opStopRiding}) }

// DismountPassengers implements behavior.Mob: every rider gets off at Apply.
func (m *Mob) DismountPassengers() { m.do(op{kind: opEjectRiders}) }

// AcceptsRider implements behavior.MountSeeker: the mount's canAddPassenger for the mob, from
// its snapshot.
func (m *Mob) AcceptsRider(mount behavior.ID) bool {
	v := m.rt.Env.Mob(m.v.r, mount)
	if v == nil {
		h, ok := m.hooks.(PlayerMountHooks)
		return ok && h.AcceptsPlayerRider(m, mount)
	}
	s := v.Snapshot()
	if !s.alive || !s.rideable || s.id == m.id || len(s.riders) >= s.seatCount || slices.Contains(s.riders, m.id) {
		return false
	}
	if len(s.rideFamilies) == 0 {
		return true
	}
	for _, f := range s.rideFamilies {
		if slices.Contains(m.families, f) {
			return true
		}
	}
	return false
}

// CanRide implements behavior.MountSeeker: BDS 1.26.60 asks the mount's rideable
// component, its canAddPassenger and the passenger_max_width fit.
func (m *Mob) CanRide(mount behavior.ID) bool {
	if !m.AcceptsRider(mount) {
		return false
	}
	v := m.rt.Env.Mob(m.v.r, mount)
	if v == nil {
		return true
	}
	s := v.Snapshot()
	return s.rideMaxWidth == 0 || s.rideMaxWidth > m.body.Width
}

// ActorSleeping implements behavior.MountSeeker.
func (m *Mob) ActorSleeping(id behavior.ID) bool {
	a := m.rt.Env.Actor(m.v.r, id)
	return a != nil && a.Flag(behavior.FlagSleeping)
}

// ActorWet implements behavior.MountSeeker: another mob was in water last tick.
func (m *Mob) ActorWet(id behavior.ID) bool {
	v := m.rt.Env.Mob(m.v.r, id)
	return v != nil && v.Snapshot().inWater
}

// PathToActor implements behavior.MountSeeker: a path to the actor, kept for FollowPath.
func (m *Mob) PathToActor(a behavior.Actor) (ok, complete bool) {
	if m.nv == nil || a == nil {
		m.ride.mountPath = nil
		return false, false
	}
	nm := m.navMob()
	p := m.nv.CreatePathToMob(&nm, pathfinder{m}, m.pathTarget(a), storedPos(a))
	m.ride.mountPath = p
	return p != nil, p != nil && p.Status == path.StatusComplete
}

// FollowPath implements behavior.MountSeeker.
func (m *Mob) FollowPath(speed float32) {
	if m.nv == nil || m.ride.mountPath == nil {
		return
	}
	nm := m.navMob()
	m.nv.Follow(pathWorld{&m.v}, &nm, m.ride.mountPath, speed)
	m.ride.mountPath = nil
}

// runRideOp does a riding op at Apply.
func (m *Mob) runRideOp(o *op) {
	if o.kind == opAddRiders {
		m.spawnRiders()
		return
	}
	switch o.kind {
	case opStartRiding:
		if v := m.rt.Env.Mob(m.v.r, o.id); v != nil {
			m.startRiding(v)
		} else {
			m.startRidingPlayer(o.id)
		}
	case opStopRiding:
		m.stopRiding(true)
	case opEjectRiders:
		m.ejectRiders()
	}
}

// RidersWaiting reports that minecraft:addrider's riders are still to be spawned. Runs: owner.
func (m *Mob) RidersWaiting() bool { return m.ride.ridersQueued }

// SeatRiders spawns the riders that wait (RidersWaiting) and seats them. The mob must be in its
// region. Runs: owner, outside the think phase.
func (m *Mob) SeatRiders() {
	m.ride.ridersQueued = false
	m.spawnRiders()
}

// spawnRiders is minecraft:addrider (as in BDS): each rider
// is spawned at the mob, with its event, and gets on.
func (m *Mob) spawnRiders() {
	h, ok := m.hooks.(RideHooks)
	if !ok || m.states == nil || m.states.AddRider == nil || m.Dead() {
		return
	}
	for _, r := range m.states.AddRider.Riders {
		if c := h.SpawnRider(m, ns(r.EntityType), r.SpawnEvent); c != nil {
			c.startRiding(m)
		}
	}
}

// startRiding puts the mob in a seat of v, as canAddPassenger allows.
func (m *Mob) startRiding(v *Mob) {
	if v == nil || v == m || m.ride.vehicle != behavior.NoID || m.Dead() || v.Dead() {
		return
	}
	if !v.AddRider(m, m) {
		return
	}
	m.ride.vehicle = v.id
	m.SetFlag(flagRiding, true)
	m.body.Vel = behavior.Vec3{}
	m.body.FallDistance = 0
	if m.nv != nil {
		nm := m.navMob()
		m.nv.Stop(&nm)
	}
	if h, ok := m.hooks.(RideHooks); ok {
		h.Linked(v, m.id, true)
	}
	v.placeRiders()
}

// Ride puts the mob on v at once, off what it rode before; false, with nothing changed, when v
// does not take it. Both must be in the same region. Runs: the region's goroutine, outside the
// think phase.
func (m *Mob) Ride(v *Mob) bool {
	if v == m || m.Dead() || v.Dead() || !v.CanAddRider(m, m) {
		return false
	}
	m.stopRiding(false)
	m.startRiding(v)
	return m.ride.vehicle == v.id
}

// GetOff takes the mob off what it rides and lands it beside. Runs: the region's goroutine,
// outside the think phase.
func (m *Mob) GetOff() { m.stopRiding(true) }

// stopRiding takes the mob off what it rides; land puts it where riders get off.
func (m *Mob) stopRiding(land bool) {
	if m.ride.vehicle == behavior.NoID {
		return
	}
	id := m.ride.vehicle
	v := m.rt.Env.Mob(m.v.r, id)
	m.ride.vehicle, m.ride.onPlayer, m.ride.left = behavior.NoID, false, id
	m.SetFlag(flagRiding, false)
	m.SetSeat(ride.SeatData{})
	if v == nil {
		if h, ok := m.hooks.(PlayerMountHooks); ok {
			h.DismountPlayer(m, id)
		}
		return
	}
	v.RemoveRider(m)
	h, ok := m.hooks.(RideHooks)
	if !ok {
		return
	}
	h.Linked(v, m.id, false)
	if land {
		h.Landed(v, m)
	}
}

// startRidingPlayer puts the mob on the player with the ID, as the player's
// canAddPassenger allows.
func (m *Mob) startRidingPlayer(player behavior.ID) bool {
	h, ok := m.hooks.(PlayerMountHooks)
	if !ok || m.ride.vehicle != behavior.NoID || m.Dead() || !h.MountPlayer(m, player) {
		return false
	}
	m.ride.vehicle, m.ride.onPlayer = player, true
	m.SetFlag(flagRiding, true)
	m.body.Vel = behavior.Vec3{}
	m.body.FallDistance = 0
	if m.nv != nil {
		nm := m.navMob()
		m.nv.Stop(&nm)
	}
	return true
}

// RidePlayer puts the mob on the player with the ID (a parrot coming back to the shoulder
// a save named), as the player's canAddPassenger allows. Runs: the region's goroutine,
// outside the think phase.
func (m *Mob) RidePlayer(player behavior.ID) bool { return m.startRidingPlayer(player) }

// RideVehicle marks the mob as riding a vehicle the engine keeps itself, a boat or a
// minecart that pulled it in. The engine has already given it a seat, and places it each
// tick with SeatedAt. Runs: the region's goroutine, outside the think phase.
func (m *Mob) RideVehicle(id behavior.ID) bool {
	if m.ride.vehicle != behavior.NoID || m.Dead() {
		return false
	}
	m.ride.vehicle, m.ride.onPlayer = id, false
	m.SetFlag(flagRiding, true)
	m.body.Vel = behavior.Vec3{}
	m.body.FallDistance = 0
	if m.nv != nil {
		nm := m.navMob()
		m.nv.Stop(&nm)
	}
	return true
}

// SeatedAt puts a mob that rides an engine vehicle in its seat at pos. Runs: the region's
// goroutine, outside the think phase.
func (m *Mob) SeatedAt(pos behavior.Vec3) {
	m.body.PrevPos = m.body.Pos
	m.body.Pos = pos
	m.body.Box = boxAt(pos, m.body.Width, m.body.Height)
	m.body.Vel = behavior.Vec3{}
	m.body.FallDistance = 0
}

// StopRiding takes the mob off what it rides, where it is. Runs: the region's goroutine,
// outside the think phase.
func (m *Mob) StopRiding() { m.stopRiding(false) }

// Seated puts a mob that rides a player in its seat, at pos facing yaw, as the player's
// positionPassenger does after its move. Runs: the region's goroutine, outside the think
// phase.
func (m *Mob) Seated(pos behavior.Vec3, yaw float32) {
	// As BDS: a shoulder rider's head faces where the player faces, its body yaw stays, and it
	// is moving while the player moves it (a client stops a parrot's dance then).
	dx, dz := pos.X-m.body.Pos.X, pos.Z-m.body.Pos.Z
	m.SetFlag(flagMoving, dx*dx+dz*dz > seatMovingSq)
	m.headYaw, m.pitch = yaw, 0
	m.body.PrevPos = m.body.Pos
	m.body.Pos = pos
	m.body.Box = boxAt(pos, m.body.Width, m.body.Height)
	m.body.Vel = behavior.Vec3{}
	m.body.FallDistance = 0
	if m.flags.Has(flagRotationLockedToVehicle) {
		m.yaw, m.bodyYaw = yaw, yaw
	}
}

// ejectRiders takes every rider off, last first, as BDS.
func (m *Mob) ejectRiders() {
	if m.ride.seats == nil {
		return
	}
	all := m.ride.seats.Riders()
	for i := len(all) - 1; i >= 0; i-- {
		switch r := all[i].(type) {
		case *Mob:
			r.stopRiding(true)
		default:
			if h, ok := m.hooks.(RideHooks); ok {
				h.EjectPlayer(m, behavior.ID(r.RideID()))
			}
		}
	}
}

// Unlink takes the mob off its vehicle and its riders off it, without landing it: it is
// leaving the world. Runs: the region's goroutine, outside the think phase.
func (m *Mob) Unlink() {
	m.stopRiding(false)
	m.ejectRiders()
}

// SavedRiders are the riders the mob's save lists, in seat order, as BDS
// writes its LinksTag. Runs: the region's goroutine, outside the
// think phase.
func (m *Mob) SavedRiders() []behavior.ID { return m.ride.riders }

// LoadRiders keeps the riders of the mob's save: each gets on
// once it is in the region, in the order saved. Runs: before the mob first ticks.
func (m *Mob) LoadRiders(ids []behavior.ID) { m.ride.loaded = append(m.ride.loaded[:0], ids...) }

// seatLoaded seats the saved riders that are in the region now.
func (m *Mob) seatLoaded() {
	if len(m.ride.loaded) == 0 || m.v.r == nil || m.Dead() {
		return
	}
	left := m.ride.loaded[:0]
	for _, id := range m.ride.loaded {
		if r := m.rt.Env.Mob(m.v.r, id); r != nil {
			r.startRiding(m)
			continue
		}
		left = append(left, id)
	}
	m.ride.loaded = left
}

// tickRiders is the vehicle's part of Apply: saved riders that came in get on, a dead
// vehicle lets everyone off, and mob riders that are gone leave their seats; the others sit
// where their seats are now.
func (m *Mob) tickRiders() {
	m.seatLoaded()
	if m.ride.seats == nil || len(m.ride.seats.Riders()) == 0 {
		return
	}
	if m.Dead() {
		m.ejectRiders()
		return
	}
	all := m.ride.seats.Riders()
	for i := len(all) - 1; i >= 0; i-- {
		// A rider spawned this tick has not ticked yet and knows no region.
		if r, ok := all[i].(*Mob); ok && (r.Dead() || r.v.r != nil && r.v.r != m.v.r) {
			r.stopRiding(false)
		}
	}
	m.placeRiders()
}

// placeRiders puts each mob rider in its seat, turned with the vehicle when its rotation is
// locked to it (BDS's positionPassenger after the vehicle's move).
func (m *Mob) placeRiders() {
	at := mgl32.Vec3{m.body.Pos.X, m.body.Pos.Y, m.body.Pos.Z}
	for _, rr := range m.ride.seats.Riders() {
		r, ok := rr.(*Mob)
		if !ok {
			continue
		}
		seat := m.ride.seats.Data(r)
		r.SetSeat(seat)
		p := ride.Position(at, m.yaw, seat.Offset)
		r.body.PrevPos = r.body.Pos
		r.body.Pos = behavior.Vec3{X: p[0], Y: p[1], Z: p[2]}
		r.body.Box = boxAt(r.body.Pos, r.body.Width, r.body.Height)
		r.body.Vel = behavior.Vec3{}
		r.body.FallDistance = 0
		if r.flags.Has(flagRotationLockedToVehicle) {
			r.yaw, r.bodyYaw = m.yaw, m.yaw
		}
	}
}

// flagMoving is the actor flag of a moving mob.
const flagMoving = protocol.EntityDataFlagMoving

// seatMovingSq is the square of how far a mob must move in a tick (a seat carrying it
// included) to count as moving. Helix's own threshold: the capture of BDS showed the flag follow the
// player's steps but not where BDS draws the line.
const seatMovingSq = 0.01 * 0.01

// The actor data keys of a rider's seat.
const (
	dataSeatOffset      = protocol.EntityDataKeySeatOffset
	dataSeatLock        = protocol.EntityDataKeySeatLockPassengerRotation
	dataSeatLockDegrees = protocol.EntityDataKeySeatLockPassengerRotationDegrees
	dataSeatRotates     = protocol.EntityDataKeySeatRotationOffset
	dataSeatRotateBy    = protocol.EntityDataKeySeatRotationOffsetDegrees
)

// SetSeat is the rider's seat as actor data, which BDS's server seat system writes for
// every rider: the client puts the rider there from its vehicle. Runs: the region's
// goroutine, outside the think phase.
func (m *Mob) SetSeat(s ride.SeatData) {
	m.setData(dataSeatOffset, s.Offset)
	m.setData(dataSeatLock, flagByte(s.Lock))
	m.setData(dataSeatLockDegrees, s.LockDegrees)
	m.setData(dataSeatRotates, flagByte(s.Rotates))
	m.setData(dataSeatRotateBy, s.RotateBy)
}

// flagByte is a flag as actor data writes it.
func flagByte(on bool) uint8 {
	if on {
		return 1
	}
	return 0
}
