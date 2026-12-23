package player

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/protocol"
)

// TestBoatColumnGroups runs boat.json's bubble column events: entering a down column makes
// the boat out of control with flat buoyancy, sinks it 3 seconds later without buoyancy or
// rideable, and leaving the column brings floating and riding back.
func TestBoatColumnGroups(t *testing.T) {
	b := (&Host{}).newBoat(0, false)
	if data, ok := b.buoyancyData(); !ok || data != boatBuoyancyData || b.flagsTwo() != boatCollidable {
		t.Fatalf("a new boat: buoyancy %q %v, flags %d", data, ok, b.flagsTwo())
	}
	b.motion.Columns.Touch(true, false)
	if data, ok := b.buoyancyData(); !ok || data != boatColumnBuoyancyData {
		t.Fatalf("over a down column: buoyancy %q %v", data, ok)
	}
	if b.flagsTwo() != boatCollidable|1<<(protocol.EntityDataFlagOutOfControl-64) {
		t.Fatalf("over a down column: flags %b", b.flagsTwo())
	}
	for i := 1; i < vehicle.SinkTicks; i++ {
		if b.motion.Columns.SinkDue() {
			t.Fatalf("sank after %d ticks", i)
		}
	}
	if !b.motion.Columns.SinkDue() {
		t.Fatal("did not sink after 3 s")
	}
	b.sink()
	if _, ok := b.buoyancyData(); ok || b.flagsTwo() != boatCollidable || !b.motion.Columns.NoRide {
		t.Fatalf("sunk: buoyancy %v, flags %d, no ride %v", ok, b.flagsTwo(), b.motion.Columns.NoRide)
	}
	b.motion.Columns.Touch(false, false)
	if data, ok := b.buoyancyData(); !ok || data != boatBuoyancyData || b.motion.Columns.NoRide {
		t.Fatalf("out of the column: buoyancy %q %v, no ride %v", data, ok, b.motion.Columns.NoRide)
	}
	b.motion.Columns.Touch(false, true)
	for range vehicle.SinkTicks * 2 {
		if b.motion.Columns.SinkDue() {
			t.Fatal("an up column sank the boat")
		}
	}
	if !b.motion.Columns.OutOfControl() {
		t.Fatal("not out of control over an up column")
	}
}
