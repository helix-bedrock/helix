package world

import (
	"cmp"
	"container/heap"
	"errors"
	"slices"
	"sync/atomic"
	"time"
)

// Freezing, stepping and sprinting the world's ticks: Helix's own design (BDS has no such
// thing). The scheduler's clock gets a limit, and every part that simulates the world (each
// region, the server's global loop) asks Scheduler.Advance once per tick of its own whether
// it may simulate. Each part counts its own simulated ticks (a SimGate), so a step of N runs
// every part exactly N times however the parts' ticks fall on the cores, and a part that is
// behind catches up one simulated tick per tick of its own.
//
// What stops while frozen is the simulation: a region's block ticks (random ticks, scheduled
// ticks, block entities, weather on chunks, spawning), every entity that is not a player, and
// its circuits; the world's tick, so the time of day, stands still. Regions keep ticking for
// their players: input, commands, chunk sending, movement and saving run as ever.

// TickMode is what the world's ticks are doing.
type TickMode uint8

const (
	// TickRunning is the normal state: every tick simulates.
	TickRunning TickMode = iota
	// TickFrozen is the simulation standing still.
	TickFrozen
	// TickStepping is a frozen world running a counted number of ticks at the tick rate,
	// after which it is frozen again.
	TickStepping
	// TickSprinting is the world running a counted number of ticks as fast as it can, after
	// which it goes back to running or frozen, whichever it was.
	TickSprinting
)

// String names the mode: "running", "frozen", "stepping" or "sprinting".
func (m TickMode) String() string {
	switch m {
	case TickFrozen:
		return "frozen"
	case TickStepping:
		return "stepping"
	case TickSprinting:
		return "sprinting"
	}
	return "running"
}

// TickState is a reading of the world's tick state (Scheduler.TickState).
type TickState struct {
	// Mode is what the ticks are doing.
	Mode TickMode
	// Tick is the world's tick: while stepping or sprinting, the tick the run ends at.
	Tick int64
	// Left is how many ticks of a step are still to be released, or how many ticks the
	// slowest part still has to run in a sprint; 0 in the other modes.
	Left int64
	// Length is how long a tick is at the tick rate (Scheduler.TickLength).
	Length time.Duration
	// Resume is the mode the world is in once a step or sprint ends: TickFrozen after a
	// step, TickFrozen or TickRunning after a sprint; Mode itself otherwise.
	Resume TickMode
}

// SprintResult is how a sprint went, given to the function Scheduler.Sprint was called with.
type SprintResult struct {
	// Ticks is how many ticks were asked for, Ran how many the furthest part ran: the same
	// unless the sprint was ended early.
	Ticks, Ran int64
	// Took is how long they took, from the call to the last part finishing its last tick.
	Took time.Duration
	// Complete is false when the sprint was ended before every part ran all its ticks: by
	// StopSprint, by another sprint taking its place, by the scheduler closing, or by
	// its timeout (SetSprintTimeout).
	Complete bool
	// Frozen is whether the world went back to frozen (true) or to running.
	Frozen bool
}

// PerTick is how long one tick of the sprint took on average: Took over Ran.
func (r SprintResult) PerTick() time.Duration {
	if r.Ran <= 0 {
		return 0
	}
	return r.Took / time.Duration(r.Ran)
}

// TPS is the tick rate the sprint reached: Ran over Took, in ticks a second.
func (r SprintResult) TPS() float64 {
	if r.Took <= 0 {
		return 0
	}
	return float64(r.Ran) / r.Took.Seconds()
}

// SimGate is one simulating part's place in the world's ticks: a region's, or the global
// loop's. The zero value is ready. Its owner calls Scheduler.Advance once per tick of its own.
type SimGate struct {
	// tick is the world tick the part simulated last.
	tick atomic.Int64
}

const (
	// sprintPace is the tick length regions are scheduled by during a sprint: so short that
	// each region's next tick is due as soon as its last one ended.
	sprintPace = time.Nanosecond
	// sprintPoll is how often a sprint checks whether every part has run all its ticks; the
	// measured time is at most this much too long.
	sprintPoll = 200 * time.Microsecond
	// DefaultSprintTimeout is what Scheduler.SetSprintTimeout starts at.
	DefaultSprintTimeout = 2 * time.Minute
	// MaxTickRun is the most ticks one Step or Sprint call takes.
	MaxTickRun = 1_000_000
	// maxTickDrift is how many ticks a part may be off the world's tick before it jumps to it
	// (Scheduler.Advance).
	maxTickDrift = 5
)

