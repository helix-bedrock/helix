package mob

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
)

// TestStateTesterSelf checks that the tester of the mob alone is the one boxed once, and any
// other pair gets its own.
func TestStateTesterSelf(t *testing.T) {
	m := &Mob{}
	m.selfTester = tester{m: m, self: stateMob{m}}
	if got, ok := m.stateTester(stateMob{m}, nil).(tester); !ok || got.self != (stateMob{m}) || got.other != nil {
		t.Fatalf("self tester %#v", got)
	}
	other := &Mob{}
	got, ok := m.stateTester(stateMob{m}, stateMob{other}).(tester)
	if !ok || got.other != (stateMob{other}) {
		t.Fatalf("pair tester %#v", got)
	}
	if got, ok := m.stateTester(stateMob{other}, nil).(tester); !ok || got.self != (stateMob{other}) {
		t.Fatalf("other mob's tester %#v", got)
	}
}

// BenchmarkStateTesterSelf asks for the mob's own tester, as its state components do
// several times a tick.
func BenchmarkStateTesterSelf(b *testing.B) {
	m := &Mob{}
	m.selfTester = tester{m: m, self: stateMob{m}}
	var self behavior.Actor = stateMob{m}
	b.ReportAllocs()
	for b.Loop() {
		_ = m.stateTester(self, nil)
	}
}

// BenchmarkFilterTest runs the filter most mobs run every tick: hurt_on_condition's lava.
func BenchmarkFilterTest(b *testing.B) {
	f, err := definition.NewParser().ParseFilter([]byte(`{"test": "in_lava", "subject": "self", "operator": "==", "value": true}`))
	if err != nil {
		b.Fatal(err)
	}
	m := &Mob{}
	m.selfTester = tester{m: m, self: stateMob{m}}
	b.ReportAllocs()
	for b.Loop() {
		if f.Eval(m.selfTester) {
			b.Fatal("in lava")
		}
	}
}
