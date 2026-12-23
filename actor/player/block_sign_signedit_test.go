package player

import (
	"testing"

	"github.com/helix-bedrock/world/nbtkey"
)

// TestEditSignSideTextOnly checks an edit from the client changes only a side's text and
// owner, never its colour or glow.
func TestEditSignSideTextOnly(t *testing.T) {
	side := newSignSide()
	sent := map[string]any{signTextTag: "hello", nbtkey.SignTextColor: int32(-1), nbtkey.IgnoreLighting: uint8(1)}
	editSignSide(&side, sent, "42")
	want := newSignSide()
	want.Text, want.Owner = "hello", "42"
	if side != want {
		t.Fatalf("edited side %+v, want %+v", side, want)
	}
}