// The errors of the tick state calls.
var (
	// ErrNotFrozen is Step's error when the world is not frozen.
	ErrNotFrozen = errors.New("world: ticks are not frozen")
	// ErrSprinting is Step's error during a sprint.
	ErrSprinting = errors.New("world: a tick sprint is running")
	// ErrTickCount is Step's and Sprint's error for a count below 1 or over MaxTickRun.
	ErrTickCount = errors.New("world: tick count out of range")
)

// sprintRun is a sprint in progress.
type sprintRun struct {
	// target is the world tick every part runs to, n how many ticks that is.
	target, n int64
	// began is when the sprint was asked for.
	began time.Time
	// timeout is how long the sprint may take.
	timeout time.Duration
	// frozen is whether the world goes back to frozen (true) or running.
	frozen bool
	// done is told the result, nil for none.
	done func(SprintResult)
	// end is closed to end the sprint early; ended says it was, so it is closed once.
	end   chan struct{}
	ended bool
}

// stop ends the sprint early. Under the scheduler's mu.
func (run *sprintRun) stop() {
	if !run.ended {
		run.ended = true
		close(run.end)
	}
}

// now is the clock's tick at the time t.
func (c *tickClock) now(t time.Time) int64 {
	n := int64(t.Sub(c.start) / c.length)
	if c.gated {
		n = min(n, c.limit)
	}
	return c.tick + max(n, 0)
}

// Register adds g to the parts a sprint waits for, at the world's tick now; during a sprint at
// the tick its furthest part reached, from where g runs the rest. Regions are registered by
// their dimension; a server registers its global loop's gate. Safe from any goroutine.
func (s *Scheduler) Register(g *SimGate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tick := s.CurrentTick()
	if s.sprint != nil {
		// Not at the sprint's end: ended early, the world would go on from there.
		tick = s.reached()
	}
	g.tick.Store(tick)
	s.gates = append(s.gates, g)
}

// Unregister takes g out of the parts a sprint waits for. Safe from any goroutine.
func (s *Scheduler) Unregister(g *SimGate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, o := range s.gates {
		if o == g {
			last := len(s.gates) - 1
			s.gates[i], s.gates[last] = s.gates[last], nil
			s.gates = s.gates[:last]
			return
		}
	}
}

// Advance is asked by a simulating part once per tick of its own: run says whether the part
// simulates this tick, and tick is the world tick it simulates (or stands at, when not).
// While the world runs normally that is always true, at the tick after the part's last one: a
// part whose turn comes a little late or early must neither run a tick twice nor leave one
// out, which stops redstone clocks. BDS counts its ticks the same way. Only a part more than
// maxTickDrift ticks off jumps to the world's tick. While frozen it is false; during a step or
// sprint it is true until the part has run every tick released, each call counting one.
// Runs: the part's owner; allocates nothing.
func (s *Scheduler) Advance(g *SimGate) (tick int64, run bool) {
	for {
		c, last := s.clock.Load(), g.tick.Load()
		tick, run = s.advanceOn(c, g)
		if !run || s.clock.Load() == c {
			return tick, run
		}
		// The clock was changed meanwhile, and whoever changed it may have missed this tick
		// (halt): a freeze would then have one part a tick ahead of the world. Ask again, from
		// where the part was, or from the world's tick when it had jumped back to that.
		g.tick.Store(min(last, tick))
	}
}

// advanceOn is Advance by the clock c.
func (s *Scheduler) advanceOn(c *tickClock, g *SimGate) (tick int64, run bool) {
	now := c.now(time.Now())
	if !c.gated {
		next := g.tick.Load() + 1
		if off := now - next; off > maxTickDrift || off < -maxTickDrift {
			next = now
		}
		g.tick.Store(next)
		return next, true
	}
	last := max(g.tick.Load(), c.floor)
	if last >= now {
		g.tick.Store(last)
		return last, false
	}
	g.tick.Store(last + 1)
	return last + 1, true
}

