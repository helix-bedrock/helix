package player

import (
	"testing"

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
	b.columnEvent(true, true)
	if data, ok := b.buoyancyData(); !ok || data != boatColumnBuoyancyData {
		t.Fatalf("over a down column: buoyancy %q %v", data, ok)
	}
	if b.flagsTwo() != boatCollidable|1<<(protocol.EntityDataFlagOutOfControl-64) {
		t.Fatalf("over a down column: flags %b", b.flagsTwo())
	}
	for i := 1; i < boatSinkTicks; i++ {
		if b.groups.sinkDue() {
			t.Fatalf("sank after %d ticks", i)
		}
	}
	if !b.groups.sinkDue() {
		t.Fatal("did not sink after 3 s")
	}
	b.sink()
	if _, ok := b.buoyancyData(); ok || b.flagsTwo() != boatCollidable || !b.groups.noRide {
		t.Fatalf("sunk: buoyancy %v, flags %d, no ride %v", ok, b.flagsTwo(), b.groups.noRide)
	}
	b.columnEvent(false, true)
	if data, ok := b.buoyancyData(); !ok || data != boatBuoyancyData || b.groups.noRide {
		t.Fatalf("out of the column: buoyancy %q %v, no ride %v", data, ok, b.groups.noRide)
	}
	b.columnEvent(true, false)
	for range boatSinkTicks * 2 {
		if b.groups.sinkDue() {
			t.Fatal("an up column sank the boat")
		}
	}
	if !b.groups.outOfControl() {
		t.Fatal("not out of control over an up column")
	}
}
