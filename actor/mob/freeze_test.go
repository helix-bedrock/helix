package mob

import "testing"

// TestFreezeRises checks the order BDS 1.26.70's freezing tick decides in for a mob: immune mobs
// thaw, fire stops the effect and powder snow, and a dead mob is not stopped here.
func TestFreezeRises(t *testing.T) {
	snow := func() bool { return true }
	none := func() bool { return false }
	if !freezeRises(true, false, false, none) {
		t.Error("effect: want rising")
	}
	if !freezeRises(false, false, false, snow) || freezeRises(false, false, false, none) {
		t.Error("powder snow decides without the effect")
	}
	if freezeRises(true, true, false, snow) {
		t.Error("immune: want thawing")
	}
	if freezeRises(true, false, true, snow) || freezeRises(false, false, true, snow) {
		t.Error("on fire: want thawing")
	}
}