// TickOf is the world tick the part of g is at: the last one it simulated, the same for the
// whole of one of its ticks. It may be a few ticks off the world's (maxTickDrift), and further
// behind during a step or sprint. Safe from any goroutine.
func (s *Scheduler) TickOf(g *SimGate) int64 {
	return max(g.tick.Load(), s.clock.Load().floor)
}

// Pace is the tick length regions are scheduled by right now: TickLength, or next to nothing
// during a sprint. Safe from any goroutine.
func (s *Scheduler) Pace() time.Duration {
	if s.sprinting.Load() {
		return sprintPace
	}
	return s.TickLength()
}

// Sprinting reports whether a sprint is running. Safe from any goroutine; allocates nothing.
func (s *Scheduler) Sprinting() bool { return s.sprinting.Load() }

// Frozen reports whether the simulation is gated: frozen, stepping or sprinting. Safe from
// any goroutine; allocates nothing.
func (s *Scheduler) Frozen() bool { return s.clock.Load().gated }

// TickState reads the world's tick state. Safe from any goroutine.
func (s *Scheduler) TickState() TickState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tickState()
}

// tickState is TickState under s.mu.
func (s *Scheduler) tickState() TickState {
	c := s.clock.Load()
	now := c.now(time.Now())
	st := TickState{Mode: TickRunning, Tick: now, Length: s.TickLength()}
	switch {
	case s.sprint != nil:
		st.Mode, st.Left = TickSprinting, s.behind(s.sprint.target)
		if s.sprint.frozen {
			st.Resume = TickFrozen
		}
	case c.gated && now < c.tick+c.limit:
		st.Mode, st.Tick, st.Left, st.Resume = TickStepping, c.tick+c.limit, c.tick+c.limit-now, TickFrozen
	case c.gated:
		st.Mode, st.Resume = TickFrozen, TickFrozen
	}
	return st
}

// behind is how many ticks the slowest registered part still has to run to reach target.
// Under s.mu.
func (s *Scheduler) behind(target int64) int64 {
	floor := s.clock.Load().floor
	var left int64
	for _, g := range s.gates {
		left = max(left, target-max(g.tick.Load(), floor))
	}
	return left
}

// Freeze stops the simulation at the world's tick now, and reports whether that changed
// anything: false when it was frozen already (a step in progress is cut short all the same).
// During a sprint the sprint runs on, and the world is frozen when it ends. Safe from any
// goroutine.
func (s *Scheduler) Freeze() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.sprint; run != nil {
		changed := !run.frozen
		run.frozen = true
		return changed
	}
	c := s.clock.Load()
	if c.gated && c.now(time.Now()) >= c.tick+c.limit {
		return false
	}
	// Not behind a part that is a tick ahead: it would miss the first tick of a step.
	now := s.halt()
	floor := now
	if c.gated {
		// A step cut short: parts still behind keep the ticks already released.
		floor = c.floor
	}
	s.clock.Store(&tickClock{tick: now, start: time.Now(), length: c.length, gated: true, floor: floor})
	return !c.gated
}

// halt stops every part where it is and returns the world tick to go on from: the clock's now,
// or the furthest part's when that is ahead. No part starts a tick beyond it: the parts are
// stopped first and looked at then, and a part that took a tick while they were stopped gives
// it back (Advance). The caller stores the clock that follows. Under s.mu.
func (s *Scheduler) halt() int64 {
	c, t := s.clock.Load(), time.Now()
	now := c.now(t)
	floor := now
	if c.gated {
		floor = c.floor
	}
	s.clock.Store(&tickClock{tick: now, start: t, length: c.length, gated: true, floor: floor})
	return max(now, s.reached())
}

// Unfreeze lets the simulation run again from the world's tick now, ending a step, and
// reports whether that changed anything. During a sprint the sprint runs on, and the world
// runs normally when it ends. Safe from any goroutine.
func (s *Scheduler) Unfreeze() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.sprint; run != nil {
		changed := run.frozen
		run.frozen = false
		return changed
	}
	c := s.clock.Load()
	if !c.gated {
		return false
	}
	s.clock.Store(&tickClock{tick: c.now(time.Now()), start: time.Now(), length: c.length})
	return true
}

