package sim

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"runtime"
	"runtime/metrics"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/world"
)

const (
	// DefaultWarmup is how long the load runs before it is measured: long enough for loads
	// that build up over seconds (TNT on a four second fuse) to reach their steady state.
	DefaultWarmup = 5 * time.Second
	// DefaultMeasure is how long the load is measured.
	DefaultMeasure = 10 * time.Second
	// maxRegions bounds the region ticks kept per world tick, so the observer never grows
	// its buffer while measuring; more are counted as dropped.
	maxRegions = 64
)

// Scenario is one kind of load.
type Scenario struct {
	// Name is how cmd/sim picks it; About says what it is.
	Name, About string
	// Unit names what n counts, for the cost per unit ("items", "TNT").
	Unit string
	// Size is the side in blocks of the square around 0, 0 kept loaded and ticking; 0 means
	// DefaultSize.
	Size int32
	// Start adds n units of load. It runs once, after the area is loaded. Nil adds nothing.
	Start func(ctx context.Context, w *World, n int) error
	// Tick runs every 50 ms while the load runs, tick counting from 0, for loads that end
	// by themselves and must be replaced to stay steady (TNT explodes, rockets burst). Nil
	// for none.
	Tick func(w *World, n, tick int)
	// Bot, when set, makes n the number of bots: n bots join before Start and each runs
	// Bot on its own 50 ms client tick. BotMode is their game mode.
	Bot     BotFunc
	BotMode int32
	// WorldType replaces the run's world type, for scenarios about generation ("vanilla").
	WorldType string
}

// Run starts a fresh server, adds n units of the scenario's load, runs it for the warmup,
// measures it, and stops the server.
func Run(ctx context.Context, conf Config, sc Scenario, n int) (Report, error) {
	if sc.WorldType != "" {
		conf.WorldType = sc.WorldType
	}
	w, err := Start(ctx, conf, sc.Size)
	if err != nil {
		return Report{}, err
	}
	rep, err := measure(ctx, conf, w, sc, n)
	if cerr := w.Close(); cerr != nil && err == nil {
		err = cerr
	}
	return rep, err
}

// Sweep runs the scenario once for each count, each on a fresh server, and fills in the
// cost per unit against the run with the smallest count.
func Sweep(ctx context.Context, conf Config, sc Scenario, counts []int) ([]Report, error) {
	out := make([]Report, 0, len(counts))
	for _, n := range counts {
		rep, err := Run(ctx, conf, sc, n)
		if err != nil {
			return out, fmt.Errorf("sim: %s n=%d: %w", sc.Name, n, err)
		}
		out = append(out, rep)
	}
	setPerUnit(out)
	return out, nil
}

// measure adds the load, waits out the warmup and measures.
func measure(ctx context.Context, conf Config, w *World, sc Scenario, n int) (Report, error) {
	warmup, length := conf.Warmup, conf.Measure
	if warmup <= 0 {
		warmup = DefaultWarmup
	}
	if length <= 0 {
		length = DefaultMeasure
	}
	if len(conf.BotProcess) > 0 && sc.Bot != nil && n > 0 {
		end, err := startRemoteLoad(ctx, w, conf.BotProcess, &sc, n)
		if err != nil {
			return Report{}, err
		}
		defer end()
	}
	bs, err := startLoad(ctx, w, sc, n)
	if err != nil {
		return Report{}, err
	}
	if bs != nil {
		defer bs.close()
	}
	c := newCollector(length)
	c.slow = conf.SlowTrace
	w.Dim.SetTickObserver(c.observe)
	defer w.Dim.SetTickObserver(nil)

	tick := 0
	if err := drive(ctx, w, sc, n, &tick, warmup); err != nil {
		return Report{}, err
	}
	before, movesBefore := readProcess(), bs.movesSoFar()
	c.setOn(true)
	bs.measure(true)
	w.measureJoins(true)
	if conf.Ticks != nil {
		// A collection at time 0 of the tick list, to line it up with GODEBUG=gctrace=1.
		runtime.GC()
	}
	start := time.Now()
	if err := drive(ctx, w, sc, n, &tick, length); err != nil {
		return Report{}, err
	}
	c.setOn(false)
	bs.measure(false)
	w.measureJoins(false)
	took := time.Since(start)
	after := readProcess()
	if conf.HeapProfile != nil {
		if err := conf.HeapProfile(sc, n); err != nil {
			return Report{}, err
		}
	}
	rep := c.report(sc, n, conf.Cores, took, after.since(before))
	if conf.Ticks != nil {
		if err := c.writeTicks(conf.Ticks, start); err != nil {
			return Report{}, err
		}
	}
	bs.addTo(&rep, bs.movesSoFar()-movesBefore)
	w.addJoinsTo(&rep)
	return rep, nil
}

// startRemoteLoad joins the scenario's bots from their own process, runs its Start and sets
// the bots going; what is left of sc after that is its Tick. The func it returns ends them.
func startRemoteLoad(ctx context.Context, w *World, process []string, sc *Scenario, n int) (func(), error) {
	rb, err := w.startRemote(ctx, process, *sc, n)
	if err != nil {
		return nil, err
	}
	err = w.setGameMode(ctx, n, sc.BotMode)
	if err == nil && sc.Start != nil {
		err = sc.Start(ctx, w, n)
	}
	if err == nil {
		err = rb.start()
	}
	if err != nil {
		rb.close()
		return nil, err
	}
	sc.Bot, sc.Start = nil, nil
	return rb.close, nil
}

