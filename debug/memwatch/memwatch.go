// Package memwatch watches the process's memory and goroutines and says when they keep
// growing, so a leak shows in the log long before the machine runs out of memory.
//
// Every Interval it reads Go's runtime metrics: the live heap (what the last GC kept), heap
// objects, goroutines and GC cycles. Live heap and goroutines swing up and down with load,
// so it never compares two samples: it keeps the lowest value of each window of samples
// (the floor, what is left when the server is quiet) and warns when the floor rises window
// after window. It also writes a heap and goroutine profile when the live heap passes a
// threshold, and when a growth warning starts, so the warning comes with something to read
// with `go tool pprof`.
//
// It is internal: the server program starts it, and it has no public settings yet.
//
// API: internal (the server's own watch; plugins have no use for it).
package memwatch

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/metrics"
	"runtime/pprof"
	"time"
)

// Config says how often to sample and where to write profiles.
type Config struct {
	// Log receives the warnings and, at Debug level, every sample. Required.
	Log *slog.Logger
	// Dir is the folder profiles are written to; created when the first one is.
	Dir string
	// Interval between samples. Zero means 30 seconds.
	Interval time.Duration
	// Window is how many samples one floor is taken over. Zero means 10 (5 minutes at the
	// default interval).
	Window int
	// Windows is how many windows in a row the floor must rise before a warning. Zero means 3.
	Windows int
	// DumpAt is the live heap, in bytes, at which profiles are written; it doubles after
	// each dump so a growing heap writes a few, not one per sample. Zero means 1 GiB.
	DumpAt uint64
}

// Sample is one reading of the runtime.
type Sample struct {
	// LiveHeap is the heap the last GC kept, in bytes.
	LiveHeap uint64
	// HeapObjects is the number of objects on the heap, live or not yet swept.
	HeapObjects uint64
	// Goroutines is the number of goroutines.
	Goroutines uint64
	// GCCycles is the number of GC cycles since the process started.
	GCCycles uint64
}

var metricNames = [...]string{
	"/gc/heap/live:bytes",
	"/gc/heap/objects:objects",
	"/sched/goroutines:goroutines",
	"/gc/cycles/total:gc-cycles",
}

// Run samples until ctx is done. It never returns an error: a profile that cannot be
// written is logged and the watch goes on.
func Run(ctx context.Context, conf Config) {
	if conf.Log == nil {
		return
	}
	if conf.Interval <= 0 {
		conf.Interval = 30 * time.Second
	}
	if conf.DumpAt == 0 {
		conf.DumpAt = 1 << 30
	}
	w := NewWatcher(conf)
	samples := make([]metrics.Sample, len(metricNames))
	for i, n := range metricNames {
		samples[i].Name = n
	}
	t := time.NewTicker(conf.Interval)
	defer t.Stop()
	conf.Log.Info("memory watchdog on", "every", conf.Interval, "dir", conf.Dir)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		metrics.Read(samples)
		s := Sample{
			LiveHeap:    value(samples[0]),
			HeapObjects: value(samples[1]),
			Goroutines:  value(samples[2]),
			GCCycles:    value(samples[3]),
		}
		w.Observe(s, time.Now())
	}
}

// value returns a metric's value, or 0 for one this Go version does not have.
func value(s metrics.Sample) uint64 {
	if s.Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s.Value.Uint64()
}

// Watcher keeps the floors and decides when to warn and dump. It is driven by one
// goroutine only.
type Watcher struct {
	conf Config
	// DumpAt is the memory use, in bytes, from which the profiles are written.
	DumpAt  uint64
	n       int    // samples in the current window
	cur     Sample // floors of the current window
	prev    Sample // floors of the last window
	haveOld bool   // prev holds a full window
	heapUp  int    // windows in a row the heap floor rose
	goUp    int    // windows in a row the goroutine floor rose
	heapRun uint64 // heap floor when the rising run started
	goRun   uint64 // goroutine floor when the rising run started
	// Write writes the profiles; a field so tests need no files.
	Write func(reason string, now time.Time)
}

// NewWatcher returns a Watcher for conf; a zero Window is given its default.
func NewWatcher(conf Config) *Watcher {
	if conf.Window <= 0 {
		conf.Window = 10
	}
	if conf.Windows <= 0 {
		conf.Windows = 3
	}
	w := &Watcher{conf: conf, DumpAt: conf.DumpAt}
	w.Write = w.dump
	return w
}

// Why profiles are written, a part of their file names.
const (
	// reasonThreshold is a live heap above DumpAt.
	reasonThreshold = "threshold"
	// reasonGrowing is a live heap that keeps growing.
	reasonGrowing = "growing"
	// reasonGoroutines are goroutines that keep growing.
	reasonGoroutines = "goroutines"
)

