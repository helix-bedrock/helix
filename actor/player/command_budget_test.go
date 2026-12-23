package player

import (
	"testing"
	"time"
)

// TestCommandBudget: a player starts with every credit, loses what comes after them at once, and
// earns one back every commandEvery, never more than commandCreditMax.
func TestCommandBudget(t *testing.T) {
	p := &Player{}
	now := time.Unix(1000, 0)
	spend := func(n int) (ran int) {
		for range n {
			if p.spendCommand(now) {
				ran++
			}
		}
		return ran
	}
	for _, c := range []struct {
		after time.Duration
		want  int
	}{
		{0, commandCreditMax},
		{0, 0},
		{commandEvery - time.Millisecond, 0},
		{time.Millisecond, 1},
		{3 * commandEvery, 3},
		{time.Hour, commandCreditMax},
	} {
		now = now.Add(c.after)
		if got := spend(100); got != c.want {
			t.Errorf("%v later %d of 100 commands ran, want %d", c.after, got, c.want)
		}
	}
}
