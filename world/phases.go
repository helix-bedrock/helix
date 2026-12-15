package world

import (
	"strings"
	"time"
)

// The parts of a region tick, in the order they run, timed for the over-budget warning and
// the tick observer (Dimension.SetTickObserver).
const (
	PhaseDrain = iota
	PhasePlayers
	PhaseViewers
	PhaseBlocks
	PhaseEntities
	PhaseCircuits
	PhaseLight
	PhaseChunks
	PhaseMovement
	PhaseFlush
	PhaseSave
	PhaseHandOff
	PhaseCount
)

// PhaseName names part p of a region tick, as the over-budget warning does: "drain",
// "players", "viewers", "blocks", "entities", "circuits", "light", "chunks", "movement", "flush",
// "save" or "hand_off". Empty for a number that is no part.
func PhaseName(p int) string {
	switch p {
	case PhaseDrain:
		return "drain"
	case PhasePlayers:
		return "players"
	case PhaseViewers:
		return "viewers"
	case PhaseBlocks:
		return "blocks"
	case PhaseEntities:
		return "entities"
	case PhaseCircuits:
		return "circuits"
	case PhaseLight:
		return "light"
	case PhaseChunks:
		return "chunks"
	case PhaseMovement:
		return "movement"
	case PhaseFlush:
		return "flush"
	case PhaseSave:
		return "save"
	case PhaseHandOff:
		return "hand_off"
	}
	return ""
}

// TickStats are the numbers of one region tick, given to the tick observer.
type TickStats struct {
	// Region is the region's ID, Tick the world tick the scheduler was at when it began.
	Region uint64
	Tick   int64
	// Start is when the tick began and Took how long it ran; Phases split Took into the
	// parts of the tick, indexed by the Phase constants.
	Start  time.Time
	Took   time.Duration
	Phases [PhaseCount]time.Duration
	// Chunks, Viewers and Entities are what the region held when the tick ended.
	Chunks, Viewers, Entities int
}

// TickObserver receives the numbers of every region tick of a dimension. It runs on the
// scheduler goroutine that ran the tick, right after it, for many regions at once: it must
// be safe for concurrent use and return quickly, since the region's next tick waits for it.
type TickObserver func(TickStats)

// SetTickObserver sets the function given every region tick's numbers, for load tests and
// tick time displays; nil stops it. Runs: anywhere.
func (d *Dimension) SetTickObserver(fn TickObserver) {
	if fn == nil {
		d.tickObserver.Store(nil)
		return
	}
	d.tickObserver.Store(&fn)
}

// observe gives the tick observer, if any, the numbers of r's tick that began at start.
func (d *Dimension) observe(r *Region, start time.Time, took time.Duration, tick int64) {
	fn := d.tickObserver.Load()
	if fn == nil {
		return
	}
	(*fn)(TickStats{
		Region: r.id, Tick: tick, Start: start, Took: took, Phases: r.phases.took,
		Chunks: len(r.chunks), Viewers: len(r.viewers), Entities: len(r.entities),
	})
}

// tickPhases is how long each part of one region tick took. Timing costs one clock read per
// part, so it always runs: a slow tick can then say what was slow.
type tickPhases struct {
	// first is when the tick began and last when the last part ended, fineClock readings.
	first, last int64
	took        [PhaseCount]time.Duration
}

// start begins timing a tick.
func (t *tickPhases) start() {
	t.first = fineClock()
	t.last = t.first
	t.took = [PhaseCount]time.Duration{}
}

// mark ends part p.
func (t *tickPhases) mark(p int) {
	now := fineClock()
	t.took[p] = time.Duration(now - t.last)
	t.last = now
}

// total is how long the tick took from start to the last mark.
func (t *tickPhases) total() time.Duration { return time.Duration(t.last - t.first) }

// String lists the parts that took a millisecond or more.
func (t *tickPhases) String() string {
	var b strings.Builder
	for p, d := range t.took {
		if d < time.Millisecond {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(PhaseName(p))
		b.WriteByte('=')
		b.WriteString(d.Round(100 * time.Microsecond).String())
	}
	return b.String()
}

const (
	// phaseWindow is how many of a region's last ticks PhaseTimes' means cover.
	phaseWindow = 100
	// phaseWatchTicks is how many region ticks a region keeps its phase record after
	// PhaseTimes was last asked.
	phaseWatchTicks = 100
)

// PhaseTimes are how long the parts of a region's ticks took: its last whole tick, and the
// mean over its last ticks. The parts are indexed by the Phase constants.
type PhaseTimes struct {
	// Last is each part of the last whole tick and LastTotal that tick's length.
	Last      [PhaseCount]time.Duration
	LastTotal time.Duration
	// Mean is each part's mean over the last Ticks ticks and MeanTotal the mean tick
	// length; Ticks is at most 100 and 0 right after the record was turned on.
	Mean      [PhaseCount]time.Duration
	MeanTotal time.Duration
	Ticks     int
}

// phaseRecord is a region's record of its last ticks' parts, kept only while PhaseTimes is
// asked for.
type phaseRecord struct {
	// until is the region tick count (Region.ticks) after which the record is dropped.
	until uint64
	// ring holds the parts of the last n ticks, the next one going to ring[next]; sum is
	// their total per part.
	ring    [phaseWindow][PhaseCount]time.Duration
	sum     [PhaseCount]time.Duration
	n, next int
	// last is the parts of the newest tick in ring.
	last [PhaseCount]time.Duration
}

// add records the parts of one tick.
func (p *phaseRecord) add(took *[PhaseCount]time.Duration) {
	old := &p.ring[p.next]
	for i, d := range took {
		p.sum[i] += d - old[i]
	}
	*old, p.last = *took, *took
	p.next = (p.next + 1) % phaseWindow
	p.n = min(p.n+1, phaseWindow)
}

// times sums the record up.
func (p *phaseRecord) times() PhaseTimes {
	t := PhaseTimes{Last: p.last, Ticks: p.n}
	for i, d := range p.last {
		t.LastTotal += d
		if p.n > 0 {
			t.Mean[i] = p.sum[i] / time.Duration(p.n)
			t.MeanTotal += t.Mean[i]
		}
	}
	return t
}

// PhaseTimes returns how long the parts of the region's last whole tick took and their means
// over its last ticks (up to 100). The region records them only while this is asked: the
// first call starts the record (and returns zeros), and it is dropped once nobody asked for
// 100 ticks, so a region nobody watches pays one nil check a tick. A region made by a merge
// or split starts its record anew. Runs: owner.
func (r *Region) PhaseTimes() PhaseTimes {
	if r.phaseRec == nil {
		r.phaseRec = &phaseRecord{}
	}
	r.phaseRec.until = r.ticks + phaseWatchTicks
	return r.phaseRec.times()
}

// recordPhases adds the tick that just ended to the phase record, or drops a record nobody
// asked for lately. Runs: owner, at the end of a tick, with a record on.
func (r *Region) recordPhases() {
	if r.ticks > r.phaseRec.until {
		r.phaseRec = nil
		return
	}
	r.phaseRec.add(&r.phases.took)
}

// Size is how many chunks the region holds loaded, how many viewers (players) it serves and
// how many entities, players among them, are in it. Runs: owner.
func (r *Region) Size() (chunks, viewers, entities int) {
	return len(r.chunks), len(r.viewers), len(r.entities)
}
