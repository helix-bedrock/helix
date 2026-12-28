package player_test

import (
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/nbtkey"
)

// sunkBoatDefinitions is a boat's saved group stack after boat.json's sink event, as a
// sinking boat made with /summon boat ~ ~ ~ minecraft:sink or a down bubble column carries it.
var sunkBoatDefinitions = []any{
	"+" + entityname.Boat, "-" + vehicle.GroupFloating, "-" + vehicle.GroupRideDefault,
	"-" + vehicle.GroupRideBamboo, "-" + vehicle.GroupColumnDown, "-" + vehicle.GroupColumnUp,
}

// TestSunkBoatLoadedSinks loads a boat saved after the sink event into water: it has no
// buoyancy and no seats, so with no gravity it hangs where it was saved; the sink event's
// drag down kick, live, takes it to the pool's floor and it stays there, and it saves the
// same groups back.
func TestSunkBoatLoadedSinks(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenPool(t)
	floor := float32(y) + vehicle.BoatOffset
	feet := mgl32.Vec3{6.5, float32(y) + 3.2, 6.5}
	b := w.LoadBoat(t, feet, map[string]any{player.KeyDefinitions: sunkBoatDefinitions})
	for range 20 {
		w.Run(func(*world.Region) {})
	}
	w.Run(func(*world.Region) {
		if at := b.Entity().Position(); at[1] != feet[1]+vehicle.BoatOffset {
			t.Errorf("loaded sunk boat moved to %v from %v with no speed", at, feet)
		}
		playertest.Boat(b).Motion.Vel[1] -= vehicle.BoatDragDown
	})
	w.Wait(t, func(*world.Region) bool { return b.Entity().Position()[1] <= floor+0.01 })
	for range 3 {
		w.Run(func(*world.Region) {})
	}
	w.Run(func(*world.Region) {
		if at := b.Entity().Position(); at[1] < floor-0.01 {
			t.Errorf("fell through the floor: %v, floor %v", at, floor)
		}
		if _, ok := playertest.Boat(b).Buoyancy(); ok || !playertest.Boat(b).Motion.Columns.NoRide {
			t.Errorf("loaded sunk boat floats or can be ridden: %+v", playertest.Boat(b).Motion.Columns)
		}
		saved, ok := playertest.Boat(b).Save()
		if !ok {
			t.Fatal("not saved")
		}
		if want := []any{"+" + entityname.Boat, "-" + vehicle.GroupRideDefault, "-" + vehicle.GroupFloating}; !reflect.DeepEqual(saved.Data[player.KeyDefinitions], want) {
			t.Errorf("saved groups %v, want %v", saved.Data[player.KeyDefinitions], want)
		}
	})
}

// TestSunkBoatLandsOnGround loads a sunk boat a block above dry ground moving down, as
// after a live sink: it lands on the ground, stops going down and stays at that height.
func TestSunkBoatLandsOnGround(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenPool(t)
	feet := mgl32.Vec3{12.5, float32(y) + 1, 12.5}
	b := w.LoadBoat(t, feet, map[string]any{player.KeyDefinitions: sunkBoatDefinitions})
	w.Run(func(*world.Region) { playertest.Boat(b).Motion.Vel = mgl32.Vec3{0, -vehicle.BoatDragDown, 0} })
	w.Wait(t, func(*world.Region) bool { return playertest.Boat(b).Motion.Vel[1] == 0 })
	for range 5 {
		w.Run(func(*world.Region) {})
	}
	w.Run(func(*world.Region) {
		if at := b.Entity().Position(); at[1] != float32(y)+vehicle.BoatOffset {
			t.Errorf("landed at %v, ground top %d", at, y)
		}
	})
}

// TestNormalBoatLoadedFloats loads a boat saved as a new one is into the same pool: it
// still floats at the top and can be ridden.
func TestNormalBoatLoadedFloats(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenPool(t)
	b := w.LoadBoat(t, mgl32.Vec3{6.5, float32(y) + 3.2, 6.5}, map[string]any{
		player.KeyDefinitions: []any{"+" + entityname.Boat, "+" + vehicle.GroupRideDefault},
	})
	for range 60 {
		w.Run(func(*world.Region) {})
	}
	w.Run(func(*world.Region) {
		if at := b.Entity().Position(); at[1] < float32(y)+3 {
			t.Errorf("normal boat sank to %v, water top %d", at, y+4)
		}
		if data, ok := playertest.Boat(b).Buoyancy(); !ok || data != vehicle.BuoyancyWaves || playertest.Boat(b).Motion.Columns != (vehicle.Columns{}) {
			t.Errorf("normal boat groups %+v", playertest.Boat(b).Motion.Columns)
		}
	})
}

// TestSunkBoatGlidesInAir loads a sunk boat in open air moving sideways: with no buoyancy
// it has no gravity and, with air under it, no friction, so it keeps its height and speed.
func TestSunkBoatGlidesInAir(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenPool(t)
	feet := mgl32.Vec3{2.5, float32(y) + 20, 12.5}
	b := w.LoadBoat(t, feet, map[string]any{player.KeyDefinitions: sunkBoatDefinitions})
	w.Run(func(*world.Region) { playertest.Boat(b).Motion.Vel = mgl32.Vec3{0.1, 0, 0} })
	for range 20 {
		w.Run(func(*world.Region) {})
	}
	w.Run(func(*world.Region) {
		at := b.Entity().Position()
		if at[1] != feet[1]+vehicle.BoatOffset || at[0] <= feet[0]+1 || playertest.Boat(b).Motion.Vel != (mgl32.Vec3{0.1, 0, 0}) {
			t.Errorf("sunk boat at %v speed %v, want height %v kept and speed 0.1 on x", at, playertest.Boat(b).Motion.Vel, feet[1]+vehicle.BoatOffset)
		}
	})
}

// TestSunkBoatGroundFriction pushes sunk boats resting on dry ground, one that landed
// there and one loaded with OnGround set: with no gravity they keep standing on the
// ground, so the ground's friction stops them as it does any boat.
func TestSunkBoatGroundFriction(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenPool(t)
	landed := w.LoadBoat(t, mgl32.Vec3{12.5, float32(y) + 1, 12.5}, map[string]any{player.KeyDefinitions: sunkBoatDefinitions})
	w.Run(func(*world.Region) { playertest.Boat(landed).Motion.Vel = mgl32.Vec3{0, -vehicle.BoatDragDown, 0} })
	w.Wait(t, func(*world.Region) bool { return playertest.Boat(landed).Motion.Vel[1] == 0 })
	loaded := w.LoadBoat(t, mgl32.Vec3{12.5, float32(y), 6.5}, map[string]any{
		player.KeyDefinitions: sunkBoatDefinitions, nbtkey.OnGround: uint8(1),
	})
	for range 3 {
		w.Run(func(*world.Region) {})
	}
	w.Run(func(*world.Region) {
		playertest.Boat(landed).Motion.Vel = mgl32.Vec3{0.3, 0, 0}
		playertest.Boat(loaded).Motion.Vel = mgl32.Vec3{0.3, 0, 0}
	})
	for range 40 {
		w.Run(func(*world.Region) {})
	}
	w.Run(func(*world.Region) {
		for _, b := range []*player.Boat{landed, loaded} {
			if playertest.Boat(b).Motion.Vel != (mgl32.Vec3{}) || !b.Entity().OnGround() {
				t.Errorf("sunk boat at %v speed %v on ground %v, want stopped on the ground", b.Entity().Position(), playertest.Boat(b).Motion.Vel, b.Entity().OnGround())
			}
		}
	})
}
