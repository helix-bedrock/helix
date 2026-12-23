package direction_test

import (
	"testing"

	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/world/cube"
)

// TestNumberings checks each numbering against the tables read from BDS.
func TestNumberings(t *testing.T) {
	stairsByYaw := [4]int{2, 1, 3, 0}
	trapdoorByYaw := [4]int{3, 0, 2, 1}
	facingByYaw := [4]cube.Face{2, 5, 3, 4}
	directionByYaw := [4]direction.Cardinal{2, 3, 0, 1}
	lookFacing := [4]cube.Face{2, 5, 3, 4}
	traitFacing := [4]cube.Face{3, 4, 2, 5}
	for i := range direction.Cardinal(4) {
		if got := i.EastFirst(); got != stairsByYaw[i] {
			t.Errorf("%v EastFirst = %d", i, got)
		}
		if got := i.Opposite().EastFirst(); got != trapdoorByYaw[i] {
			t.Errorf("%v trapdoor = %d", i, got)
		}
		if got := i.Opposite().Face(); got != facingByYaw[i] || got != lookFacing[i] {
			t.Errorf("%v facing = %v", i, got)
		}
		if got := i.Face(); got != traitFacing[i] {
			t.Errorf("%v trait facing = %v", i, got)
		}
		if got := i.Opposite(); got != directionByYaw[i] {
			t.Errorf("%v opposite = %v", i, got)
		}
		if back, ok := direction.FromEastFirst(i.EastFirst()); !ok || back != i {
			t.Errorf("%v FromEastFirst = %v %v", i, back, ok)
		}
		if back, ok := direction.Of(i.Face()); !ok || back != i {
			t.Errorf("%v Of = %v %v", i, back, ok)
		}
		if back, ok := direction.Parse(i.String()); !ok || back != i {
			t.Errorf("%v Parse = %v %v", i, back, ok)
		}
	}
	byFace := map[cube.Face]int{cube.FaceNorth: 1, cube.FaceEast: 2, cube.FaceSouth: 4, cube.FaceWest: 8}
	cocoa := map[cube.Face]int{cube.FaceNorth: 0, cube.FaceSouth: 2, cube.FaceWest: 3, cube.FaceEast: 1}
	for f, bit := range byFace {
		c, _ := direction.Of(f)
		if 1<<c.NorthFirst() != bit || c.NorthFirst() != cocoa[f] {
			t.Errorf("%v NorthFirst = %d", f, c.NorthFirst())
		}
	}
}

func TestFromYaw(t *testing.T) {
	for _, c := range []struct {
		yaw  float32
		want direction.Cardinal
	}{{0, direction.South}, {44, direction.South}, {46, direction.West}, {90, direction.West}, {180, direction.North}, {-180, direction.North}, {-90, direction.East}, {270, direction.East}, {-46, direction.East}, {-44, direction.South}} {
		if got := direction.FromYaw(c.yaw); got != c.want {
			t.Errorf("FromYaw(%v) = %v, want %v", c.yaw, got, c.want)
		}
	}
}

// TestOrders pins the orders BDS walks neighbours in: changing one changes what
// happens in the world.
func TestOrders(t *testing.T) {
	updates := [6]cube.Pos{{-1, 0, 0}, {1, 0, 0}, {0, 0, 1}, {0, 0, -1}, {0, 1, 0}, {0, -1, 0}}
	for i, f := range direction.Updates() {
		if got := (cube.Pos{}).Side(f); got != updates[i] {
			t.Errorf("Updates[%d] = %v", i, got)
		}
	}
	spread := [4]cube.Pos{{-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 0, 1}}
	sides := direction.Spread()
	for i, f := range sides {
		if got := (cube.Pos{}).Side(f); got != spread[i] {
			t.Errorf("Spread[%d] = %v", i, got)
		}
		if sides[i^1] != f.Opposite() {
			t.Errorf("Spread[%d] opposite = %v", i, sides[i^1])
		}
	}
	clockwise := [4]cube.Pos{{0, 0, -1}, {1, 0, 0}, {0, 0, 1}, {-1, 0, 0}}
	for i, f := range direction.Clockwise() {
		if got := (cube.Pos{}).Side(f); got != clockwise[i] {
			t.Errorf("Clockwise[%d] = %v", i, got)
		}
	}
}

// TestBadValues checks nothing out of range panics or passes as valid.
func TestBadValues(t *testing.T) {
	if _, ok := direction.Of(cube.Face(9)); ok {
		t.Error("Of accepted a bad face")
	}
	if _, ok := direction.Of(cube.FaceUp); ok {
		t.Error("Of accepted the top")
	}
	if _, ok := direction.FromEastFirst(4); ok {
		t.Error("FromEastFirst accepted 4")
	}
	if _, ok := direction.FromEastFirst(-1); ok {
		t.Error("FromEastFirst accepted -1")
	}
	if _, ok := direction.Parse("up"); ok {
		t.Error("Parse accepted up")
	}
	_ = direction.Cardinal(200).Face()
	_ = direction.Cardinal(200).String()
	_ = direction.Cardinal(200).EastFirst()
	_ = direction.Cardinal(200).NorthFirst()
}
