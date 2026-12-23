package effect_test

import (
	"testing"

	"github.com/helix-bedrock/helix/game/effect"
)

// TestLoadDuplicateID loads two saved effects with the same ID: they merge into one, the
// stronger taking over and the weaker longer one kept behind it, as BDS adds each in turn.
func TestLoadDuplicateID(t *testing.T) {
	weak := effect.Instance{ID: 1, Amplifier: 0, Duration: 400}
	strong := effect.Instance{ID: 1, Amplifier: 2, Duration: 100}
	other := effect.Instance{ID: 5, Duration: 50}
	data := map[string]any{effect.Tag: []any{weak.NBT(), other.NBT(), strong.NBT()}}
	l := effect.Load(data)
	if len(l) != 2 || l[0].ID != 1 || l[1].ID != 5 {
		t.Fatalf("loaded %+v, want IDs 1 and 5 once each", l)
	}
	if l[0].Amplifier != 2 || l[0].Duration != 100 {
		t.Errorf("effect 1 is %d for %d, want 2 for 100", l[0].Amplifier, l[0].Duration)
	}
	if len(l[0].Stored()) != 1 || l[0].Stored()[0].Amplifier != 0 || l[0].Stored()[0].Duration != 400 {
		t.Errorf("stored behind effect 1: %+v", l[0].Stored())
	}
}
