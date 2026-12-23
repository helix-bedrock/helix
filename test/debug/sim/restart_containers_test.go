package sim_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/world/cube"
)

// TestRestartContainers changes what each kind of container holds after a restart and looks again after the next one:
// what was put in is there, what was taken out is gone.
func TestRestartContainers(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	kinds := []string{"chest", "trapped_chest", "barrel", "undyed_shulker_box", "red_shulker_box", "hopper", "dispenser", "dropper", "crafter", "furnace", "brewing_stand"}
	scene := midway{corner: cube.Pos{0, 99, 0}, size: [3]int32{int32(2 * len(kinds)), 3, 1}} //nolint:gosec // a few kinds
	fill := func(slot int, item string, n int) (lines []string) {
		for i := range kinds {
			lines = append(lines, fmt.Sprintf("replaceitem block %d 100 0 slot.container %d %s %d", 2*i, slot, item, n))
		}
		return lines
	}
	place := append(make([]string, 0, 1+2*len(kinds)), fmt.Sprintf("fill 0 99 0 %d 99 0 bedrock", scene.size[0]-1))
	for i, k := range kinds {
		place = append(place, fmt.Sprintf("setblock %d 100 0 %s", 2*i, k))
	}
	conf := sim.Config{Dir: t.TempDir()}
	for i, lines := range [][]string{append(place, fill(0, "diamond", 5)...), append(fill(0, "air", 1), fill(1, "emerald", 3)...), nil} {
		w, err := sim.Start(ctx, conf, 64)
		if err != nil {
			t.Fatal(err)
		}
		clock := w.Dim.Scheduler()
		clock.Freeze()
		runLines(t, w, lines)
		sprint(t, clock, 1)
		if i == 2 {
			end := midwayState(ctx, t, w, scene)
			for i, k := range kinds {
				if got := end[fmt.Sprintf("%d 100 0", 2*i)]; !strings.HasSuffix(got, "] minecraft:emerald*3") {
					t.Errorf("%s ends as %q, want 3 emeralds only", k, got)
				}
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
