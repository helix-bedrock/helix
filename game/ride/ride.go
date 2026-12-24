// Package ride is riding, as BDS 1.26.60 does it for anything with a rideable component:
// who may get on, which seat each rider gets, where a rider sits, what the client is told,
// and where a rider lands on getting off.
//
// It knows nothing of minecarts or players. A vehicle keeps a Vehicle and its rider
// implements Rider, so a minecart, a mob or an entity that makes a block a seat share one
// system. It keeps no global state; a Vehicle belongs to the region its owner ticks in and
// is only touched from there.
//
// API: advanced (may change with Minecraft versions).
package ride

import (
	"math"
	"slices"

	"github.com/helix-bedrock/entity/family"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// DismountMode is rideable's dismount_mode.
type DismountMode int

// BDS's dismount modes. Only DismountDefault has its landing search here so far; the
// others land on top of the vehicle.
const (
	DismountDefault DismountMode = iota
	DismountOnTopCenter
	DismountLookDirection
)

// Seat is one entry of rideable's seats.
type Seat struct {
	// Position is where the seat is from the vehicle's position.
	Position mgl32.Vec3
	// MinRiders and MaxRiders say how many riders the vehicle must have for this seat to
	// be in use. Both zero means always.
	MinRiders, MaxRiders int
	// LockRotation and LockDegrees are lock_rider_rotation.
	LockRotation bool
	LockDegrees  float32
	// Rotates and RotateBy are rotate_rider_by, which BDS may work out from an expression
	// each tick. The vehicle sets the value.
	Rotates  bool
	RotateBy float32
}

// Rules is rideable's definition.
type Rules struct {
	// SeatCount is how many riders fit. ControllingSeat is the seat of who steers it.
	SeatCount, ControllingSeat int
	// CrouchingSkipInteract stops a crouching player getting on. BDS's default is true.
	CrouchingSkipInteract bool
	// RiderCanInteract lets someone on the vehicle use it.
	RiderCanInteract bool
	// PullIn lets the vehicle take those it touches on board.
	PullIn bool
	// MaxWidth is passenger_max_width: 0 is no limit, otherwise a rider must be narrower.
	MaxWidth float32
	// Families is family_types: who may ride. Empty means anyone.
	Families []string
	// Seats are the seats in order.
	Seats []Seat
	// Dismount is how riders get off.
	Dismount DismountMode
	// ExitAbove is the upward one of the three searches ExitVehicleSystemImpl picks from
	// (against the eight places around of): the rider gets up
	// where it sat, standing on the vehicle. Boats land riders this way in BDS.
	ExitAbove bool
}

// Body is what riding needs to know of a rider.
type Body struct {
	// HeightOffset is how far its position is above its feet: 1.62 for a player.
	HeightOffset float32
	// RidingOffset is BDS's offset added to HeightOffset in a seat, -0.4 for a player. A baby
	// does not take it.
	RidingOffset float32
	// RidingHeight replaces HeightOffset in a seat when HasRidingHeight is set, as BDS
	// does for a few mobs.
	RidingHeight    float32
	HasRidingHeight bool
	// Width and Height are its box.
	Width, Height float32
	// Families are its type_family.
	Families []string
}

// Rider is what can sit on a vehicle.
type Rider interface {
	// RideID is its unique actor ID.
	RideID() int64
	// RideBody is its size and family.
	RideBody() Body
}

// Vehicle is the riders of one vehicle.
type Vehicle struct {
	rules  *Rules
	scale  float32
	riders []Rider
}

// New returns a vehicle with no riders, at a scale of 1. The rules are not copied.
func New(rules *Rules) *Vehicle { return &Vehicle{rules: rules, scale: 1} }

// SetScale sets the vehicle's box scale, which seats grow with.
func (v *Vehicle) SetScale(scale float32) { v.scale = scale }

// Rules returns its rules.
func (v *Vehicle) Rules() *Rules { return v.rules }

// Riders returns who rides it, first rider first. The slice must not be changed.
func (v *Vehicle) Riders() []Rider { return v.riders }

// First returns the first rider, nil if there is none.
func (v *Vehicle) First() Rider {
	if len(v.riders) == 0 {
		return nil
	}
	return v.riders[0]
}

// Has says whether r rides it.
func (v *Vehicle) Has(r Rider) bool { return slices.Contains(v.riders, r) }

// Full says whether all its seats are taken.
func (v *Vehicle) Full() bool { return len(v.riders) >= v.rules.SeatCount }

// Fits says whether r is narrow enough for passenger_max_width. As in BDS only a vehicle that takes in what it touches
// and a mob looking for a mount ask it: a rider put on by a command or a save may be wider, and one that grows stays on.
func (v *Vehicle) Fits(r Rider) bool {
	return v.rules.MaxWidth == 0 || v.rules.MaxWidth > r.RideBody().Width
}

// CanAdd reports whether a rider may get on, matching BDS: a seat free, and a rider of the right family. Its width
// is asked apart, by Fits. It does not know whether the rider is on something else; the caller does.
func (v *Vehicle) CanAdd(r Rider) bool {
	if v.Full() || v.Has(r) {
		return false
	}
	body := r.RideBody()
	if len(v.rules.Families) == 0 {
		return true
	}
	for _, f := range body.Families {
		if slices.Contains(v.rules.Families, f) {
			return true
		}
	}
	return false
}

// Add seats a rider and says whether it could. As in BDS, it goes behind the
// others, except a player boarding while the first rider is not one: the player takes the
// front seat, and with it control.
func (v *Vehicle) Add(r Rider) bool {
	if !v.CanAdd(r) {
		return false
	}
	if len(v.riders) > 0 && isPlayer(r) && !isPlayer(v.riders[0]) {
		v.riders = slices.Insert(v.riders, 0, r)
		return true
	}
	v.riders = append(v.riders, r)
	return true
}

// isPlayer reports a rider of the player family.
func isPlayer(r Rider) bool { return slices.Contains(r.RideBody().Families, family.Player) }

// Remove takes a rider off and says whether it was on. Those behind it move up a seat.
func (v *Vehicle) Remove(r Rider) bool {
	i := slices.Index(v.riders, r)
	if i < 0 {
		return false
	}
	v.riders = slices.Delete(v.riders, i, i+1)
	return true
}

// Seat is a rider's seat, matching BDS: of the seats in use with this many riders, the
// one at the rider's place. A rider with no such seat gets the empty seat.
func (v *Vehicle) Seat(r Rider) Seat {
	i := slices.Index(v.riders, r)
	if i < 0 {
		return Seat{}
	}
	return seatFor(v.rules.Seats, len(v.riders), i)
}

func seatFor(seats []Seat, riders, index int) Seat {
	n := 0
	for _, s := range seats {
		if s.MinRiders == 0 && s.MaxRiders == 0 || riders >= s.MinRiders && riders <= s.MaxRiders {
			if n == index {
				return s
			}
			n++
		}
	}
	return Seat{}
}

// SeatOffset is what BDS keeps as a rider's seat offset: the seat, scaled, with the rider's
// own height and riding offset added. A rider's position is above its feet.
func (v *Vehicle) SeatOffset(r Rider) mgl32.Vec3 {
	return offset(v.Seat(r), v.scale, r.RideBody())
}

func offset(s Seat, scale float32, body Body) mgl32.Vec3 {
	height := body.HeightOffset + body.RidingOffset
	if body.HasRidingHeight {
		height = body.RidingHeight
	}
	return mgl32.Vec3{s.Position[0] * scale, s.Position[1]*scale + height, s.Position[2] * scale}
}

// Position is where a seat offset puts a rider on a vehicle at pos
// that has turned to yaw degrees.
func Position(pos mgl32.Vec3, yaw float32, seatOffset mgl32.Vec3) mgl32.Vec3 {
	sin, cos := math.Sincos(float64(yaw) * -math.Pi / 180)
	s, c := float32(sin), float32(cos)
	return mgl32.Vec3{
		pos[0] + seatOffset[0]*c + seatOffset[2]*s,
		pos[1] + seatOffset[1],
		pos[2] + seatOffset[2]*c - seatOffset[0]*s,
	}
}

// SeatData is a rider's seat as its actor data: what BDS's server seat system writes for
// every rider, from which the client places it on its vehicle.
type SeatData struct {
	Offset      mgl32.Vec3
	Lock        bool
	LockDegrees float32
	Rotates     bool
	RotateBy    float32
}

// Data is the seat data of a rider.
func (v *Vehicle) Data(r Rider) SeatData {
	s := v.Seat(r)
	return SeatData{Offset: v.SeatOffset(r), Lock: s.LockRotation, LockDegrees: s.LockDegrees, Rotates: s.Rotates, RotateBy: s.RotateBy}
}

// Metadata is the seat data of a rider, the actor data keys BDS writes for it.
func (v *Vehicle) Metadata(r Rider) protocol.EntityMetadata {
	d := v.Data(r)
	return protocol.EntityMetadata{
		protocol.EntityDataKeySeatOffset:                       d.Offset,
		protocol.EntityDataKeySeatLockPassengerRotation:        boolByte(d.Lock),
		protocol.EntityDataKeySeatLockPassengerRotationDegrees: d.LockDegrees,
		protocol.EntityDataKeySeatRotationOffset:               boolByte(d.Rotates),
		protocol.EntityDataKeySeatRotationOffsetDegrees:        d.RotateBy,
	}
}

// boolByte is a flag as actor data writes it.
func boolByte(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

// Link is the link that tells a client a rider got on or off a vehicle with this unique ID.
func Link(vehicleID, riderID int64, kind byte) protocol.EntityLink {
	return protocol.EntityLink{RiddenEntityUniqueID: vehicleID, RiderEntityUniqueID: riderID, Type: kind, RiderInitiated: true}
}

// Links are the links of all its riders, for showing the vehicle to someone.
func (v *Vehicle) Links(vehicleID int64) []protocol.EntityLink {
	links := make([]protocol.EntityLink, 0, len(v.riders))
	for i, r := range v.riders {
		links = append(links, Link(vehicleID, r.RideID(), LinkKind(i)))
	}
	return links
}

// LinkKind is the link of the rider at index: the first rides, as BDS, and the others are
// passengers.
func LinkKind(index int) byte {
	if index == 0 {
		return protocol.EntityLinkRider
	}
	return protocol.EntityLinkPassenger
}

// Blocks is what the search for a place to land asks of the world.
type Blocks interface {
	// Boxes returns the collision boxes of a block, from its corner.
	Boxes(pos cube.Pos) []registry.Box
	// PassThrough reports a block a rider may land in.
	PassThrough(pos cube.Pos) bool
}

// exitUp lifts every landing by a little in 1.26.60.
const exitUp = 0.001

// stillMoved is the squared distance below which a vehicle counts as not moving.
const stillMoved = 0.00009801

// Exit is ExitVehicleSystem: where a rider lands, as its position (above its feet).
//
// pos is the vehicle's position, moved how far it just went, and seat where the rider sat.
// It tries beside the vehicle, then behind and ahead, on the vehicle's level, then a block
// up and a block down. With nowhere to stand it lands on top of the vehicle, at top.
func Exit(b Blocks, body Body, pos, moved, seat mgl32.Vec3, top float32) mgl32.Vec3 {
	forward, right := directions(moved)
	base := mgl32.Vec3{floor(pos[0]) + 0.5, floor(pos[1]), floor(pos[2]) + 0.5}
	var height float32
	step, ok := landing(forward, right, func(step mgl32.Vec3) (ok bool) {
		height, ok = canLand(b, body, base.Add(step))
		return ok
	})
	if !ok {
		return mgl32.Vec3{pos[0], top + body.HeightOffset + exitUp, pos[2]}
	}
	return mgl32.Vec3{
		seat[0] + step[0],
		floor(pos[1]) + height + step[1] + body.HeightOffset + exitUp,
		seat[2] + step[2],
	}
}

// landing goes through the places around a vehicle, as steps from its block, and returns
// the first that fits.
func landing(forward, right mgl32.Vec3, fits func(step mgl32.Vec3) bool) (mgl32.Vec3, bool) {
	pattern := [...]mgl32.Vec3{
		right,
		right.Mul(-1),
		right.Sub(forward),
		right.Mul(-1).Sub(forward),
		right.Add(forward),
		forward.Sub(right),
		forward.Mul(-1),
		forward,
	}
	for _, layer := range [...]float32{0, 1, -1} {
		for _, step := range pattern {
			step[1] = layer
			if fits(step) {
				return step, true
			}
		}
	}
	return mgl32.Vec3{}, false
}

// ExitAbove is where a rider of a vehicle with Rules.ExitAbove lands: over its seat,
// standing on top, the vehicle's top or one or two blocks higher, the first with room for
// the rider. With room nowhere it stands on top anyway.
func ExitAbove(b Blocks, body Body, seat mgl32.Vec3, top float32) mgl32.Vec3 {
	half := min(body.Width, 1) * 0.5
	for up := range 3 {
		feet := top + float32(up)
		lo := mgl32.Vec3{seat[0] - half, feet, seat[2] - half}
		hi := mgl32.Vec3{seat[0] + half, feet + body.Height, seat[2] + half}
		if room(b, lo, hi) {
			return mgl32.Vec3{seat[0], feet + body.HeightOffset + exitUp, seat[2]}
		}
	}
	return mgl32.Vec3{seat[0], top + body.HeightOffset + exitUp, seat[2]}
}

// room reports whether no block's box cuts into lo to hi.
func room(b Blocks, lo, hi mgl32.Vec3) bool {
	from, to := blockAt(lo), blockAt(hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				if blocked(b, cube.Pos{x, y, z}, lo, hi) {
					return false
				}
			}
		}
	}
	return true
}

