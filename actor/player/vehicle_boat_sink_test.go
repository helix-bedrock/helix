package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// sunkBoatDefinitions is a boat's saved group stack after boat.json's sink event, as a
// sinking boat made with /summon boat ~ ~ ~ minecraft:sink or a down bubble column carries it.
var sunkBoatDefinitions = []any{
	"+" + entityname.Boat, "-" + boatGroupFloating, "-" + boatGroupRideDefault,
	"-" + boatGroupRideBamboo, "-" + boatGroupColumnDown, "-" + boatGroupColumnUp,
}

// poolWorld is a world with a 3 by 3 pool of still water 4 deep on the ground, walled with
// stone, its floor at y.
func poolWorld(t testing.TB) (*Player, *world.Dimension, int) {
	t.Helper()
	p, d := machineWorld(t)
	ticket := d.KeepLoaded(world.Radius(0, 0, 2), true)
	t.Cleanup(ticket.Release)
	waitRegion(t, d, func(r *world.Region) bool {
		_, ok := r.Block(cube.Pos{8, 0, 8}, 0)
		return ok
	})
	var y int
	onRegion(d, func(r *world.Region) {
		y = surface(r, p.s.reg.Blocks.Air(), 6, 6)
		for x := 4; x <= 8; x++ {
			for z := 4; z <= 8; z++ {
				name := blockname.Water
				if x == 4 || x == 8 || z == 4 || z == 8 {
					name = blockname.Stone
				}
				for dy := range 4 {
					setNamed(t, p, r, cube.Pos{x, y + dy, z}, name, nil)
				}
			}
		}
	})
	return p, d, y
}

// loadSavedBoat loads a boat from saved data on the region, at feet, as a world or
// structure load brings it back.
func loadSavedBoat(t testing.TB, p *Player, d *world.Dimension, feet mgl32.Vec3, extra map[string]any) *Boat {
	t.Helper()
	pos := feet.Add(mgl32.Vec3{0, vehicle.BoatOffset, 0})
	data := map[string]any{
		nbtkey.Identifier: entityname.Boat,
		nbtkey.Pos:        []any{pos[0], pos[1], pos[2]},
		nbtkey.Rotation:   []any{float32(0), float32(0)},
		nbtkey.Variant:    int32(0),
	}
	for k, v := range extra {
		data[k] = v
	}
	var b *Boat
	onRegion(d, func(r *world.Region) {
		if !p.s.loadBoat(r, mcdb.ChunkPos{}, chunk.Entity{ID: p.s.newUniqueID(), Data: data}, entityname.Boat) {
			t.Fatal("boat not loaded")
		}
		for _, e := range r.AppendEntitiesIn(nil, feet[0]-1, feet[2]-1, feet[0]+1, feet[2]+1) {
			if o, ok := e.Owner().(*Boat); ok {
				b = o
			}
		}
	})
	if b == nil {
		t.Fatal("loaded boat not found")
	}
	return b
}

// TestSunkBoatLoadedSinks loads a boat saved after the sink event into water: it has no
// buoyancy and no seats, so with no gravity it hangs where it was saved; the sink event's
// drag down kick, live, takes it to the pool's floor and it stays there, and it saves the
// same groups back.
func TestSunkBoatLoadedSinks(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	floor := float32(y) + vehicle.BoatOffset
	feet := mgl32.Vec3{6.5, float32(y) + 3.2, 6.5}
	b := loadSavedBoat(t, p, d, feet, map[string]any{boatKeyDefinitions: sunkBoatDefinitions})
	for range 20 {
		onRegion(d, func(*world.Region) {})
	}
	onRegion(d, func(*world.Region) {
		if at := b.entity.Position(); at[1] != feet[1]+vehicle.BoatOffset {
			t.Errorf("loaded sunk boat moved to %v from %v with no speed", at, feet)
		}
		b.motion.Vel[1] -= vehicle.BoatDragDown
	})
	waitRegion(t, d, func(*world.Region) bool { return b.entity.Position()[1] <= floor+0.01 })
	for range 3 {
		onRegion(d, func(*world.Region) {})
	}
	onRegion(d, func(*world.Region) {
		if at := b.entity.Position(); at[1] < floor-0.01 {
			t.Errorf("fell through the floor: %v, floor %v", at, floor)
		}
		if _, ok := b.buoyancyData(); ok || !b.motion.Columns.NoRide {
			t.Errorf("loaded sunk boat floats or can be ridden: %+v", b.motion.Columns)
		}
		saved, ok := b.saveEntity(b.entity)
		if !ok {
			t.Fatal("not saved")
		}
		back := boatGroupsFrom(saved.Data[boatKeyDefinitions])
		if back != b.motion.Columns {
			t.Errorf("saved groups %+v, live %+v", back, b.motion.Columns)
		}
	})
}

