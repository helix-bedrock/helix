package world

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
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
		if got := LookVector(c.yaw, c.pitch); !near(got, c.want) {
			t.Errorf("LookVector(%v, %v) = %v, want %v", c.yaw, c.pitch, got, c.want)
		}
	}
	for yaw := float32(-360); yaw <= 360; yaw += 7.5 {
		for pitch := float32(-90); pitch <= 90; pitch += 7.5 {
			y, p := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
			old := mgl32.Vec3{float32(-math.Sin(y) * math.Cos(p)), float32(-math.Sin(p)), float32(math.Cos(y) * math.Cos(p))}
			got := Rotation{Yaw: yaw, Pitch: pitch, HeadYaw: 45}.Direction()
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
		if got := BlockAt(c.v); got != c.want {
			t.Errorf("BlockAt(%v) = %v, want %v", c.v, got, c.want)
		}
	}
}
