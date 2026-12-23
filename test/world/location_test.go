package world_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The look vector of the compass points and straight up and down, and every angle agrees
// with the formula the player package used before it moved here.
func TestLookVector(t *testing.T) {
	near := func(a, b mgl32.Vec3) bool { return a.Sub(b).Len() < 1e-6 }
	for _, c := range []struct {
		yaw, pitch float32
		want       mgl32.Vec3
	}{
		{0, 0, mgl32.Vec3{0, 0, 1}},    // south
		{90, 0, mgl32.Vec3{-1, 0, 0}},  // west
		{180, 0, mgl32.Vec3{0, 0, -1}}, // north
		{-90, 0, mgl32.Vec3{1, 0, 0}},  // east
		{0, 90, mgl32.Vec3{0, -1, 0}},  // down
		{0, -90, mgl32.Vec3{0, 1, 0}},  // up
	} {
		if got := world.LookVector(c.yaw, c.pitch); !near(got, c.want) {
			t.Errorf("LookVector(%v, %v) = %v, want %v", c.yaw, c.pitch, got, c.want)
		}
	}
	for yaw := float32(-360); yaw <= 360; yaw += 7.5 {
		for pitch := float32(-90); pitch <= 90; pitch += 7.5 {
			y, p := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
			old := mgl32.Vec3{float32(-math.Sin(y) * math.Cos(p)), float32(-math.Sin(p)), float32(math.Cos(y) * math.Cos(p))}
			got := world.Rotation{Yaw: yaw, Pitch: pitch, HeadYaw: 45}.Direction()
			if got != old {
				t.Fatalf("yaw %v pitch %v: %v, the old formula %v", yaw, pitch, got, old)
			}
			if l := got.Len(); math.Abs(float64(l)-1) > 1e-5 {
				t.Fatalf("yaw %v pitch %v: length %v", yaw, pitch, l)
			}
		}
	}
}

// BlockAt floors each axis, so a position just below zero is in block -1.
func TestBlockAt(t *testing.T) {
	for _, c := range []struct {
		v    mgl32.Vec3
		want cube.Pos
	}{
		{mgl32.Vec3{0, 0, 0}, cube.Pos{0, 0, 0}},
		{mgl32.Vec3{1.99, 64.5, 3}, cube.Pos{1, 64, 3}},
		{mgl32.Vec3{-0.01, -64, -1.5}, cube.Pos{-1, -64, -2}},
	} {
		if got := world.BlockAt(c.v); got != c.want {
			t.Errorf("BlockAt(%v) = %v, want %v", c.v, got, c.want)
		}
	}
}

// A Location's block, direction, move and distance; two dimensions are infinitely far apart.
func TestLocation(t *testing.T) {
	a, b := &world.Dimension{}, &world.Dimension{}
	l := world.Location{Dimension: a, Position: mgl32.Vec3{1.5, 64, -0.5}, Rotation: world.Rotation{Yaw: 90}}
	if got := l.BlockPos(); got != (cube.Pos{1, 64, -1}) {
		t.Errorf("BlockPos = %v", got)
	}
	if got := l.Direction(); got.Sub(mgl32.Vec3{-1, 0, 0}).Len() > 1e-6 {
		t.Errorf("Direction = %v, want west", got)
	}
	m := l.Add(mgl32.Vec3{3, 4, 0})
	if m.Position != (mgl32.Vec3{4.5, 68, -0.5}) || m.Rotation != l.Rotation || m.Dimension != a {
		t.Errorf("Add = %+v", m)
	}
	if d := l.Distance(m); d != 5 {
		t.Errorf("Distance = %v, want 5", d)
	}
	other := m
	other.Dimension = b
	if d := l.Distance(other); !math.IsInf(float64(d), 1) {
		t.Errorf("Distance across dimensions = %v, want +Inf", d)
	}
	nowhere := m
	nowhere.Dimension = nil
	if d := l.Distance(nowhere); d != 5 {
		t.Errorf("Distance to no dimension = %v, want 5", d)
	}
}
