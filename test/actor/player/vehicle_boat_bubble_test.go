package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/protocol"
)

// TestBoatColumnGroups runs boat.json's bubble column events: entering a down column makes
// the boat out of control with flat buoyancy, sinks it 3 seconds later without buoyancy or
// rideable, and leaving the column brings floating and riding back.
func TestBoatColumnGroups(t *testing.T) {
	b := playertest.Open(t, player.Start{}).HostIn.NewBoat(0, false)
	if data, ok := playertest.Boat(b).Buoyancy(); !ok || data != player.BoatBuoyancyData || playertest.Boat(b).FlagsTwo() != player.BoatCollidable {
		t.Fatalf("a new boat: buoyancy %q %v, flags %d", data, ok, playertest.Boat(b).FlagsTwo())
	}
	playertest.Boat(b).Motion.Columns.Touch(true, false)
	if data, ok := playertest.Boat(b).Buoyancy(); !ok || data != player.BoatColumnBuoyancyData {
		t.Fatalf("over a down column: buoyancy %q %v", data, ok)
	}
	if playertest.Boat(b).FlagsTwo() != player.BoatCollidable|1<<(protocol.EntityDataFlagOutOfControl-64) {
		t.Fatalf("over a down column: flags %b", playertest.Boat(b).FlagsTwo())
	}
	for i := 1; i < vehicle.SinkTicks; i++ {
		if playertest.Boat(b).Motion.Columns.SinkDue() {
			t.Fatalf("sank after %d ticks", i)
		}
	}
	if !playertest.Boat(b).Motion.Columns.SinkDue() {
		t.Fatal("did not sink after 3 s")
	}
	playertest.Boat(b).Sink()
	if _, ok := playertest.Boat(b).Buoyancy(); ok || playertest.Boat(b).FlagsTwo() != player.BoatCollidable || !playertest.Boat(b).Motion.Columns.NoRide {
		t.Fatalf("sunk: buoyancy %v, flags %d, no ride %v", ok, playertest.Boat(b).FlagsTwo(), playertest.Boat(b).Motion.Columns.NoRide)
	}
	playertest.Boat(b).Motion.Columns.Touch(false, false)
	if data, ok := playertest.Boat(b).Buoyancy(); !ok || data != player.BoatBuoyancyData || playertest.Boat(b).Motion.Columns.NoRide {
		t.Fatalf("out of the column: buoyancy %q %v, no ride %v", data, ok, playertest.Boat(b).Motion.Columns.NoRide)
	}
	playertest.Boat(b).Motion.Columns.Touch(false, true)
	for range vehicle.SinkTicks * 2 {
		if playertest.Boat(b).Motion.Columns.SinkDue() {
			t.Fatal("an up column sank the boat")
		}
	}
	if !playertest.Boat(b).Motion.Columns.OutOfControl() {
		t.Fatal("not out of control over an up column")
	}
}
