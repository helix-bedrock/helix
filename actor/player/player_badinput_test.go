package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// TestImpossibleVehicleRotation checks that a vehicle rotation that is no real number drops
// the input: the boat or mount the player steers would take it as its yaw.
func TestImpossibleVehicleRotation(t *testing.T) {
	nan := float32(math.NaN())
	for _, rot := range []mgl32.Vec2{{0, nan}, {nan, 0}, {0, float32(math.Inf(1))}} {
		pk := &packet.PlayerAuthInput{Tick: 1, VehicleRotation: protocol.Option(rot)}
		if why := impossibleInput(pk, 0); why == "" {
			t.Errorf("vehicle rotation %v taken", rot)
		}
	}
	pk := &packet.PlayerAuthInput{Tick: 1, VehicleRotation: protocol.Option(mgl32.Vec2{10, 90})}
	if why := impossibleInput(pk, 0); why != "" {
		t.Errorf("real vehicle rotation dropped: %s", why)
	}
}
