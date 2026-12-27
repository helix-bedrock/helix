package sim_test

import (
	"context"
	"testing"
	"time"
)

// TestPackStack checks what /packstack prints of a world with one behaviour pack, as BDS 1.26.70
// words it.
func TestPackStack(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w := functionServer(ctx, t, functionWorld(t))
	defer func() { _ = w.Close() }()
	const none = "+No packs found"
	const long = "+Pack Name: p\n  UUID: 11111111-2222-4333-8444-5555555555aa\n  Type: Behavior\n  Version: 1.0.0\n\n"
	for line, want := range map[string]string{
		"packstack client":                         none,
		"packstack client verbose exclude-vanilla": none,
		"packstack server":                         "+p (1.0.0)\n",
		"packstack server verbose":                 long,
		"packstack server verbose exclude-vanilla": long,
	} {
		if got := console(w, line); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
	for _, line := range []string{"packstack", "packstack server exclude-vanilla", "packstack server bogus"} {
		if got := console(w, line); got == "" || got[0] != '-' {
			t.Errorf("%s: %q, want a syntax error", line, got)
		}
	}
}
