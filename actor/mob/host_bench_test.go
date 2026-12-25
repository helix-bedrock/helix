package mob

import (
	"encoding/json"
	"testing"

	"github.com/helix-bedrock/entity/definition"
)

// BenchmarkGoalFilter is what a goal that looks for a target pays for each entity in reach: it
// allocates nothing.
func BenchmarkGoalFilter(b *testing.B) {
	f, err := definition.NewParser().ParseFilter(json.RawMessage(`{"test": "is_family", "subject": "other", "value": "player"}`))
	if err != nil {
		b.Fatal(err)
	}
	m, other := &Mob{}, &Mob{}
	b.ReportAllocs()
	for b.Loop() {
		if (resolver{m}).Eval(f, m, other, nil) {
			b.Fatal("a mob passed for a player")
		}
	}
}
