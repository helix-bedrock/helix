package sim

import (
	"slices"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/world"
)

const (
	// rateWindow is over how long the ticks a region finished are counted for its rate.
	rateWindow = 5 * time.Second
	// fullRate is how many ticks a second a region that keeps up finishes.
	fullRate = float64(time.Second / world.TickDuration)
)

// regionKey is a region of one dimension.
type regionKey struct {
	dim int
	id  uint64
}

// ranTick is one tick a region finished.
type ranTick struct {
	key         regionKey
	start, took time.Duration // from the watch's start
	viewers     int
	entities    int
}

// regionWatch keeps every tick the regions of all dimensions finish. A rate worked out from the
// world's clock would say 20 for a region that stands still, so only finished ticks count.
type regionWatch struct {
	dims  []*world.Dimension
	begun time.Time
	mu    sync.Mutex
	ticks []ranTick
	phase [world.PhaseCount]time.Duration
}

// watchRegions starts a watch that is expected to last d.
func watchRegions(dims []*world.Dimension, d time.Duration) *regionWatch {
	rw := &regionWatch{dims: dims, begun: time.Now(), ticks: make([]ranTick, 0, int(d/world.TickDuration+1)*maxRegions)}
	for i, dim := range dims {
		dim.SetTickObserver(func(t world.TickStats) {
			r := ranTick{key: regionKey{i, t.Region}, start: t.Start.Sub(rw.begun), took: t.Took, viewers: t.Viewers, entities: t.Entities}
			rw.mu.Lock()
			rw.ticks = append(rw.ticks, r)
			for p, took := range t.Phases {
				rw.phase[p] += took
			}
			rw.mu.Unlock()
		})
	}
	return rw
}

// Rates is what the regions' ticks were like over a measurement.
type Rates struct {
	// TPS is the rate players had on average, over every tick of every region they were in, Slowest
	// that of the slowest region with players that lived for a rateWindow, and Dip the lowest of
	// any such region over one rateWindow.
	TPS, Slowest, Dip float64
	// Felt is the players' time the TPS is made of, all players together. Regions merge and split,
	// so a player's time is in many of them.
	Felt time.Duration
	// SlowPlayers and SlowEntities are what the slowest region held at most.
	SlowPlayers, SlowEntities int
	// Regions is how many regions ticked, Missed how many ticks they left out.
	Regions, Missed int
	// Tick is how long a region's tick took, SlowTick the same for the slowest region.
	Tick, SlowTick Delays
	// TickCores is how many cores the ticks kept busy.
	TickCores float64
	// Phases is each part's share of the time spent ticking, by world.Phase constant.
	Phases [world.PhaseCount]float64
}

// regionTicks are the ticks of one region, in order.
type regionTicks struct {
	ticks []ranTick
	alive bool // it was still there when the watch ended
}

// end stops the watch and works the rates out.
func (rw *regionWatch) end() Rates {
	took := time.Since(rw.begun)
	regions := map[regionKey]*regionTicks{}
	for i, dim := range rw.dims {
		dim.SetTickObserver(nil)
		for _, r := range dim.Regions() {
			regions[regionKey{i, r.ID}] = &regionTicks{alive: true}
		}
	}
	rw.mu.Lock()
	defer rw.mu.Unlock()
	return rates(rw.ticks, regions, rw.phase, took)
}

// rates works the rates out of all ticks of a watch that ran for took. regions has the regions
// alive at its end: one of them that finished no tick stood still the whole time.
func rates(ticks []ranTick, regions map[regionKey]*regionTicks, phase [world.PhaseCount]time.Duration, took time.Duration) Rates {
	for _, t := range ticks {
		r := regions[t.key]
		if r == nil {
			r = &regionTicks{}
			regions[t.key] = r
		}
		r.ticks = append(r.ticks, t)
	}
	out := Rates{Slowest: fullRate, Dip: fullRate, Regions: len(regions), Tick: spreadOf(ticks)}
	var spent time.Duration
	for _, d := range phase {
		spent += d
	}
	for p, d := range phase {
		out.Phases[p] = float64(d) / float64(max(spent, 1))
	}
	out.TickCores = float64(spent) / float64(took)
	var felt float64 // ticks times the players who got them
	picked := false  // whether a region was taken as the slowest yet
	for _, r := range regions {
		rate, dip, missed, ok := r.rate(took)
		out.Missed += missed
		viewers, entities := r.most()
		for i, t := range r.ticks {
			until := t.start + world.TickDuration
			if i+1 < len(r.ticks) {
				until = r.ticks[i+1].start
			} else if r.alive {
				until = max(took, until)
			}
			felt += float64(t.viewers)
			out.Felt += time.Duration(t.viewers) * (until - t.start)
		}
		if !ok || viewers == 0 && len(r.ticks) > 0 {
			continue
		}
		out.Dip = min(out.Dip, dip)
		if rate < out.Slowest || !picked {
			picked = true
			out.Slowest, out.SlowPlayers, out.SlowEntities, out.SlowTick = rate, viewers, entities, spreadOf(r.ticks)
		}
	}
	if out.Felt > 0 {
		out.TPS = min(felt/out.Felt.Seconds(), fullRate)
	}
	return out
}

// rate is the region's ticks a second over the whole windows it lived in, the lowest of one window,
// and how many ticks it missed. ok is false for one that lived too short.
func (r *regionTicks) rate(took time.Duration) (rate, dip float64, missed int, ok bool) {
	from, to := time.Duration(0), took
	if len(r.ticks) > 0 {
		if first := r.ticks[0].start; first > 2*world.TickDuration {
			from = first
		}
		if !r.alive {
			to = r.ticks[len(r.ticks)-1].start
		}
	}
	n := int((to - from) / rateWindow)
	if n < 1 {
		return 0, 0, 0, false
	}
	counts := make([]int, n)
	for _, t := range r.ticks {
		if w := int((t.start - from) / rateWindow); t.start >= from && w < n {
			counts[w]++
		}
	}
	due, sum := int(rateWindow/world.TickDuration), 0
	for _, c := range counts {
		sum += c
		missed += max(due-c, 0)
	}
	seconds := rateWindow.Seconds()
	return min(float64(sum)/float64(n)/seconds, fullRate), min(float64(slices.Min(counts))/seconds, fullRate), missed, true
}

// most is the most players and entities the region held.
func (r *regionTicks) most() (viewers, entities int) {
	for _, t := range r.ticks {
		viewers, entities = max(viewers, t.viewers), max(entities, t.entities)
	}
	return viewers, entities
}

// spreadOf is how long the ticks took.
func spreadOf(ticks []ranTick) Delays {
	l := Latencies{took: make([]time.Duration, len(ticks))}
	for i, t := range ticks {
		l.took[i] = t.took
	}
	return l.take()
}