// directions is, matching BDS, the way it moves along its main axis, and the
// way to its side. A vehicle at rest counts as going west.
func directions(moved mgl32.Vec3) (forward, right mgl32.Vec3) {
	dx, dz := moved[0], moved[2]
	if dx*dx+dz*dz <= stillMoved {
		return mgl32.Vec3{-1, 0, 0}, mgl32.Vec3{0, 0, -1}
	}
	if abs(dx) > abs(dz) {
		forward = mgl32.Vec3{sign(dx), 0, 0}
	} else {
		forward = mgl32.Vec3{0, 0, sign(dz)}
	}
	return forward, mgl32.Vec3{-forward[2], 0, forward[0]}
}

// canLand is the check of one place: there must be a floor, and room for the rider on it.
func canLand(b Blocks, body Body, at mgl32.Vec3) (float32, bool) {
	height, ok := floorHeight(b, blockAt(at))
	if !ok {
		return 0, false
	}
	half := min(body.Width, 1) * 0.5
	lo := mgl32.Vec3{at[0] - half, at[1] + height, at[2] - half}
	hi := mgl32.Vec3{at[0] + half, at[1] + height + body.Height, at[2] + half}
	from, to := blockAt(lo), blockAt(hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				if blocked(b, cube.Pos{x, y, z}, lo, hi) {
					return 0, false
				}
			}
		}
	}
	return height, true
}

