package vanilla_test

import (
	"testing"

	"github.com/helix-bedrock/helix/command/vanilla"
)

// TestSelectorEnd finds where a selector in a message stops.
func TestSelectorEnd(t *testing.T) {
	for text, want := range map[string]int{
		"@s b": 2, "@s,": 2, "@": 1, "@a[name=\"x]\"]y": 13, "@a[scores={a=1}] b": 16, "@a[open": 2,
	} {
		if got := vanilla.SelectorEnd(text); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}