// The profiles written, by the names Go's runtime gives them.
const (
	// profileHeap is the live heap.
	profileHeap = "heap"
	// profileGoroutine is every goroutine's stack.
	profileGoroutine = "goroutine"
)

// Observe takes one sample.
func (w *Watcher) Observe(s Sample, now time.Time) {
	log := w.conf.Log
	log.Debug("memory", "live_heap_mib", mib(s.LiveHeap), "heap_objects", s.HeapObjects, "goroutines", s.Goroutines, "gc_cycles", s.GCCycles)
	if w.DumpAt > 0 && s.LiveHeap >= w.DumpAt {
		log.Warn("memory watchdog: live heap passed the dump threshold", "live_heap_mib", mib(s.LiveHeap), "threshold_mib", mib(w.DumpAt))
		w.Write(reasonThreshold, now)
		w.DumpAt *= 2
	}
	if w.n == 0 {
		w.cur = s
	} else {
		w.cur.LiveHeap = min(w.cur.LiveHeap, s.LiveHeap)
		w.cur.HeapObjects = min(w.cur.HeapObjects, s.HeapObjects)
		w.cur.Goroutines = min(w.cur.Goroutines, s.Goroutines)
	}
	w.cur.GCCycles = s.GCCycles
	w.n++
	if w.n < w.conf.Window {
		return
	}
	w.n = 0
	floor := w.cur
	log.Info("memory", "live_heap_floor_mib", mib(floor.LiveHeap), "heap_objects_floor", floor.HeapObjects, "goroutines_floor", floor.Goroutines, "gc_cycles", floor.GCCycles)
	if !w.haveOld {
		w.prev, w.haveOld = floor, true
		return
	}
	// The heap must grow by more than noise: 5% and 4 MiB a window.
	if floor.LiveHeap > w.prev.LiveHeap+max(w.prev.LiveHeap/20, 4<<20) {
		if w.heapUp == 0 {
			w.heapRun = w.prev.LiveHeap
		}
		w.heapUp++
		if w.heapUp == w.conf.Windows {
			log.Warn("memory watchdog: live heap keeps growing; possible leak",
				"from_mib", mib(w.heapRun), "to_mib", mib(floor.LiveHeap),
				"heap_objects_floor", floor.HeapObjects, "windows", w.heapUp,
				"over", time.Duration(w.heapUp*w.conf.Window)*w.conf.Interval)
			w.Write(reasonGrowing, now)
		}
	} else {
		w.heapUp = 0
	}
	// Goroutines: any rise of the floor counts once there are more than a handful extra.
	if floor.Goroutines > w.prev.Goroutines+max(w.prev.Goroutines/50, 2) {
		if w.goUp == 0 {
			w.goRun = w.prev.Goroutines
		}
		w.goUp++
		if w.goUp == w.conf.Windows {
			log.Warn("memory watchdog: goroutines keep growing; possible goroutine leak",
				"from", w.goRun, "to", floor.Goroutines, "windows", w.goUp,
				"over", time.Duration(w.goUp*w.conf.Window)*w.conf.Interval)
			w.Write(reasonGoroutines, now)
		}
	} else {
		w.goUp = 0
	}
	w.prev = floor
}

// dump writes a heap and a goroutine profile into the folder, named by reason and time.
func (w *Watcher) dump(reason string, now time.Time) {
	if w.conf.Dir == "" {
		return
	}
	if err := os.MkdirAll(w.conf.Dir, 0o750); err != nil {
		w.conf.Log.Error("memory watchdog: cannot make the profile folder", "dir", w.conf.Dir, "err", err)
		return
	}
	stamp := now.Format("20060102-150405")
	for _, kind := range [...]string{profileHeap, profileGoroutine} {
		path := filepath.Join(w.conf.Dir, fmt.Sprintf("%s-%s-%s.pprof", kind, stamp, reason))
		if err := writeProfile(kind, path); err != nil {
			w.conf.Log.Error("memory watchdog: cannot write a profile", "path", path, "err", err)
			continue
		}
		w.conf.Log.Warn("memory watchdog: profile written", "path", path, "read_with", "go tool pprof -top "+path)
	}
}

func writeProfile(kind, path string) (err error) {
	p := pprof.Lookup(kind)
	if p == nil {
		return fmt.Errorf("memwatch: no %s profile", kind)
	}
	f, err := os.Create(path) //nolint:gosec // the folder is the operator's own flag
	if err != nil {
		return fmt.Errorf("memwatch: create %q: %w", path, err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("memwatch: close %q: %w", path, cerr)
		}
	}()
	if err := p.WriteTo(f, 0); err != nil {
		return fmt.Errorf("memwatch: write %q: %w", path, err)
	}
	return nil
}

func mib(b uint64) uint64 { return b >> 20 }
