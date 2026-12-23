package mob_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/mob"
)

// TestFreezeRises checks the order BDS 1.26.70's freezing tick decides in for a mob: immune mobs
// thaw, fire stops the effect and powder snow, and a dead mob is not stopped here.
func TestFreezeRises(t *testing.T) {
	snow := func() bool { return true }
	none := func() bool { return false }
	if !mob.FreezeRises(true, false, false, none) {
		t.Error("effect: want rising")
	}
	if !mob.FreezeRises(false, false, false, snow) || mob.FreezeRises(false, false, false, none) {
		t.Error("powder snow decides without the effect")
	}
	if mob.FreezeRises(true, true, false, snow) {
		t.Error("immune: want thawing")
	}
	if mob.FreezeRises(true, false, true, snow) || mob.FreezeRises(false, false, true, snow) {
		t.Error("on fire: want thawing")
	}
}
