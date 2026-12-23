package player

import (
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/world"
)

// TestRegionPanel checks the regions panel: size, tick rates coloured by how good they are,
// the last and mean tick time, each row adding up its parts of the tick, and no allocations.
func TestRegionPanel(t *testing.T) {
	var pt world.PhaseTimes
	pt.Ticks = 100
	pt.Last[world.PhaseEntities], pt.Mean[world.PhaseEntities] = 1500*time.Microsecond, time.Millisecond
	pt.Last[world.PhaseMovement], pt.Last[world.PhaseFlush] = 250*time.Microsecond, 250*time.Microsecond
	pt.Mean[world.PhaseFlush] = 100 * time.Microsecond
	pt.Last[world.PhaseDrain], pt.Last[world.PhaseHandOff] = 10*time.Microsecond, 20*time.Microsecond
	pt.LastTotal, pt.MeanTotal = 2030*time.Microsecond, 1100*time.Microsecond
	all := world.TickTimeStats{Samples: 100, Mean: 2 * time.Millisecond, P95: 5 * time.Millisecond}
	out, lines := appendRegionPanel(nil, 7, 64, 2, 310, 20, 14.25, pt, all)
	text := string(out)
	for _, want := range []string{
		"§eRegion 7 §f64 chunks · 2 players · 310 entities",
		"§7TPS: server §a20.0 §7· region §c14.2",
		"§7Tick ms: last §f2.03 §7· avg §f1.10 §7(100 ticks)",
		" §7mobs, entities §f1.50 §7· §f1.00",
		" §7network send §f0.50 §7· §f0.10",
		" §7redstone §f0.00 §7· §f0.00",
		" §7other §f0.03 §7· §f0.00",
		"§7All regions ms: avg §f2.00 §7· p95 §f5.00",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("panel lacks %q:\n%s", want, text)
		}
	}
	if got := strings.Count(text, "\n") + 1; got != lines || lines != len(regionRows)+4 {
		t.Errorf("%d lines reported, text has %d, want %d", lines, got, len(regionRows)+4)
	}
	buf := make([]byte, 0, 1024)
	if n := testing.AllocsPerRun(100, func() { buf, _ = appendRegionPanel(buf[:0], 7, 64, 2, 310, 20, 17, pt, all) }); n != 0 {
		t.Errorf("the panel allocates %v times", n)
	}
}

// TestRegionRowsCoverTick checks every part of a region tick is counted in exactly one row,
// so the rows add up to the tick.
func TestRegionRowsCoverTick(t *testing.T) {
	var seen [world.PhaseCount]int
	for _, row := range regionRows {
		for _, p := range row.phases {
			seen[p]++
		}
	}
	for p, n := range seen {
		if n != 1 {
			t.Errorf("part %s is in %d rows, want 1", world.PhaseName(p), n)
		}
	}
}
