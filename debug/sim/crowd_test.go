package sim

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/chunk"
)

// ticksOf are the ticks of one region with players, one each every from the first at from up to to.
func ticksOf(id uint64, from, to, every time.Duration) (out []ranTick) {
	for at := from; at < to; at += every {
		out = append(out, ranTick{key: regionKey{0, id}, start: at, took: time.Millisecond, viewers: 1})
	}
	return out
}

// TestRates checks the slowest region is found by the ticks it finished: one that keeps up, one at
// half the rate, one that stops for good and one that merged away.
func TestRates(t *testing.T) {
	const took = 30 * time.Second
	alive := func(ids ...uint64) map[regionKey]*regionTicks {
		out := map[regionKey]*regionTicks{}
		for _, id := range ids {
			out[regionKey{0, id}] = &regionTicks{alive: true}
		}
		return out
	}
	good := ticksOf(1, 0, took, world.TickDuration)
	for name, c := range map[string]struct {
		ticks        []ranTick
		alive        []uint64
		slowest, dip float64
	}{
		"keeps up":    {good, []uint64{1}, 20, 20},
		"half":        {append(ticksOf(2, 0, took, 2*world.TickDuration), good...), []uint64{1, 2}, 10, 10},
		"stops":       {append(ticksOf(2, 0, took/2, world.TickDuration), good...), []uint64{1, 2}, 10, 0},
		"never ticks": {good, []uint64{1, 2}, 0, 0},
		"merged away": {append(ticksOf(2, 0, took/2, world.TickDuration), good...), []uint64{1}, 20, 20},
		"too short":   {append(ticksOf(2, took-rateWindow/2, took, 4*world.TickDuration), good...), []uint64{1, 2}, 20, 20},
	} {
		r := rates(c.ticks, alive(c.alive...), [world.PhaseCount]time.Duration{}, took)
		if r.Slowest != c.slowest || r.Dip != c.dip {
			t.Errorf("%s: slowest %.2f dip %.2f, want %.2f and %.2f", name, r.Slowest, r.Dip, c.slowest, c.dip)
		}
	}
}

// TestDeal checks any first few players have about the mix's shares.
func TestDeal(t *testing.T) {
	roles, err := parseMix("")
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, r := range roles {
		total += r.share
	}
	for _, n := range []int{25, 100} {
		got := make([]int, len(roles))
		for _, s := range deal(roles, n) {
			got[s.role]++
		}
		for i, r := range roles {
			if want := r.share * n / total; got[i] < want || got[i] > want+1 {
				t.Errorf("%d players: %d of role %s, want %d or one more", n, got[i], r.name, want)
			}
		}
	}
	for _, bad := range []string{"nobody=5", "town=x", "town=0"} {
		if _, err := parseMix(bad); err == nil {
			t.Errorf("mix %q taken", bad)
		}
	}
}

// TestBody checks a body falls to the ground and stands, climbs one block and stops at two.
func TestBody(t *testing.T) {
	a, err := newAtlas(slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	stone, _ := a.blocks.Block(blockname.Stone)
	key := sectionKey{0, 0, 0, 0}
	a.hold(key.chunk())
	st, err := chunk.NewRawStorage(1, make([]uint32, chunk.WordCount(1)), []uint32{a.blocks.Air(), stone})
	if err != nil {
		t.Fatal(err)
	}
	a.sections[key] = st
	for x := range int32(16) {
		for z := range int32(16) {
			a.set(0, protocol.BlockPos{x, 0, z}, stone)
			if x >= 6 {
				a.set(0, protocol.BlockPos{x, 1, z}, stone)
			}
			if x >= 10 {
				a.set(0, protocol.BlockPos{x, 2, z}, stone)
				a.set(0, protocol.BlockPos{x, 3, z}, stone)
			}
		}
	}
	o := body{feet: mgl32.Vec3{2.5, 5, 8.5}}
	for range 40 {
		o.step(a, 0, 0)
	}
	if o.feet[1] != 1 || !o.ground {
		t.Fatalf("fell to %v, on the ground %v", o.feet, o.ground)
	}
	for range 100 {
		o.step(a, walkSpeed, 0)
	}
	for range 20 {
		o.step(a, 0, 0)
	}
	if o.feet[1] != 2 || o.feet[0] > 10-bodyHalfWidth+touching || o.feet[0] < 9 {
		t.Errorf("walked to %v, want one block up and against the wall at 10", o.feet)
	}
}

// TestCrowdHistory checks a run is compared with the last valid one of its kind only.
func TestCrowdHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	run := func(kind string, cores float64, invalid ...string) (string, []string) {
		r := CrowdReport{Kind: kind, Commit: kind, Invalid: invalid, Steps: []CrowdStep{{Players: 50, Cores: cores}}}
		against, slower, err := r.Remember(path, DefaultNoise)
		if err != nil {
			t.Fatal(err)
		}
		return against, slower
	}
	if against, _ := run("short", 1); against != "" {
		t.Errorf("first run compared with %q", against)
	}
	run("full", 9)
	run("short", 5, "busy")
	if against, slower := run("short", 1.1); against == "" || len(slower) != 0 {
		t.Errorf("a run within the noise: against %q, slower %q", against, slower)
	}
	if _, slower := run("short", 2); len(slower) != 1 {
		t.Errorf("a run at twice the cost: slower %q", slower)
	}
}
