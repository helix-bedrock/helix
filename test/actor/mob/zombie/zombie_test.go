package zombie_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"

	"github.com/helix-bedrock/helix/actor/mob/zombie"
)

// rolls is a random that gives its numbers in turn.
type rolls struct {
	behavior.Random
	next []float32
}

// NextFloat gives the next number.
func (r *rolls) NextFloat() float32 {
	v := r.next[0]
	r.next = r.next[1:]
	return v
}

// TestBonus checks the first roll gives knockback resistance and the second a longer follow range only
// when it comes out above one.
func TestBonus(t *testing.T) {
	for _, c := range []struct {
		roll float32
		far  bool
	}{{0.5, false}, {0.75, true}} {
		knock, follow, far := zombie.Bonus(&rolls{next: []float32{0.5, c.roll}})
		if knock.Amount != 0.5*zombie.BonusKnockback || follow.Amount != c.roll*zombie.BonusRange || far != c.far {
			t.Errorf("roll %v: knockback %v, follow range %v (%v), want far %v", c.roll, knock.Amount, follow.Amount, far, c.far)
		}
		if !knock.Saved || !follow.Saved || knock.ID != zombie.BonusID() || follow.ID != zombie.BonusID() {
			t.Errorf("roll %v: a modifier is not saved under the bonus's ID", c.roll)
		}
	}
}

// TestLeaves checks only an egg, and only on a chicken, is left lying.
func TestLeaves(t *testing.T) {
	if !zombie.Leaves(itemname.Egg, entityname.Chicken) || zombie.Leaves(itemname.Egg, entityname.Horse) ||
		zombie.Leaves(itemname.IronSword, entityname.Chicken) || zombie.Leaves(itemname.Egg, "") {
		t.Error("a zombie leaves something else than an egg while it rides a chicken")
	}
}
