package mob_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
)

// TestStateTesterSelf checks that the tester of the mob alone is the one boxed once, and any
// other pair gets its own.
func TestStateTesterSelf(t *testing.T) {
	_, in := mob.InsideMob(inside.Open(), mob.Bare{})
	_, near := mob.InsideMob(inside.Open(), mob.Bare{})
	for _, c := range []struct {
		name        string
		self, other behavior.Actor
	}{{"self", in.StateActor, nil}, {"pair", in.StateActor, near.StateActor}, {"other mob's", near.StateActor, nil}} {
		self, other, ok := mob.InsideTester(inside.Open(), in.StateTester(c.self, c.other))
		if !ok || self != c.self || other != c.other {
			t.Fatalf("%s tester is of %#v and %#v", c.name, self, other)
		}
	}
	if n := testing.AllocsPerRun(100, func() { in.StateTester(in.StateActor, nil) }); n != 0 {
		t.Errorf("the mob's own tester is boxed anew, %v allocations", n)
	}
}

// BenchmarkStateTesterSelf asks for the mob's own tester, as its state components do
// several times a tick.
func BenchmarkStateTesterSelf(b *testing.B) {
	_, in := mob.InsideMob(inside.Open(), mob.Bare{})
	b.ReportAllocs()
	for b.Loop() {
		_ = in.StateTester(in.StateActor, nil)
	}
}

// BenchmarkFilterTest runs the filter most mobs run every tick: hurt_on_condition's lava.
func BenchmarkFilterTest(b *testing.B) {
	f, err := definition.NewParser().ParseFilter([]byte(`{"test": "in_lava", "subject": "self", "operator": "==", "value": true}`))
	if err != nil {
		b.Fatal(err)
	}
	_, in := mob.InsideMob(inside.Open(), mob.Bare{})
	self := in.StateTester(in.StateActor, nil)
	b.ReportAllocs()
	for b.Loop() {
		if f.Eval(self) {
			b.Fatal("in lava")
		}
	}
}