// TestSunkBoatLandsOnGround loads a sunk boat a block above dry ground moving down, as
// after a live sink: it lands on the ground, stops going down and stays at that height.
func TestSunkBoatLandsOnGround(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	feet := mgl32.Vec3{12.5, float32(y) + 1, 12.5}
	b := loadSavedBoat(t, p, d, feet, map[string]any{boatKeyDefinitions: sunkBoatDefinitions})
	onRegion(d, func(*world.Region) { b.motion.Vel = mgl32.Vec3{0, -vehicle.BoatDragDown, 0} })
	waitRegion(t, d, func(*world.Region) bool { return b.motion.Vel[1] == 0 })
	for range 5 {
		onRegion(d, func(*world.Region) {})
	}
	onRegion(d, func(*world.Region) {
		if at := b.entity.Position(); at[1] != float32(y)+vehicle.BoatOffset {
			t.Errorf("landed at %v, ground top %d", at, y)
		}
	})
}

// TestNormalBoatLoadedFloats loads a boat saved as a new one is into the same pool: it
// still floats at the top and can be ridden.
func TestNormalBoatLoadedFloats(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	b := loadSavedBoat(t, p, d, mgl32.Vec3{6.5, float32(y) + 3.2, 6.5}, map[string]any{
		boatKeyDefinitions: []any{"+" + entityname.Boat, "+" + boatGroupRideDefault},
	})
	for range 60 {
		onRegion(d, func(*world.Region) {})
	}
	onRegion(d, func(*world.Region) {
		if at := b.entity.Position(); at[1] < float32(y)+3 {
			t.Errorf("normal boat sank to %v, water top %d", at, y+4)
		}
		if data, ok := b.buoyancyData(); !ok || data != boatBuoyancyData || b.motion.Columns != (vehicle.Columns{}) {
			t.Errorf("normal boat groups %+v", b.motion.Columns)
		}
	})
}

// TestSunkBoatGlidesInAir loads a sunk boat in open air moving sideways: with no buoyancy
// it has no gravity and, with air under it, no friction, so it keeps its height and speed.
func TestSunkBoatGlidesInAir(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	feet := mgl32.Vec3{2.5, float32(y) + 20, 12.5}
	b := loadSavedBoat(t, p, d, feet, map[string]any{boatKeyDefinitions: sunkBoatDefinitions})
	onRegion(d, func(*world.Region) { b.motion.Vel = mgl32.Vec3{0.1, 0, 0} })
	for range 20 {
		onRegion(d, func(*world.Region) {})
	}
	onRegion(d, func(*world.Region) {
		at := b.entity.Position()
		if at[1] != feet[1]+vehicle.BoatOffset || at[0] <= feet[0]+1 || b.motion.Vel != (mgl32.Vec3{0.1, 0, 0}) {
			t.Errorf("sunk boat at %v speed %v, want height %v kept and speed 0.1 on x", at, b.motion.Vel, feet[1]+vehicle.BoatOffset)
		}
	})
}

// TestSunkBoatGroundFriction pushes sunk boats resting on dry ground, one that landed
// there and one loaded with OnGround set: with no gravity they keep standing on the
// ground, so the ground's friction stops them as it does any boat.
func TestSunkBoatGroundFriction(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	landed := loadSavedBoat(t, p, d, mgl32.Vec3{12.5, float32(y) + 1, 12.5}, map[string]any{boatKeyDefinitions: sunkBoatDefinitions})
	onRegion(d, func(*world.Region) { landed.motion.Vel = mgl32.Vec3{0, -vehicle.BoatDragDown, 0} })
	waitRegion(t, d, func(*world.Region) bool { return landed.motion.Vel[1] == 0 })
	loaded := loadSavedBoat(t, p, d, mgl32.Vec3{12.5, float32(y), 6.5}, map[string]any{
		boatKeyDefinitions: sunkBoatDefinitions, nbtkey.OnGround: uint8(1),
	})
	for range 3 {
		onRegion(d, func(*world.Region) {})
	}
	onRegion(d, func(*world.Region) {
		landed.motion.Vel = mgl32.Vec3{0.3, 0, 0}
		loaded.motion.Vel = mgl32.Vec3{0.3, 0, 0}
	})
	for range 40 {
		onRegion(d, func(*world.Region) {})
	}
	onRegion(d, func(*world.Region) {
		for _, b := range []*Boat{landed, loaded} {
			if b.motion.Vel != (mgl32.Vec3{}) || !b.entity.OnGround() {
				t.Errorf("sunk boat at %v speed %v on ground %v, want stopped on the ground", b.entity.Position(), b.motion.Vel, b.entity.OnGround())
			}
		}
	})
}
