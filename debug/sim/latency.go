package sim

import (
	"slices"
	"sync"
	"time"
)

// maxLatencies bounds the delays kept per run; more are counted, not kept.
const maxLatencies = 1 << 20

// Latencies are the delays from a bot sending an action to the server's answer reaching
// it, kept while measuring.
type Latencies struct {
	mu      sync.Mutex
	on      bool
	took    []time.Duration
	dropped int
}

// add keeps one delay, if measuring.
func (l *Latencies) add(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.on {
		return
	}
	if len(l.took) == maxLatencies {
		l.dropped++
		return
	}
	l.took = append(l.took, d)
}

// setOn starts or stops keeping delays.
func (l *Latencies) setOn(on bool) {
	l.mu.Lock()
	l.on = on
	l.mu.Unlock()
}

// measureJoins starts or stops keeping the delays of joining bots.
func (w *World) measureJoins(on bool) {
	w.spawns.setOn(on)
	w.views.setOn(on)
}

// addJoinsTo fills in the joins scenario's delays of a report.
func (w *World) addJoinsTo(r *Report) {
	r.Spawn.Median, r.Spawn.P99, r.Spawn.Worst, r.Joins = w.spawns.spread()
	r.View.Median, r.View.P99, r.View.Worst, _ = w.views.spread()
}

// spread is the median, 99th percentile and worst delay, and how many there were.
func (l *Latencies) spread() (median, p99, worst time.Duration, n int) {
	l.mu.Lock()
	took := slices.Clone(l.took)
	l.mu.Unlock()
	if len(took) == 0 {
		return 0, 0, 0, 0
	}
	slices.Sort(took)
	return took[len(took)/2], took[len(took)*99/100], took[len(took)-1], len(took)
}
