package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// RideInside is the private state and steps of a vehicle, for tests in test/. Runs: the vehicle's region.
type RideInside struct {
	// Entity is the vehicle's entity, and Seats is who sits on it.
	Entity *world.Entity
	Seats  *ride.Vehicle
	// Away are the unique IDs of the riders out of the game whose seats wait for them.
	Away func() []int64
	// Move moves the vehicle and takes the players on it along. LetOffAll takes everyone off, and Settle lets
	// go of the riders who are gone.
	Move              func(m world.Movement) bool
	LetOffAll, Settle func()
}

// InsideRide returns the private state of the boat, minecart or mob v, or nil for anything else and for a
// key that opens nothing.
func InsideRide(k inside.Key, v any) *RideInside {
	o, ok := v.(seatOwner)
	if !ok || !k.Valid() {
		return nil
	}
	return &RideInside{
		Entity: o.rideEntity(), Seats: o.riders(),
		Away: func() []int64 {
			if keeper, ok := o.(seatKeeper); ok {
				return *keeper.away()
			}
			return nil
		},
		Move:      func(m world.Movement) bool { return moveVehicle(o, m) },
		LetOffAll: func() { letOffAll(o) }, Settle: func() { settleRiders(o) },
	}
}

// MinecartInside is the private state and steps of a minecart, for tests in test/. Runs: its region.
type MinecartInside struct {
	// Cart is its movement.
	Cart *vehicle.Cart
	// Gone reports whether it broke or was removed.
	Gone func() bool
	// Lit reports whether a TNT cart burns, Fuse is the ticks it has left, and Light lights it.
	Lit   func() bool
	Fuse  *int32
	Light func(fuse int32) bool
	// Use is a click of the player on it, and Remove takes it away with no drops.
	Use    func(p *Player)
	Remove func(r *world.Region)
	// Save is what a chunk saves of it.
	Save func() (chunk.Entity, bool)
	// AwaitRiders makes it wait for mobs that rode it when it was saved, by their IDs.
	AwaitRiders func(ids ...int64)
	// Think works out its next move, and Forget drops that move.
	Think, Forget func()
}

// InsideMinecart returns the private state of m, or nil for a key that opens nothing.
func InsideMinecart(k inside.Key, m *Minecart) *MinecartInside {
	if !k.Valid() {
		return nil
	}
	return &MinecartInside{
		Cart: &m.cart, Gone: func() bool { return m.gone },
		Lit: func() bool { return m.lit }, Fuse: &m.fuse, Light: m.light,
		Use: m.use, Remove: m.remove, Save: func() (chunk.Entity, bool) { return m.saveEntity(m.entity) },
		AwaitRiders: func(ids ...int64) { m.awayIDs, m.awayTicks = ids, reseatTicks },
		Think:       func() { m.think(m.entity) }, Forget: func() { m.next = thought{} },
	}
}

// loadBoatForTest is HostInside.LoadBoat.
func (s *Host) loadBoatForTest(r *world.Region, feet mgl32.Vec3, extra map[string]any) *Boat {
	pos := feet.Add(mgl32.Vec3{0, vehicle.BoatOffset, 0})
	data := map[string]any{
		nbtkey.Identifier: entityname.Boat,
		nbtkey.Pos:        []any{pos[0], pos[1], pos[2]},
		nbtkey.Rotation:   []any{float32(0), float32(0)},
		nbtkey.Variant:    int32(0),
	}
	maps.Copy(data, extra)
	id := s.newUniqueID()
	if !s.loadBoat(r, mcdb.ChunkPos{}, chunk.Entity{ID: id, Data: data}, entityname.Boat) {
		return nil
	}
	for _, e := range r.AppendEntities(nil) {
		if b, ok := e.Owner().(*Boat); ok && e.UniqueID() == id {
			return b
		}
	}
	return nil
}

// BoatInside is the private state and steps of a boat, for tests in test/. Runs: its region.
type BoatInside struct {
	// Name is the name its item had.
	Name *string
	// Motion is its movement and what bubble columns made of it.
	Motion *vehicle.Boat
	// Buoyancy is the buoyant component its client is told of, false for none, and FlagsTwo its second
	// 64 actor flags.
	Buoyancy func() (data string, ok bool)
	FlagsTwo func() int64
	// Sink is the sink event of a down column.
	Sink func()
	// Use is a click of the player on it.
	Use func(p *Player)
	// LeashHolder is who holds its lead, behavior.NoID for nobody; SetLeashHolder ties it, SavedLeasher is the
	// holder a chunk saves with it, and LeashTick is the lead's part of its tick.
	LeashHolder    func() behavior.ID
	SetLeashHolder func(id behavior.ID)
	SavedLeasher   func() any
	LeashTick      func(r *world.Region)
	// Save is what a chunk saves of it.
	Save func() (chunk.Entity, bool)
	// Think works out its next move, and Forget drops that move.
	Think, Forget func()
}

// InsideBoat returns the private state of b, or nil for a key that opens nothing.
func InsideBoat(k inside.Key, b *Boat) *BoatInside {
	if !k.Valid() {
		return nil
	}
	save := func() (chunk.Entity, bool) { return b.saveEntity(b.entity) }
	return &BoatInside{
		Name: &b.name, Motion: &b.motion, Buoyancy: b.motion.Columns.BuoyancyData, FlagsTwo: b.flagsTwo, Sink: b.sink, Use: b.use,
		LeashHolder: func() behavior.ID { return b.leashHolder }, SetLeashHolder: b.setLeashHolder,
		SavedLeasher: func() any { saved, _ := save(); return saved.Data[mobKeyLeasher] },
		LeashTick:    func(r *world.Region) { b.leashTick(r, b.entity) },
		Save:         save, Think: func() { b.think(b.entity) }, Forget: func() { b.next = thought{} },
	}
}
