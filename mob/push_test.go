package mob

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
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
	a := movedActor{pos: behavior.Vec3{X: 1.25, Y: 2, Z: 3}, prev: behavior.Vec3{X: 1, Y: 2, Z: 3.5}}
	if got := (pushWorld{}).Moved(a); got != (behavior.Vec3{X: 0.25, Z: -0.5}) {
		t.Fatalf("moved %v", got)
	}
}
