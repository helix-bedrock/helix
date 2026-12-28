package horse

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
)

// always is a random that always draws 0.
type always struct{ behavior.Random }

// NextInt always draws 0.
func (always) NextInt(int32) int32 { return 0 }

// TestGraze grazes for 50 ticks, and stops at once when the horse walks on.
func TestGraze(t *testing.T) {
	var g Graze
	if g.Tick(always{}, false, false) {
		t.Fatal("grazes off grass")
	}
	n := 0
	for g.Tick(always{}, true, false) {
		n++
	}
	if n != grazeLong {
		t.Errorf("grazed for %d ticks", n)
	}
	if !g.Tick(always{}, true, false) || g.Tick(always{}, true, true) {
		t.Error("a walking horse grazes on")
	}
}
