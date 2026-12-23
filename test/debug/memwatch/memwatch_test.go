package memwatch_test

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/memwatch"
)

func testWatcher(dumps *[]string) *memwatch.Watcher {
	w := memwatch.NewWatcher(memwatch.Config{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Interval: time.Second, Window: 2, Windows: 3, DumpAt: 1 << 40})
	w.Write = func(reason string, _ time.Time) { *dumps = append(*dumps, reason) }
	return w
}

func TestWarnsOnRisingFloor(t *testing.T) {
	var dumps []string
	w := testWatcher(&dumps)
	heap := uint64(100 << 20)
	for range 10 { // 5 windows, each floor 20 MiB higher, with a spike in between
		w.Observe(memwatch.Sample{LiveHeap: heap, Goroutines: 50}, time.Time{})
		w.Observe(memwatch.Sample{LiveHeap: heap + 500<<20, Goroutines: 50}, time.Time{})
		heap += 10 << 20
	}
	if len(dumps) != 1 || dumps[0] != "growing" {
		t.Fatalf("dumps = %v, want one growing", dumps)
	}
}

func TestQuietOnSteadyLoad(t *testing.T) {
	var dumps []string
	w := testWatcher(&dumps)
	for i := range 40 {
		// Swings by hundreds of MiB, but the floor stays put.
		w.Observe(memwatch.Sample{LiveHeap: uint64(100+(i%2)*400) << 20, Goroutines: uint64(50 + i%2*30)}, time.Time{})
	}
	if len(dumps) != 0 {
		t.Fatalf("dumps = %v, want none", dumps)
	}
}

func TestGoroutineGrowth(t *testing.T) {
	var dumps []string
	w := testWatcher(&dumps)
	for i := range 10 {
		w.Observe(memwatch.Sample{LiveHeap: 100 << 20, Goroutines: uint64(50 + i*10)}, time.Time{})
	}
	if len(dumps) != 1 || dumps[0] != "goroutines" {
		t.Fatalf("dumps = %v, want one goroutines", dumps)
	}
}

func TestThresholdDoubles(t *testing.T) {
	var dumps []string
	w := testWatcher(&dumps)
	w.DumpAt = 1 << 30
	for _, h := range []uint64{1 << 30, 1<<30 + 1, 2 << 30, 3 << 30, 4 << 30} {
		w.Observe(memwatch.Sample{LiveHeap: h}, time.Time{})
	}
	if len(dumps) != 3 { // at 1, 2 and 4 GiB
		t.Fatalf("dumps = %v, want 3", dumps)
	}
}