// startLoad joins the scenario's bots, if it has any, runs its Start and sets the bots
// going.
func startLoad(ctx context.Context, w *World, sc Scenario, n int) (*bots, error) {
	var bs *bots
	if sc.Bot != nil && n > 0 {
		var err error
		if bs, err = w.joinBots(ctx, n, sc.BotMode); err != nil {
			return nil, err
		}
	}
	if sc.Start != nil {
		if err := sc.Start(ctx, w, n); err != nil {
			bs.closeIfAny()
			return nil, err
		}
	}
	if bs != nil {
		bs.drive(w, sc.Bot)
	}
	return bs, nil
}

// drive runs the scenario's Tick every 50 ms for d.
func drive(ctx context.Context, w *World, sc Scenario, n int, tick *int, d time.Duration) error {
	end := time.Now().Add(d)
	t := time.NewTicker(world.TickDuration)
	defer t.Stop()
	for time.Now().Before(end) {
		if sc.Tick != nil {
			sc.Tick(w, n, *tick)
		}
		*tick++
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// collector keeps the region ticks seen while measuring. Its buffer is made up front, so
// the observer does not allocate inside the ticks it measures.
type collector struct {
	mu      sync.Mutex
	on      bool
	ticks   []world.TickStats
	dropped int
	slow    *SlowTrace
}

// newCollector makes room for every region tick of a measurement of length d.
func newCollector(d time.Duration) *collector {
	worldTicks := int(d/world.TickDuration) + 1
	return &collector{ticks: make([]world.TickStats, 0, worldTicks*maxRegions)}
}

// observe is the dimension's tick observer.
func (c *collector) observe(t world.TickStats) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.on {
		return
	}
	if len(c.ticks) == cap(c.ticks) {
		c.dropped++
		return
	}
	c.ticks = append(c.ticks, t)
	c.slow.observe(t.Took)
}

// setOn starts or stops keeping ticks.
func (c *collector) setOn(on bool) {
	c.mu.Lock()
	c.on = on
	c.mu.Unlock()
}

// writeTicks writes every region tick kept as a CSV line: the region, when the tick began
// after start and how long it and each phase took, in microseconds.
func (c *collector) writeTicks(out io.Writer, start time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	bw := bufio.NewWriter(out)
	for _, t := range c.ticks {
		_, _ = fmt.Fprintf(bw, "%d,%d,%d,%d", t.Region, t.Start.Sub(start).Microseconds(), t.Took.Microseconds(), t.Entities)
		for _, d := range t.Phases {
			_, _ = fmt.Fprintf(bw, ",%d", d.Microseconds())
		}
		_ = bw.WriteByte('\n')
	}
	return bw.Flush()
}

// The runtime metrics a run reads, in the order of process.values.
const (
	metricAllocObjects = iota
	metricAllocBytes
	metricGCCPU
	metricTotalCPU
	metricHeapLive
	metricGCCycles
	metricGCAssist
	metricCount
)

// metricNames are the runtime/metrics names, indexed by the metric constants.
func metricNames() [metricCount]string {
	return [metricCount]string{
		metricAllocObjects: "/gc/heap/allocs:objects",
		metricAllocBytes:   "/gc/heap/allocs:bytes",
		metricGCCPU:        "/cpu/classes/gc/total:cpu-seconds",
		metricTotalCPU:     "/cpu/classes/total:cpu-seconds",
		metricHeapLive:     "/gc/heap/live:bytes",
		metricGCCycles:     "/gc/cycles/total:gc-cycles",
		metricGCAssist:     "/cpu/classes/gc/mark/assist:cpu-seconds",
	}
}

// process is a reading of the whole process's runtime metrics.
type process struct {
	allocs, bytes, gcCycles, heap uint64
	gcCPU, gcAssist, cpu          float64
}

// readProcess reads the runtime metrics now.
func readProcess() process {
	names := metricNames()
	samples := make([]metrics.Sample, metricCount)
	for i, name := range names {
		samples[i].Name = name
	}
	metrics.Read(samples)
	return process{
		allocs:   uintValue(samples[metricAllocObjects]),
		bytes:    uintValue(samples[metricAllocBytes]),
		gcCycles: uintValue(samples[metricGCCycles]),
		heap:     uintValue(samples[metricHeapLive]),
		gcCPU:    floatValue(samples[metricGCCPU]),
		gcAssist: floatValue(samples[metricGCAssist]),
		cpu:      floatValue(samples[metricTotalCPU]),
	}
}

// since is what changed from before to p; the heap is p's.
func (p process) since(before process) process {
	return process{
		allocs: p.allocs - before.allocs, bytes: p.bytes - before.bytes,
		gcCycles: p.gcCycles - before.gcCycles, heap: p.heap,
		gcCPU: p.gcCPU - before.gcCPU, gcAssist: p.gcAssist - before.gcAssist, cpu: p.cpu - before.cpu,
	}
}

// uintValue is a counter's value, 0 if this Go has no such metric.
func uintValue(s metrics.Sample) uint64 {
	if s.Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s.Value.Uint64()
}

// floatValue is a float metric's value, 0 if this Go has no such metric.
func floatValue(s metrics.Sample) float64 {
	if s.Value.Kind() != metrics.KindFloat64 {
		return 0
	}
	return s.Value.Float64()
}

// cores is how many cores the server ticks on for a Config's Cores.
func cores(n int) int {
	if n <= 0 {
		return runtime.GOMAXPROCS(0)
	}
	return n
}
