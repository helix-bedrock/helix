package player

import (
	"testing"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/redstone"
)

// TestRedstoneTicksTake checks what the view shows of the region's record: the last
// evaluation that changed something for a second while the world runs, and exactly the last
// evaluation while frozen, grey once the world stands at a later tick.
func TestRedstoneTicksTake(t *testing.T) {
	two := []circuit.PartChange{{Pos: redstone.Pos{X: 1}, Phase: circuit.PhaseProducer, Strength: 15}, {Pos: redstone.Pos{X: 2}, Phase: circuit.PhaseOther, Strength: 14}}
	v := &redstoneTicksView{}
	// The first answer only turns the record on: nothing is known of its evaluation's tick.
	if show, _ := v.take(two, 7, 0, 100, false); show {
		t.Fatal("the first answer is shown")
	}
	if show, dim := v.take(two, 8, 102, 102, false); !show || dim || len(v.changes) != 2 {
		t.Fatalf("new evaluation: show %v, dim %v, %d changes", show, dim, len(v.changes))
	}
	// An evaluation with no change leaves the numbers while the world runs, for a second.
	if show, _ := v.take(nil, 9, 104, 104, false); !show || len(v.changes) != 2 {
		t.Fatal("an empty evaluation cleared the numbers while running")
	}
	if show, _ := v.take(nil, 18, 122, 122, false); !show {
		t.Fatal("numbers gone before a second passed")
	}
	if show, _ := v.take(nil, 19, 124, 124, false); show {
		t.Fatal("numbers still shown after a second")
	}
	// Frozen: numbers that are not the last evaluation's are not shown.
	if show, _ := v.take(nil, 19, 124, 124, true); show {
		t.Fatal("frozen: numbers of an evaluation before the last one shown")
	}
	// A step that evaluates and changes one part shows it bright; the next step, with no
	// evaluation, turns it grey; a stepped evaluation with no change clears.
	if show, dim := v.take(two[:1], 20, 126, 126, true); !show || dim || len(v.changes) != 1 {
		t.Fatalf("stepped evaluation: show %v, dim %v, %d changes", show, dim, len(v.changes))
	}
	if show, dim := v.take(two[:1], 20, 126, 127, true); !show || !dim {
		t.Fatalf("step without evaluation: show %v, dim %v", show, dim)
	}
	if show, _ := v.take(nil, 21, 128, 128, true); show {
		t.Fatal("a stepped evaluation with no change left the numbers")
	}
	if n := testing.AllocsPerRun(50, func() { v.take(two, v.round+1, 130, 130, true) }); n != 0 {
		t.Errorf("take allocates %v times", n)
	}
}

// TestRedstoneTicksOrderText checks the order label: number in the phase's colour, strength
// in grey, "lock" for a lock change, all grey when dim.
func TestRedstoneTicksOrderText(t *testing.T) {
	cases := []struct {
		order int
		c     circuit.PartChange
		dim   bool
		want  string
	}{
		{1, circuit.PartChange{Phase: circuit.PhaseProducer, Strength: 15}, false, "§61 §7=15"},
		{12, circuit.PartChange{Phase: circuit.PhaseOther, Strength: 0}, false, "§a12 §7=0"},
		{3, circuit.PartChange{Phase: circuit.PhaseLock, Strength: 15}, false, "§d3 §7lock"},
		{4, circuit.PartChange{Phase: circuit.PhaseOther, Strength: 7}, true, "§74 §7=7"},
	}
	var buf []byte
	for _, c := range cases {
		buf = redstoneTicksOrderText(buf[:0], c.order, &c.c, c.dim)
		if string(buf) != c.want {
			t.Errorf("order %d: %q, want %q", c.order, buf, c.want)
		}
	}
}