func blocked(b Blocks, pos cube.Pos, lo, hi mgl32.Vec3) bool {
	boxLo, boxHi, ok := bounds(b.Boxes(pos))
	if !ok {
		return false
	}
	for n := range 3 {
		corner := float32(pos[n])
		if corner+boxHi[n] <= lo[n] || corner+boxLo[n] >= hi[n] {
			return false
		}
	}
	return !b.PassThrough(pos)
}

// floorHeight is, matching BDS, how far above the bottom of pos a rider would
// stand, if on anything. A block that fills the height of pos is no floor unless it can be
// landed in; then, as with air, the block below is what counts.
func floorHeight(b Blocks, pos cube.Pos) (float32, bool) {
	_, hi, ok := bounds(b.Boxes(pos))
	if ok {
		if hi[1] < 1 {
			return hi[1], true
		}
		if !b.PassThrough(pos) {
			return 0, false
		}
	}
	below := pos.Side(cube.FaceDown)
	_, hi, ok = bounds(b.Boxes(below))
	if !ok || b.PassThrough(below) {
		return 0, false
	}
	// A block lower than a full one leaves the rider hanging, which BDS does not allow.
	if height := hi[1] - 1; height >= 0 {
		return height, true
	}
	return 0, false
}

// bounds is the one box around a block's boxes, which is the collision shape BDS uses.
func bounds(boxes []registry.Box) (lo, hi mgl32.Vec3, ok bool) {
	for i, box := range boxes {
		for n := range 3 {
			if i == 0 || box[n] < lo[n] {
				lo[n] = box[n]
			}
			if i == 0 || box[n+3] > hi[n] {
				hi[n] = box[n+3]
			}
		}
	}
	return lo, hi, len(boxes) > 0
}

func blockAt(v mgl32.Vec3) cube.Pos {
	return cube.Pos{int(floor(v[0])), int(floor(v[1])), int(floor(v[2]))}
}

func floor(v float32) float32 { return float32(math.Floor(float64(v))) }

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func sign(v float32) float32 {
	if v < 0 {
		return -1
	}
	return 1
}
