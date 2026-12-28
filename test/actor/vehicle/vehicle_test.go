// Package vehicle_test checks the rules of boats and carts that need no world: their hulls, the boats' component
// groups and the push of someone walking into one.
package vehicle_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/actor/vehicle"
)

// TestHullHit checks what hits leave of a boat and a cart, and that each shakes it the other way for 10 ticks.
func TestHullHit(t *testing.T) {
	for _, c := range []struct {
		name string
		hull vehicle.Hull
		left int32
	}{{"boat", vehicle.BoatHull(), 20}, {"cart", vehicle.CartHull(), 24}} {
		h := c.hull
		if ticks, side := h.Shaking(); ticks != 0 || side != 0 || h.Broken() || h.Integrity() != 40 {
			t.Errorf("%s: new, it shakes %d ticks to %d with %d left", c.name, ticks, side, h.Integrity())
		}
		h.Hit(2)
		if ticks, side := h.Shaking(); ticks != 10 || side != 1 || h.Integrity() != c.left {
			t.Errorf("%s: hit, it shakes %d ticks to %d with %d left, want %d", c.name, ticks, side, h.Integrity(), c.left)
		}
		h.Hit(3)
		if _, side := h.Shaking(); side != -1 || !h.Broken() {
			t.Errorf("%s: hit again, it shakes to %d with %d left", c.name, side, h.Integrity())
		}
	}
}

// TestHullMend checks what each comes back to, a point a tick, and that a boat with nothing left does not.
func TestHullMend(t *testing.T) {
	for _, c := range []struct {
		name         string
		hull         vehicle.Hull
		damage       float32
		ticks, after int32
	}{
		{"boat", vehicle.BoatHull(), 2, 20, 40},
		{"cart above what it comes back to", vehicle.CartHull(), 2, 10, 24},
		{"cart below it", vehicle.CartHull(), 3.75, 10, 20},
		{"boat with nothing left", vehicle.BoatHull(), 5, 10, -10},
		{"cart with nothing left", vehicle.CartHull(), 5, 20, 20},
	} {
		h := c.hull
		h.Hit(c.damage)
		n := int32(0)
		for h.Mend() {
			n++
		}
		if n != c.ticks || h.Integrity() != c.after {
			t.Errorf("%s: %d ticks to %d, want %d to %d", c.name, n, h.Integrity(), c.ticks, c.after)
		}
		if ticks, _ := h.Shaking(); ticks != 0 {
			t.Errorf("%s still shakes for %d ticks", c.name, ticks)
		}
	}
}

// TestBoatGroups checks that each state of a boat's groups comes back from the stack it is saved as.
func TestBoatGroups(t *testing.T) {
	sunk := vehicle.Boat{}
	sunk.Sink()
	for _, c := range []struct {
		name    string
		columns vehicle.Columns
		raft    bool
		steps   int
	}{
		{"new", vehicle.Columns{}, false, 1},
		{"raft", vehicle.Columns{}, true, 1},
		{"over a down column", vehicle.Columns{Down: true, SinkIn: vehicle.SinkTicks, NoFloat: true}, false, 3},
		{"over an up column", vehicle.Columns{Up: true, NoFloat: true}, false, 3},
		{"sunk", sunk.Columns, false, 2},
	} {
		stack := c.columns.Stack(c.raft)
		if back := vehicle.GroupsFrom(stack); back != c.columns || len(stack) != c.steps {
			t.Errorf("%s: %+v came back as %+v from %+v", c.name, c.columns, back, stack)
		}
		ride := vehicle.GroupRideDefault
		if c.raft {
			ride = vehicle.GroupRideBamboo
		}
		if want := (definition.StackEntry{Group: ride, Added: !c.columns.NoRide}); stack[0] != want {
			t.Errorf("%s: first step %+v, want %+v", c.name, stack[0], want)
		}
	}
	if got := vehicle.GroupsFrom([]definition.StackEntry{{Group: "minecraft:unknown", Added: true}}); got != (vehicle.Columns{}) {
		t.Errorf("a group boats do not have changed one: %+v", got)
	}
}

// TestBuoyancyData checks which buoyancy clients get, and that it is valid JSON.
func TestBuoyancyData(t *testing.T) {
	for _, data := range []string{vehicle.BuoyancyWaves, vehicle.BuoyancyFlat} {
		if !json.Valid([]byte(data)) {
			t.Errorf("not JSON: %s", data)
		}
	}
	for _, c := range []struct {
		columns vehicle.Columns
		data    string
		has     bool
	}{{vehicle.Columns{}, vehicle.BuoyancyWaves, true}, {vehicle.Columns{Up: true, NoFloat: true}, vehicle.BuoyancyFlat, true}, {vehicle.Columns{NoFloat: true}, "", false}} {
		if data, has := c.columns.BuoyancyData(); data != c.data || has != c.has {
			t.Errorf("%+v: %v %q", c.columns, has, data)
		}
	}
}

// TestBoatPushedByWalker checks the push goes away from who walks into it, weaker from over a block away, and that
// there is none from too near.
func TestBoatPushedByWalker(t *testing.T) {
	const push = 0.05
	pos := mgl32.Vec3{10, 64, 10}
	for _, c := range []struct{ off, want mgl32.Vec3 }{
		{mgl32.Vec3{0.8, 0, 0}, mgl32.Vec3{-push, 0, 0}},
		{mgl32.Vec3{0, 1, -0.8}, mgl32.Vec3{0, 0, push}},
		{mgl32.Vec3{2, 0, 0}, mgl32.Vec3{-push / 2, 0, 0}},
		{mgl32.Vec3{0.5, 0, 0}, mgl32.Vec3{}},
	} {
		var b vehicle.Boat
		b.PushedByWalker(pos, pos.Add(c.off))
		if d := b.Vel.Sub(c.want); math.Abs(float64(d.Len())) > 1e-6 {
			t.Errorf("from %v it moves %v, want %v", c.off, b.Vel, c.want)
		}
	}
}
