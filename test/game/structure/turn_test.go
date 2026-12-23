package structure_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/protocol"
)

// TestStructureTurnCells checks cells and entities against the turns measured on BDS: mirror
// first, then rotation, cells in size-1, entities in whole sizes, BDS's yaw pairing.
func TestStructureTurnCells(t *testing.T) {
	size := [3]int32{4, 2, 3}
	for _, c := range []struct {
		turn   structure.Turn
		x, z   int32
		wx, wz int32
	}{
		{structure.Turn{}, 1, 2, 1, 2},
		{structure.Turn{Rotation: 1}, 1, 0, 2, 1},
		{structure.Turn{Rotation: 2}, 1, 0, 2, 2},
		{structure.Turn{Rotation: 3}, 1, 0, 0, 2},
		{structure.Turn{Mirror: protocol.StructureMirrorXAxis}, 1, 0, 1, 2},
		{structure.Turn{Mirror: protocol.StructureMirrorZAxis}, 1, 0, 2, 0},
		{structure.Turn{Rotation: 1, Mirror: protocol.StructureMirrorXAxis}, 1, 0, 0, 1},
	} {
		x, y, z := c.turn.Cell(size, c.x, 1, c.z)
		if x != c.wx || y != 1 || z != c.wz {
			t.Errorf("%+v cell (%d,%d): got (%d,%d,%d), want (%d,1,%d)", c.turn, c.x, c.z, x, y, z, c.wx, c.wz)
		}
	}
	box := [3]int32{16, 4, 16}
	for _, c := range []struct {
		turn structure.Turn
		want mgl32.Vec3
		yaw  float32
	}{
		{structure.Turn{}, mgl32.Vec3{3.5, 1, 9.25}, 30},
		{structure.Turn{Rotation: 1}, mgl32.Vec3{6.75, 1, 3.5}, 120},
		{structure.Turn{Rotation: 2}, mgl32.Vec3{12.5, 1, 6.75}, -150},
		{structure.Turn{Mirror: protocol.StructureMirrorZAxis}, mgl32.Vec3{12.5, 1, 9.25}, 150},
	} {
		got, yaw := c.turn.Entity(box, mgl32.Vec3{3.5, 1, 9.25}, 30)
		if got != c.want || yaw != c.yaw {
			t.Errorf("%+v entity: got %v yaw %v, want %v yaw %v", c.turn, got, yaw, c.want, c.yaw)
		}
	}
	for _, c := range []struct {
		turn   structure.Turn
		pitch  float32
		motion mgl32.Vec3
	}{
		{structure.Turn{}, 20, mgl32.Vec3{1, 2, 3}},
		{structure.Turn{Rotation: 1}, 20, mgl32.Vec3{-3, 2, 1}},
		{structure.Turn{Rotation: 3}, 20, mgl32.Vec3{3, 2, -1}},
		{structure.Turn{Mirror: protocol.StructureMirrorXAxis}, -20, mgl32.Vec3{1, 2, -3}},
		{structure.Turn{Rotation: 1, Mirror: protocol.StructureMirrorZAxis}, -20, mgl32.Vec3{-3, 2, -1}},
		{structure.Turn{Mirror: protocol.StructureMirrorBothAxes}, 20, mgl32.Vec3{-1, 2, -3}},
	} {
		pitch, motion := c.turn.Pitch(20), c.turn.Motion(mgl32.Vec3{1, 2, 3})
		if pitch != c.pitch || motion != c.motion {
			t.Errorf("%+v: got pitch %v motion %v, want %v %v", c.turn, pitch, motion, c.pitch, c.motion)
		}
	}
	if got := (structure.Turn{Rotation: 1}).PlacedSize(size); got != [3]int32{3, 2, 4} {
		t.Errorf("placed size %v", got)
	}
}

// TestStructureTurnStates checks block states against BDS's measured tables.
func TestStructureTurnStates(t *testing.T) {
	r90 := structure.Turn{Rotation: 1}
	mx := structure.Turn{Mirror: protocol.StructureMirrorXAxis}
	for _, c := range []struct {
		turn structure.Turn
		name string
		in   map[string]any
		key  string
		want any
	}{
		{r90, "minecraft:dispenser", map[string]any{"facing_direction": int32(2)}, "facing_direction", int32(5)},
		{mx, "minecraft:dispenser", map[string]any{"facing_direction": int32(2)}, "facing_direction", int32(3)},
		{r90, "minecraft:chest", map[string]any{"minecraft:cardinal_direction": "west"}, "minecraft:cardinal_direction", "north"},
		{r90, "minecraft:oak_trapdoor", map[string]any{"direction": int32(0), "upside_down_bit": uint8(0)}, "direction", int32(2)},
		{r90, "minecraft:tripwire_hook", map[string]any{"direction": int32(0)}, "direction", int32(1)},
		{mx, "minecraft:oak_door", map[string]any{"minecraft:cardinal_direction": "east", "door_hinge_bit": uint8(0)}, "minecraft:cardinal_direction", "west"},
		{mx, "minecraft:oak_door", map[string]any{"minecraft:cardinal_direction": "east", "door_hinge_bit": uint8(0)}, "door_hinge_bit", uint8(1)},
		{r90, "minecraft:rail", map[string]any{"rail_direction": int32(6)}, "rail_direction", int32(7)},
		{mx, "minecraft:standing_sign", map[string]any{"ground_sign_direction": int32(1)}, "ground_sign_direction", int32(7)},
		{r90, "minecraft:vine", map[string]any{"vine_direction_bits": int32(1 | 8)}, "vine_direction_bits", int32(2 | 1)},
		{r90, "minecraft:oak_log", map[string]any{"pillar_axis": "x"}, "pillar_axis", "z"},
		{r90, "minecraft:lever", map[string]any{"lever_direction": "up_east_west"}, "lever_direction", "up_north_south"},
	} {
		c.turn.States(c.in)
		if c.in[c.key] != c.want {
			t.Errorf("%s %s %+v: got %v, want %v", c.name, c.key, c.turn, c.in[c.key], c.want)
		}
	}
}

// TestStructureIntegrity checks the Mersenne Twister draw and the seed parsing.
func TestStructureIntegrity(t *testing.T) {
	if got := structure.FirstRandom(5489); got != 3499211612 {
		t.Errorf("mt19937(5489) first output %d", got)
	}
	if !structure.Keeps(100, 7, 3) || structure.Keeps(0, 7, 3) {
		t.Error("integrity 100 keeps all, 0 none")
	}
	kept := 0
	for i := range int32(10000) {
		if structure.Keeps(50, 123, i) {
			kept++
		}
	}
	if kept < 4700 || kept > 5300 {
		t.Errorf("integrity 50 kept %d of 10000", kept)
	}
	for in, want := range map[string]uint32{"abc": 96354, "-5": 0xfffffffb, "42": 42} {
		if got := structure.Seed(in); got != want {
			t.Errorf("seed %q: %d, want %d", in, got, want)
		}
	}
}
