package piglin_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/actor/mob/piglin"
)

// TestPortalSpot checks the piglin stands beside the portal's plane, never in it.
func TestPortalSpot(t *testing.T) {
	floor := mgl32.Vec3{4, 60, -3}
	if got, want := piglin.PortalSpot(floor, true), (mgl32.Vec3{5.5, 61.1, -2.5}); !got.ApproxEqual(want) {
		t.Errorf("along Z: %v, want %v", got, want)
	}
	if got, want := piglin.PortalSpot(floor, false), (mgl32.Vec3{4.5, 61.1, -1.5}); !got.ApproxEqual(want) {
		t.Errorf("along X: %v, want %v", got, want)
	}
}

// TestPortalSpawns checks peaceful never spawns one and each difficulty adds one roll.
func TestPortalSpawns(t *testing.T) {
	for difficulty := range int32(4) {
		n := int32(0)
		for roll := range int32(piglin.PortalOdds) {
			if piglin.PortalSpawns(roll, difficulty) {
				n++
			}
		}
		if n != difficulty {
			t.Errorf("difficulty %d: %d of %d rolls", difficulty, n, piglin.PortalOdds)
		}
	}
}
