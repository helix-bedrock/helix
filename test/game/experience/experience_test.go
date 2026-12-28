package experience_test

import (
	"testing"

	"github.com/helix-bedrock/helix/game/experience"
)

// TestExperience checks BDS's orb sizes and level sums.
func TestExperience(t *testing.T) {
	for amount, want := range map[int32]int32{1: 1, 2: 1, 3: 3, 6: 3, 7: 7, 16: 7, 17: 17, 2476: 1237, 2477: 2477} {
		if got := experience.OrbSize(amount); got != want {
			t.Errorf("orb of %d = %d, want %d", amount, got, want)
		}
	}
	for level, want := range map[int32]int32{0: 7, 14: 35, 15: 37, 29: 107, 30: 112} {
		if got := experience.ForLevel(level); got != want {
			t.Errorf("level %d costs %d, want %d", level, got, want)
		}
	}
	var reached []int32
	level, progress := experience.Gain(0, 0, 16, func(l int32) { reached = append(reached, l) })
	if level != 2 || progress > 1e-3 || len(reached) != 2 {
		t.Errorf("16 from nothing: level %d progress %v reached %v", level, progress, reached)
	}
}
