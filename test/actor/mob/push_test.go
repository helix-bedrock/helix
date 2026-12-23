package mob_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
)

// movedActor is a player-like actor that moved from prev to pos in its last tick.
type movedActor struct {
	behavior.Actor
	pos, prev behavior.Vec3
}

func (a movedActor) Pos() behavior.Vec3      { return a.pos }
func (a movedActor) PrevPos() behavior.Vec3  { return a.prev }
func (a movedActor) PosDelta() behavior.Vec3 { return behavior.Vec3{} }

// TestPushMoved: a player's kick is measured by how far it moved, though the server knows no
// velocity for it.
func TestPushMoved(t *testing.T) {
	_, in := mob.InsideMob(inside.Open(), mob.Bare{})
	a := movedActor{pos: behavior.Vec3{X: 1.25, Y: 2, Z: 3}, prev: behavior.Vec3{X: 1, Y: 2, Z: 3.5}}
	if got := in.Pusher.Moved(a); got != (behavior.Vec3{X: 0.25, Z: -0.5}) {
		t.Fatalf("moved %v", got)
	}
}

// TestPushLeftVehicle: a mob and the mob it got off do not push each other until they part.
func TestPushLeftVehicle(t *testing.T) {
	horse, _ := mob.InsideMob(inside.Open(), mob.Bare{ID: 7})
	rider, in := mob.InsideMob(inside.Open(), mob.Bare{ID: 8})
	w := in.Pusher
	*in.LeftVehicle = horse.ID()
	if w.PrevVehicle(rider) != horse.ID() || w.PrevVehicle(horse) != behavior.NoID {
		t.Fatal("the rider does not know the horse it left")
	}
	if w.ClearPrevVehicle(rider); w.PrevVehicle(rider) != behavior.NoID {
		t.Fatal("the rider still knows the horse after they parted")
	}
	a := behavior.Box{Max: behavior.Vec3{X: 1, Y: 2, Z: 1}}
	for _, c := range []struct {
		at   behavior.Vec3
		near bool
	}{{behavior.Vec3{X: 1.4}, true}, {behavior.Vec3{X: 1.6}, false}, {behavior.Vec3{Y: -1.9}, true}, {behavior.Vec3{Z: -1.6}, false}} {
		b := behavior.Box{Min: c.at, Max: behavior.Vec3{X: c.at.X + 1, Y: c.at.Y + 1, Z: c.at.Z + 1}}
		if mob.StillNear(a, b) != c.near {
			t.Errorf("vehicle at %v: near %v, want %v", c.at, !c.near, c.near)
		}
	}
}