// Step runs n more ticks of a frozen world at the tick rate, the first at once, after which
// it is frozen again; ticks left of a step still running are added to. It fails with
// ErrNotFrozen while the world runs, ErrSprinting during a sprint and ErrTickCount for n
// outside 1 to MaxTickRun. Safe from any goroutine.
func (s *Scheduler) Step(n int64) error {
	if n < 1 || n > MaxTickRun {
		return ErrTickCount
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sprint != nil {
		return ErrSprinting
	}
	c := s.clock.Load()
	if !c.gated {
		return ErrNotFrozen
	}
	t := time.Now()
	now := c.now(t)
	left := c.tick + c.limit - now
	if left <= 0 {
		// A part that was just starting a tick when the world froze may be past the clock.
		now, left = max(now, s.reached()), 0
	}
	start := t.Add(-c.length)
	if left > 0 {
		// Still stepping: the next tick stays due when it was.
		start = c.start.Add(time.Duration(now-c.tick) * c.length)
	}
	s.clock.Store(&tickClock{tick: now, start: start, length: c.length, limit: left + n, gated: true, floor: c.floor})
	return nil
}

// StopStep ends a step early, leaving the world frozen at the ticks already released, and
// reports whether a step was running. Safe from any goroutine.
func (s *Scheduler) StopStep() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.clock.Load()
	if s.sprint != nil || !c.gated || c.now(time.Now()) >= c.tick+c.limit {
		return false
	}
	now := s.halt()
	s.clock.Store(&tickClock{tick: now, start: time.Now(), length: c.length, gated: true, floor: c.floor})
	return true
}

// reached is the world tick the furthest registered part has simulated, not below the clock's
// floor, nor below its tick now while the world runs normally; the clock's tick with no parts.
// A part far ahead of the clock, which was set back, does not count. Under s.mu.
func (s *Scheduler) reached() int64 {
	c := s.clock.Load()
	now := c.now(time.Now())
	at := now
	if c.gated && len(s.gates) > 0 {
		at = c.floor
	}
	for _, g := range s.gates {
		if tick := g.tick.Load(); tick <= now+maxTickDrift {
			at = max(at, tick)
		}
	}
	return at
}

// Sprint runs n ticks of the world as fast as its parts can, whether it was frozen or
// running, then puts it back as it was and calls done (which may be nil) with how it went,
// on a goroutine of the scheduler's. Every registered part runs exactly n ticks. A sprint
// already running is ended (its done hears it was not complete) and this one takes its
// place, from the tick the furthest part reached; a step still running is ended too. It
// fails with ErrTickCount for n outside 1 to MaxTickRun. Safe from any goroutine.
func (s *Scheduler) Sprint(n int64, done func(SprintResult)) error {
	if n < 1 || n > MaxTickRun {
		return ErrTickCount
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.stop:
		return ErrSprinting
	default:
	}
	c := s.clock.Load()
	t := time.Now()
	// Parts behind the furthest one skip to it, so each runs exactly n from here.
	from, frozen := s.sprintStart(), c.gated
	if old := s.sprint; old != nil {
		frozen = old.frozen
		old.stop()
	}
	run := &sprintRun{target: from + n, n: n, began: t, timeout: cmp.Or(s.sprintTimeout, DefaultSprintTimeout), frozen: frozen, done: done, end: make(chan struct{})}
	s.sprint = run
	s.clock.Store(&tickClock{tick: from + n, start: t, length: c.length, gated: true, floor: from})
	s.sprinting.Store(true)
	// Regions waiting for their next tick at the old pace are due now.
	for _, r := range s.queue {
		r.next = t
	}
	heap.Init(&s.queue)
	s.sprintWG.Add(1)
	go s.watchSprint(run)
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

// sprintStart is the world tick a sprint starts from: the one the furthest part reached. A
// running world is stopped there first (halt). Under s.mu.
func (s *Scheduler) sprintStart() int64 {
	if s.clock.Load().gated {
		return s.reached()
	}
	return s.halt()
}

// SetSprintTimeout changes how long the sprints started from now on may take before they are ended
// early: a region that never ticks again (its dimension closed) must not hold the world in a sprint
// for ever. 0 is DefaultSprintTimeout. Safe from any goroutine.
func (s *Scheduler) SetSprintTimeout(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sprintTimeout = d
}

// StopSprint ends the sprint early: the world goes back to what it was, at the tick the
// furthest part reached, and the sprint's done hears it was not complete. It reports whether
// a sprint was running. Safe from any goroutine.
func (s *Scheduler) StopSprint() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sprint == nil {
		return false
	}
	s.sprint.stop()
	return true
}

