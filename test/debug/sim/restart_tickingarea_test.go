package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
)

// TestRestartTickingArea starts a world with a ticking area far from everything else a few times: its mobs are found
// and its hopper moves items after every start.
func TestRestartTickingArea(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	conf := sim.Config{Dir: t.TempDir()}
	for i := range 4 {
		w, err := sim.Start(ctx, conf, 16)
		if err != nil {
			t.Fatal(err)
		}
		works := func(line string) {
			t.Helper()
			eventually(t, line, func() bool {
				out := w.Server.RunCommandAndWait(line).Messages()
				return len(out) > 0 && out[0].Success
			})
		}
		if i == 0 {
			runLines(t, w, []string{"tickingarea add 400 0 400 420 0 420 far"})
			works("setblock 405 99 405 bedrock")
			runLines(t, w, []string{
				"setblock 405 100 405 chest", "setblock 405 101 405 hopper", "summon armor_stand 408.5 100 408.5 0 0 minecraft:entity_spawned stand",
			})
		}
		works("tag @e[name=stand] add seen")
		works("tag @e[name=stand] remove seen")
		works("replaceitem block 405 101 405 slot.container 0 diamond 1")
		// It takes a second one once the hopper has passed the first on.
		works("replaceitem block 405 101 405 slot.container 0 keep diamond 1")
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
