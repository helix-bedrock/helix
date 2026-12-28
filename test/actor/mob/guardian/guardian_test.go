package guardian_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/mob/guardian"
)

// TestCurseDue checks an elder looks once a round, whatever its ID's sign.
func TestCurseDue(t *testing.T) {
	for _, id := range []int64{0, 7, -7, -4294967295} {
		n := 0
		for age := range int32(3 * guardian.CurseEvery) {
			if guardian.CurseDue(id, age) {
				n++
			}
		}
		if n != 3 {
			t.Errorf("ID %d: %d looks in 3 rounds", id, n)
		}
	}
}

// TestCurseDueInOrder checks elders made one after the other look one tick after the other, the
// last one first.
func TestCurseDueInOrder(t *testing.T) {
	const last = -4294967286 // the tenth entity
	for i, id := range []int64{last, last - 1, last - 2} {
		if age := int32(guardian.CurseEvery - 10 + i); !guardian.CurseDue(id, age) {
			t.Errorf("ID %d does not look at age %d", id, age)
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
