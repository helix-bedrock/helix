package world

import (
	"fmt"
	"runtime"
	"runtime/metrics"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/world/mcdb"
)

const (
	// benchRate is how long BenchmarkSchedulerRate ticks at the normal rate.
	benchRate = 5 * time.Second
	// benchRegionGap is how many chunks lie between two regions, too many for them to merge.
	benchRegionGap = 64
)

// benchRegions are the numbers of regions the scheduler is measured with.
var benchRegions = []int{1, 20, 200}

// BenchmarkSchedulerRate ticks regions of one chunk each at 20 ticks a second with no player, and
// reports what that costs: the CPU of the whole process, how long after it was due a tick began,
// how long a tick ran and what each one allocated.
//
//	go test ./world -run '^$' -bench Scheduler -benchtime 1x
func BenchmarkSchedulerRate(b *testing.B) {
	for _, n := range benchRegions {
		b.Run(fmt.Sprintf("regions=%d", n), func(b *testing.B) {
			d := benchWorld(b, n)
			for range b.N {
				late := watchTicks(d)
				var before, after runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&before)
				cpu := busyCPU()
				time.Sleep(benchRate)
				runtime.ReadMemStats(&after)
				waits, took := late.stop()
				runtime.GC()
				ticks := max(len(waits), 1)
				b.ReportMetric((busyCPU()-cpu)*1000/benchRate.Seconds(), "cpu-ms/s")
				b.ReportMetric(float64(ticks)/float64(n)/benchRate.Seconds(), "tps")
				b.ReportMetric(float64(took.Microseconds())/float64(ticks), "tick-us")
				b.ReportMetric(float64(percentile(waits, 50))/1000, "late-p50-us")
				b.ReportMetric(float64(percentile(waits, 99))/1000, "late-p99-us")
				b.ReportMetric(float64(after.Mallocs-before.Mallocs)/float64(ticks), "allocs/tick")
			}
		})
	}
}

// BenchmarkSchedulerSprint ticks the same regions as fast as they go: one op is one tick of one
// region, with everything the scheduler does around it.
func BenchmarkSchedulerSprint(b *testing.B) {
	for _, n := range benchRegions {
		b.Run(fmt.Sprintf("regions=%d", n), func(b *testing.B) {
			d := benchWorld(b, n)
			b.ReportAllocs()
			b.ResetTimer()
			done := make(chan SprintResult, 1)
			if err := d.Scheduler().Sprint(int64(max(b.N/n, 1)), func(r SprintResult) { done <- r }); err != nil {
				b.Fatal(err)
			}
			if r := <-done; !r.Complete {
				b.Fatalf("sprint not complete: %+v", r)
			}
		})
	}
}

// benchWorld is an empty dimension with n regions of one ticking chunk, closed with the benchmark.
func benchWorld(b *testing.B, n int) *Dimension {
	b.Helper()
	d, db := openDimWith(b, vanillaRegistry(b), b.TempDir(), func(c *Config) { c.DiscardGenerated = true })
	b.Cleanup(func() { _, _ = d.Close(), db.Close() })
	keepRegions(b, d, n)
	return d
}

// keepRegions keeps n far chunks of d loaded and ticking and waits until each is a region.
func keepRegions(tb testing.TB, d *Dimension, n int) {
	tb.Helper()
	for i := range int32(n) { //nolint:gosec // small
		d.KeepLoaded(Chunks(mcdb.ChunkPos{i * benchRegionGap, 0}), true)
	}
	loaded := func() bool {
		regions := d.Regions()
		return len(regions) == n && !slices.ContainsFunc(regions, func(r RegionInfo) bool { return r.Chunks == 0 })
	}
	for end := time.Now().Add(time.Minute); !loaded(); time.Sleep(TickDuration) {
		if time.Now().After(end) {
			tb.Fatalf("%d regions, want %d", len(d.Regions()), n)
		}
	}
}

// tickWatch collects how late each tick of a dimension began.
type tickWatch struct {
	d     *Dimension
	mu    sync.Mutex
	waits []int64
	took  time.Duration
}

// watchTicks watches every tick of d, whose regions must stay the same, until stop.
func watchTicks(d *Dimension) *tickWatch {
	w := &tickWatch{d: d, waits: make([]int64, 0, 1<<16)}
	regions := map[uint64]*Region{}
	for _, r := range d.allRegions() {
		regions[r.id] = r
	}
	d.SetTickObserver(func(s TickStats) {
		// The region is this goroutine's until the observer returns.
		late := int64(max(s.Start.Sub(regions[s.Region].next), 0))
		w.mu.Lock()
		defer w.mu.Unlock()
		w.waits, w.took = append(w.waits, late), w.took+s.Took
	})
	return w
}

// stop ends the watch: how late the ticks began, in nanoseconds and sorted, and how long all took.
func (w *tickWatch) stop() ([]int64, time.Duration) {
	w.d.SetTickObserver(nil)
	w.mu.Lock()
	defer w.mu.Unlock()
	slices.Sort(w.waits)
	return w.waits, w.took
}

// busyCPU is the CPU time in seconds the process has used up to its last garbage collection.
func busyCPU() float64 {
	s := []metrics.Sample{{Name: "/cpu/classes/total:cpu-seconds"}, {Name: "/cpu/classes/idle:cpu-seconds"}}
	metrics.Read(s)
	return s[0].Value.Float64() - s[1].Value.Float64()
}
