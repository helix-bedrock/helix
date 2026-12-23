package world_test

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
)

// localKeyA, localKeyB and localKeyC are system keys as systems use them: empty structs
// and pointers.
type (
	localKeyA struct{}
	localKeyB struct{}
	localKeyC struct{ _ byte }
)

// TestRegionLocal checks Local makes a value once per key and gives it back after.
func TestRegionLocal(t *testing.T) {
	r := &world.Region{}
	p := &localKeyC{}
	made := 0
	mk := func() any { made++; return made }
	for range 3 {
		for _, k := range []any{localKeyA{}, localKeyB{}, p} {
			r.Local(k, mk)
		}
	}
	if made != 3 || r.Local(localKeyB{}, mk) != 2 || r.Local(p, mk) != 3 {
		t.Fatalf("made %d, B %v, p %v", made, r.Local(localKeyB{}, mk), r.Local(p, mk))
	}
}

// BenchmarkRegionLocal looks up the last of seven system keys, as a region with every
// system's state does.
func BenchmarkRegionLocal(b *testing.B) {
	r := &world.Region{}
	keys := []any{localKeyA{}, &localKeyC{}, &localKeyC{}, &localKeyC{}, &localKeyC{}, &localKeyC{}, localKeyB{}}
	for _, k := range keys {
		r.Local(k, func() any { return 1 })
	}
	newFn := func() any { return 0 }
	b.ReportAllocs()
	for b.Loop() {
		r.Local(localKeyB{}, newFn)
	}
}