// watchSprint waits until every part ran the sprint's ticks, puts the clock back and reports.
func (s *Scheduler) watchSprint(run *sprintRun) {
	defer s.sprintWG.Done()
	poll := time.NewTicker(sprintPoll)
	defer poll.Stop()
	complete := false
	for waiting := true; waiting; {
		select {
		case <-s.stop:
			waiting = false
		case <-run.end:
			waiting = false
		case t := <-poll.C:
			s.mu.Lock()
			left := s.behind(run.target)
			s.mu.Unlock()
			if left <= 0 {
				complete, waiting = true, false
			} else if t.Sub(run.began) > run.timeout {
				waiting = false
			}
		}
	}
	s.mu.Lock()
	t := time.Now()
	res := SprintResult{Ticks: run.n, Took: t.Sub(run.began), Complete: complete, Frozen: run.frozen}
	if s.sprint != run {
		// Another sprint took this one's place and owns the clock; it started where this one
		// had got to.
		res.Ran = max(s.clock.Load().floor-(run.target-run.n), 0)
	} else {
		// Back to what it was, at the tick the furthest part ran to: a sprint cut short does
		// not leave the world's tick ahead of what was simulated.
		c, now := s.clock.Load(), s.reached()
		res.Ran = max(now-(run.target-run.n), 0)
		if run.frozen {
			s.clock.Store(&tickClock{tick: now, start: t, length: c.length, gated: true, floor: now})
		} else {
			s.clock.Store(&tickClock{tick: now, start: t, length: c.length})
		}
		s.sprinting.Store(false)
		s.sprint = nil
	}
	s.mu.Unlock()
	if run.done != nil {
		run.done(res)
	}
}

// tickTimeSamples is how many region tick times the scheduler remembers for TickTimes.
const tickTimeSamples = 100

// tickTimes is a ring of the last tickTimeSamples simulated region tick times, written by
// every region's tick goroutine without a lock: a slot holds nanoseconds, 0 while unused.
type tickTimes struct {
	// next counts the samples ever written; the next one goes to next modulo the size.
	next atomic.Uint64
	// ns are the samples, in nanoseconds.
	ns [tickTimeSamples]atomic.Int64
}

// add records one tick time. Allocates nothing.
func (t *tickTimes) add(took time.Duration) {
	i := t.next.Add(1) - 1
	t.ns[i%tickTimeSamples].Store(max(int64(took), 1))
}

// TickTimeStats sums up the last simulated region ticks (Scheduler.TickTimes).
type TickTimeStats struct {
	// Samples is how many tick times the numbers are from: up to 100, the newest.
	Samples int
	// Mean is their average; P50, P95 and P99 the times half, 95% and 99% of them were
	// within.
	Mean, P50, P95, P99 time.Duration
}

// TickTimes sums up the last 100 simulated ticks of the regions (every region's ticks go
// into the same 100): their mean and percentiles. Ticks of a frozen world are not counted.
// Safe from any goroutine; allocates nothing.
func (s *Scheduler) TickTimes() TickTimeStats {
	var buf [tickTimeSamples]int64
	n := 0
	var sum int64
	for i := range s.times.ns {
		if v := s.times.ns[i].Load(); v > 0 {
			buf[n] = v
			sum += v
			n++
		}
	}
	if n == 0 {
		return TickTimeStats{}
	}
	got := buf[:n]
	slices.Sort(got)
	return TickTimeStats{
		Samples: n, Mean: time.Duration(sum / int64(n)),
		P50: time.Duration(percentile(got, 50)), P95: time.Duration(percentile(got, 95)), P99: time.Duration(percentile(got, 99)),
	}
}

// percentile is the value p percent of the sorted values are at or below (nearest rank); 0
// for none.
func percentile(sorted []int64, p int) int64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := (len(sorted)*p + 99) / 100
	return sorted[min(max(rank, 1), len(sorted))-1]
}
