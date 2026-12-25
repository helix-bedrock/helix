package guardian_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/mob/guardian"
)

// TestCurseDue checks an elder looks once a round, whatever its ID's sign.
func TestCurseDue(t *testing.T) {
	for _, id := range []int64{0, 7, -7, -4294967295} {
		n := 0
		for tick := range int64(3 * guardian.CurseEvery) {
			if guardian.CurseDue(id, tick) {
				n++
			}
		}
		if n != 3 {
			t.Errorf("ID %d: %d looks in 3 rounds", id, n)
		}
	}
}

// TestRenews checks which mining fatigue the curse replaces.
func TestRenews(t *testing.T) {
	for _, c := range []struct {
		amplifier, left int32
		want            bool
	}{
		{1, -1, true},
		{2, -1, false},
		{2, 1199, true},
		{2, 1200, false},
		{3, 10, true},
	} {
		if got := guardian.Renews(c.amplifier, c.left); got != c.want {
			t.Errorf("Renews(%d, %d) = %t", c.amplifier, c.left, got)
		}
	}
}
