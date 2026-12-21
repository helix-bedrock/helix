package command

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// TestLocalPosition checks ^left ^up ^forward against a source that looks up or down: up
// tips forward as the source looks down.
func TestLocalPosition(t *testing.T) {
	for _, c := range []struct {
		yaw, pitch float32
		want       mgl32.Vec3
	}{
		{0, 0, mgl32.Vec3{5, 7, 9}}, {0, 90, mgl32.Vec3{5, -4, 8}}, {0, -90, mgl32.Vec3{5, 8, -2}}, {90, 90, mgl32.Vec3{-4, -4, 7}},
	} {
		if got := localOffset(mgl32.Vec3{1, 2, 3}, c.yaw, c.pitch, 4, 5, 6); got.Sub(c.want).Len() > 1e-4 {
			t.Errorf("yaw %v pitch %v: %v, want %v", c.yaw, c.pitch, got, c.want)
		}
	}
}
