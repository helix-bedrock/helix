package command_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/command"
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
		if got := command.LocalOffset(mgl32.Vec3{1, 2, 3}, c.yaw, c.pitch, 4, 5, 6); got.Sub(c.want).Len() > 1e-4 {
			t.Errorf("yaw %v pitch %v: %v, want %v", c.yaw, c.pitch, got, c.want)
		}
	}
}

// TestCoordNumbers checks which numbers a coordinate may be: a point first needs a sign or ~.
func TestCoordNumbers(t *testing.T) {
	for s, want := range map[string]bool{
		"1.": true, "-.5": true, "+.5": true, "~.5": true, "~": true, "^-3.4": true, "+1": true,
		".5": false, "+-2": false, "1-2": false, "1e3": false, "~-": false, "-": false,
	} {
		if _, _, ok := (&command.Scanner{Line: s, Full: s}).ReadCoord(); ok != want {
			t.Errorf("%q: read %v, want %v", s, ok, want)
		}
	}
}
