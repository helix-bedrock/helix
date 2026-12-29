package player

import (
	"testing"
	"time"
)

// TestCommandBudget: a player starts with every credit, loses what comes after them at once, and
// earns one back every Every, never more than Burst, for the default budget and one from the
// settings. An operator has no budget.
func TestCommandBudget(t *testing.T) {
	for _, b := range []CommandBudget{{}, {Burst: 3, Every: time.Second}} {
		b = b.withDefaults()
		p := &Player{s: &Host{commandBudget: b}}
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
			{0, b.Burst},
			{0, 0},
			{b.Every - time.Millisecond, 0},
			{time.Millisecond, 1},
			{2 * b.Every, 2},
			{time.Hour, b.Burst},
		} {
			now = now.Add(c.after)
			if got := spend(100); got != c.want {
				t.Errorf("%+v: %v later %d of 100 commands ran, want %d", b, c.after, got, c.want)
			}
		}
		p.abilities.Permission = PermissionOperator
		if got := spend(100); got != 100 {
			t.Errorf("%+v: an operator ran %d of 100 commands", b, got)
		}
	}
}
