package command_test

import (
	"testing"

	"github.com/helix-bedrock/helix/command"
)

// TestMessage holds which messages BDS takes and where it stops reading the others.
func TestMessage(t *testing.T) {
	for _, line := range []string{
		"hi [x", "hi [x]", `"[hello"`, "@e", "@e[type=cow] hi", "@e [type=cow] hi", "@e[type=cow]b",
		"@x", "hi @x[", "@", "hi @", "@eb[", "a[x", "{hello", "]hello",
	} {
		if err := (&command.Scanner{Line: line, Full: line}).ReadMessage(); err != nil {
			t.Errorf("%q is refused at %d", line, err.Start)
		}
	}
	for line, at := range map[string]int{
		"[hello": 0, "[hello] hi": 0, " [two": 1, "@e[": 3, "hi @e [x": 8, "hi @e [x]": 8, "hi @e[bad=1]": 6,
		"@e[type=cow": 11, "a@e[": 4, "@e[type=cow] [x": 13, "@e[type=cow] @e[": 16,
	} {
		err := (&command.Scanner{Line: line, Full: line}).ReadMessage()
		if err == nil || !err.Syntax || err.Start != at {
			t.Errorf("%q: %+v, want a syntax error at %d", line, err, at)
		}
	}
}
