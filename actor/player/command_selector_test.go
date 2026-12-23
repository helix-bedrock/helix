package player

import (
	"encoding/json"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// selectorWith is a selector with the arguments key, value, key, value...
func selectorWith(args ...string) command.Selector {
	sel := command.Selector{Kind: "e"}
	for i := 0; i+1 < len(args); i += 2 {
		sel.Args = append(sel.Args, command.SelectorArg{Key: args[i], Value: args[i+1]})
	}
	return sel
}

// TestSelectorBox holds the boxes of four entities, one block wide and two high, against dx,
// dy and dz, with the answers BDS 1.26.70 gave for the same ones.
func TestSelectorBox(t *testing.T) {
	x := [...]float32{2.5, 4.5, 6.5, 8.5}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"x", "2", "y", "10", "z", "5", "dx", "0"}, "0"},
		{[]string{"x", "2", "y", "10", "z", "5", "dx", "0.99"}, "0"},
		{[]string{"x", "2", "y", "10", "z", "5", "dx", "1"}, "01"},
		{[]string{"x", "2", "y", "10", "z", "5", "dx", "3"}, "012"},
		{[]string{"x", "2", "y", "10", "z", "5", "dx", "20"}, "0123"},
		{[]string{"x", "2", "y", "10", "z", "5", "dy", "5"}, "0"},
		{[]string{"x", "2", "y", "10", "z", "5", "dx", "-1"}, "0"},
		{[]string{"x", "3", "y", "10", "z", "5", "dx", "0"}, "01"},
		{[]string{"x", "3.01", "y", "10", "z", "5", "dx", "0"}, "1"},
		{[]string{"x", "1", "y", "10", "z", "5", "dx", "0"}, "0"},
		{[]string{"x", "0.99", "y", "10", "z", "5", "dx", "0"}, ""},
		{[]string{"x", "5", "y", "10", "z", "5", "dx", "-3"}, "012"},
		{[]string{"x", "5", "y", "10", "z", "5", "dx", "-0.5"}, "12"},
		{[]string{"x", "2", "y", "12", "z", "5", "dx", "0"}, "0"},
		{[]string{"x", "2", "y", "12.01", "z", "5", "dx", "0"}, ""},
		{[]string{"x", "4", "y", "13", "z", "5", "dy", "-1"}, "1"},
		{[]string{"x", "4", "y", "14", "z", "5", "dy", "-1"}, ""},
		{[]string{"dx", "5"}, ""},
		{[]string{"dx", "20", "dy", "20", "dz", "20"}, "0123"},
		{[]string{"dx", "wide"}, ""},
	} {
		f := newSelectorFilter(selectorWith(c.args...), nil, mgl32.Vec3{})
		got := ""
		for i, at := range x {
			if f.inside(standingBox(mgl32.Vec3{at, 10, 5.5}, 1, 2)) {
				got += string(rune('0' + i))
			}
		}
		if !f.boxed || got != c.want {
			t.Errorf("%v: %q, want %q", c.args, got, c.want)
		}
	}
}

// TestSelectorRotation holds the rotation arguments against yaws and pitches, with BDS
// 1.26.70's answers.
func TestSelectorRotation(t *testing.T) {
	yaws := map[float32]bool{0: false, 45: false, 90: false, 179: false, 180: false, -90: false, -179: false}
	in := func(yaws ...float32) map[float32]bool {
		m := map[float32]bool{}
		for _, y := range yaws {
			m[y] = true
		}
		return m
	}
	for _, c := range []struct {
		args []string
		want map[float32]bool
	}{
		{[]string{"ry", "0"}, in(0, 180, -90, -179)},
		{[]string{"rym", "0"}, in(0, 45, 90, 179)},
		{[]string{"ry", "90", "rym", "90"}, in(90)},
		{[]string{"ry", "0", "rym", "90"}, in(0, 90, 179, 180, -90, -179)},
		{[]string{"ry", "-170", "rym", "170"}, in(179, 180, -179)},
		{[]string{"ry", "180", "rym", "180"}, in()},
		{[]string{"ry", "-180"}, in(180)},
		{[]string{"rym", "-179"}, in(0, 45, 90, 179, -90, -179)},
	} {
		f := newSelectorFilter(selectorWith(c.args...), nil, mgl32.Vec3{})
		for y := range yaws {
			for _, turn := range []float32{0, fullTurn, -fullTurn} {
				if got := f.facing(world.Rotation{Yaw: y + turn}); got != c.want[y] {
					t.Errorf("%v: yaw %v is %v, want %v", c.args, y+turn, got, c.want[y])
				}
			}
		}
	}
	for _, c := range []struct {
		args  []string
		pitch float32
		want  bool
	}{
		{[]string{"rx", "45"}, 45, true}, {[]string{"rx", "44"}, 45, false}, {[]string{"rxm", "45"}, 45, true},
		{[]string{"rxm", "46"}, 45, false}, {[]string{"rx", "0", "rxm", "45"}, 45, false}, {[]string{"rx", "0", "rxm", "45"}, 0, false},
	} {
		f := newSelectorFilter(selectorWith(c.args...), nil, mgl32.Vec3{})
		if got := f.facing(world.Rotation{Pitch: c.pitch}); got != c.want {
			t.Errorf("%v: pitch %v is %v, want %v", c.args, c.pitch, got, c.want)
		}
	}
}

// TestActorShape checks an entity's families and box are read from its definition, and that
// letter case counts in a family.
func TestActorShape(t *testing.T) {
	s := readActorShape(json.RawMessage(`{"minecraft:entity":{"components":{
		"minecraft:type_family":{"family":["Alpha","beta"]},"minecraft:collision_box":{"width":1.4,"height":0.455}}}}`))
	if s.width != 1.4 || s.height != 0.455 || !inFamily(s.families, "Alpha") || inFamily(s.families, "alpha") || !inFamily(s.families, "beta") {
		t.Errorf("shape %+v", s)
	}
}

// TestSelectorAllocations checks that looking at one more target costs no memory.
func TestSelectorAllocations(t *testing.T) {
	sel := selectorWith("dx", "5", "dy", "-1", "ry", "-170", "rym", "170", "family", "beta")
	families := []string{"alpha", "beta"}
	f := newSelectorFilter(sel, nil, mgl32.Vec3{})
	if n := testing.AllocsPerRun(100, func() {
		_ = f.inside(standingBox(mgl32.Vec3{1, 0, 0}, 1, 2)) && f.facing(world.Rotation{Yaw: 180}) && inFamily(families, "beta")
	}); n != 0 {
		t.Errorf("%v allocations for one target", n)
	}
}
