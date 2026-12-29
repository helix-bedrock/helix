package sim_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/debug/sim"
)

// edgeSize is the side of the square TestEdgePush keeps ticking: one chunk on each side of 0.
const edgeSize = 32

// edgeCase is a piston that pushes a chest full of diamonds one block on, from x towards dx.
type edgeCase struct {
	name string
	x    int
	dx   int
}

// lines builds the case at row z: a piston behind the chest, powered once everything stands.
func (c edgeCase) lines(z int) (build, power []string) {
	const y = 100
	face := 4 // towards +x: a piston's sides are the other way round
	if c.dx < 0 {
		face = 5
	}
	chest, piston, power1 := c.x, c.x-c.dx, c.x-2*c.dx
	build = []string{
		fmt.Sprintf("setblock %d %d %d chest", chest, y, z),
		fmt.Sprintf("replaceitem block %d %d %d slot.container 0 %s 7", chest, y, z, itemname.Diamond),
		fmt.Sprintf("setblock %d %d %d piston [\"facing_direction\"=%d]", piston, y, z, face),
	}
	power = []string{fmt.Sprintf("setblock %d %d %d redstone_block", power1, y, z)}
	return build, power
}

// TestEdgePush has pistons push chests full of diamonds over the last ticking block row of the loaded square, out of
// it, and the same in its middle, then restarts the server twice: every diamond is still saved exactly once.
func TestEdgePush(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	cases := []edgeCase{
		{"middle", 0, 1}, {"east edge", edgeSize/2 - 1, 1}, {"west edge", -edgeSize / 2, -1},
		{"east into", edgeSize/2 - 2, 1}, {"west into", -edgeSize/2 + 1, -1},
	}
	w, err := sim.Start(ctx, sim.Config{Dir: dir}, edgeSize)
	if err != nil {
		t.Fatal(err)
	}
	runLines(t, w, []string{"gamerule domobspawning false"})
	var power []string
	for i, c := range cases {
		b, p := c.lines(-12 + 3*i)
		runLines(t, w, b)
		power = append(power, p...)
	}
	passTicks(t, w, 4)
	runLines(t, w, power)
	passTicks(t, w, 20)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	want := 7 * len(cases)
	for round := range 3 {
		got, where := savedItems(t, filepath.Join(dir, "sim"))
		t.Logf("round %d: %d diamonds: %v", round, got[itemname.Diamond], where[itemname.Diamond])
		if got[itemname.Diamond] != want {
			t.Errorf("round %d: %d diamonds saved, want %d: %v", round, got[itemname.Diamond], want, where[itemname.Diamond])
		}
		if w, err = sim.Start(ctx, sim.Config{Dir: dir}, edgeSize); err != nil {
			t.Fatal(err)
		}
		passTicks(t, w, 20)
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
