package player

import (
	"math"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/function"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Functions nobody runs at that moment: those of the packs' tick.json, those /schedule set to a time and
// those it set to wait for an area. They run on a goroutine of their own, started with the first of them,
// as the console does: what a line needs of the world is held until the functions of that tick are done.

// functionQueue is the world's functions and what runs them later.
type functionQueue struct {
	// library is the functions there are, nil before LoadFunctions.
	library atomic.Pointer[function.Library]
	// schedule is what /schedule set to run, never nil once the host started.
	schedule *function.Schedule
	// ticked is set when the functions that run every tick are to run.
	ticked atomic.Bool

	// mu guards all that follows.
	mu sync.Mutex
	// ready are the ones whose area is there, to run at once.
	ready []function.Waiting
	// wake has the goroutine look for work; nil until it is started.
	wake chan struct{}
	// done is closed when the goroutine ended.
	done chan struct{}
	// closed is set once nothing may run any more.
	closed bool
}

// setUpFunctions takes what the world has saved of /schedule.
func (h *Host) setUpFunctions(s *function.Schedule) {
	if s == nil {
		s, _ = function.LoadSchedule(nil)
	}
	h.functions.schedule = s
}

// FunctionSchedule is what /schedule set to run later. Runs: anywhere.
func (h *Host) FunctionSchedule() *function.Schedule { return h.functions.schedule }

// ScheduleFunction has the server run a function some ticks from now, at once for none, and returns the
// world's tick that will be. replace drops the times the function was set to before. Runs: anywhere.
func (h *Host) ScheduleFunction(f *function.Function, ticks int64, replace bool) int64 {
	at := h.overworld.CurrentTick() + ticks
	h.functions.schedule.AddTimed(f.Name, at, replace)
	if ticks == 0 {
		h.wakeFunctions()
	}
	return at
}

// RunWhenLoaded runs a function as src once an area of the source's dimension is loaded and ticks:
// now, reporting true, or later, after a restart too. Runs: the source's region.
func (h *Host) RunWhenLoaded(src command.Source, f *function.Function, area function.Area) (now bool) {
	d := SourceDimension(src)
	if d == nil {
		return false
	}
	w := function.Waiting{Function: f.Name, Dimension: d.ID(), Area: area, Origin: functionOrigin(src)}
	lo, hi, ok := h.functionArea(w)
	switch {
	case !ok:
	case h.sourceAreaTicks(src, d, lo, hi):
		h.functionRan(f, h.RunFunction(src, f))
		return true
	case h.ticking.areas.Covers(d.ID(), lo[0], lo[1], hi[0], hi[1]):
		// Loaded, but by regions this command cannot look at.
		h.readyFunction(w)
		return true
	}
	h.functions.schedule.AddWaiting(w)
	return false
}

// sourceAreaTicks reports whether a source's command can see that the chunks lo to hi of d are loaded
// and tick. Runs: the source's region.
func (h *Host) sourceAreaTicks(src command.Source, d *world.Dimension, lo, hi mcdb.ChunkPos) bool {
	r := SourceRegion(src)
	if c := sourceConsole(src); r == nil && c != nil {
		if held := c.hold(d); held != nil {
			r, _ = held.RegionAt(lo)
		}
	}
	return r != nil && r.Dimension() == d && chunksTicking(r, lo, hi)
}

// chunksTicking is AreaTicking for the chunks lo to hi.
func chunksTicking(r *world.Region, lo, hi mcdb.ChunkPos) bool {
	return AreaTicking(r, cube.Pos{int(lo[0]) << 4, 0, int(lo[1]) << 4}, cube.Pos{int(hi[0]) << 4, 0, int(hi[1]) << 4})
}

// functionOrigin is what is kept of a source, to run a function as it later.
func functionOrigin(src command.Source) (o function.Origin) {
	c, moved := src.(*ContextSource)
	origin := src
	if moved {
		origin = c.origin
	}
	if p, ok := SourcePlayer(origin); ok {
		o.Asker, o.Executor = p.uniqueID, p.uniqueID
		if !moved {
			return o
		}
	} else if sourceConsole(src) != nil && !moved {
		return o
	}
	o.Placed, o.Position = true, src.Position()
	o.Yaw, o.Pitch = src.Rotation()
	if d := SourceDimension(src); d != nil {
		o.Dimension = d.ID()
	}
	if moved {
		o.Executor = 0
		switch e := c.executor.(type) {
		case *Player:
			if e != nil {
				o.Executor = e.uniqueID
			}
		case EntityTarget:
			o.Executor = e.UniqueID()
		}
	}
	return o
}

// functionArea is the first and last chunk a function waits for, false when there is no such ticking
// area.
func (h *Host) functionArea(w function.Waiting) (lo, hi mcdb.ChunkPos, ok bool) {
	if w.Area.Kind != function.TickingArea {
		return w.Area.Lo, w.Area.Hi, true
	}
	for _, a := range h.ticking.areas.All() {
		if a.Dimension == w.Dimension && strings.EqualFold(a.Name, w.Area.Name) {
			c := a.Chunks()
			return mcdb.ChunkPos{c[0], c[1]}, mcdb.ChunkPos{c[2], c[3]}, true
		}
	}
	return lo, hi, false
}

// functionTick has the functions run whose turn it is this tick, once the functions are loaded: one
// that was due before stays set. Runs: the global owner.
func (h *Host) functionTick() {
	if h.Functions() == nil {
		return
	}
	if len(h.Functions().Tick()) > 0 {
		h.functions.ticked.Store(true)
	} else if h.overworld == nil || !h.functions.schedule.DueBy(h.overworld.CurrentTick()) {
		return
	}
	h.wakeFunctions()
}

// tickFunctionQueue runs the functions that waited for an area whose first chunk just ticked, once the
// functions are loaded. Runs: owner of r.
func (h *Host) tickFunctionQueue(r *world.Region, pos mcdb.ChunkPos) {
	waiting := h.functions.schedule.Waiting()
	if len(waiting) == 0 || h.Functions() == nil {
		return
	}
	dim := r.Dimension().ID()
	for _, w := range waiting {
		if w.Dimension != dim {
			continue
		}
		lo, hi, ok := h.functionArea(w)
		if !ok || lo != pos || !chunksTicking(r, lo, hi) {
			continue
		}
		// A player's own waits until they are back.
		if o := w.Origin; o.Executor != 0 && !o.Placed && h.onlineByUniqueID(o.Executor) == nil {
			continue
		}
		if h.functions.schedule.Take(w) {
			h.readyFunction(w)
		}
	}
}

// readyFunction has a function run at once whose area is there. Runs: anywhere.
func (h *Host) readyFunction(w function.Waiting) {
	h.functions.mu.Lock()
	h.functions.ready = append(h.functions.ready, w)
	h.functions.mu.Unlock()
	h.wakeFunctions()
}

// wakeFunctions has the functions' goroutine look for work, starting it the first time. Runs: anywhere.
func (h *Host) wakeFunctions() {
	q := &h.functions
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	if q.wake == nil {
		q.wake, q.done = make(chan struct{}, 1), make(chan struct{})
		go func(wake <-chan struct{}, done chan<- struct{}) {
			defer close(done)
			for range wake {
				h.runFunctions()
			}
		}(q.wake, q.done)
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// close ends the functions' goroutine once what it runs is done. Runs: not on that goroutine.
func (q *functionQueue) close() {
	q.mu.Lock()
	first := !q.closed
	q.closed = true
	if q.wake != nil && first {
		close(q.wake)
	}
	done := q.done
	q.mu.Unlock()
	if done != nil {
		<-done
	}
}

// runFunctions runs all that is to run now, in BDS's order: those of every tick, those whose time has
// come, then those whose area is there. Runs: the functions' goroutine.
func (h *Host) runFunctions() {
	defer func() {
		if v := recover(); v != nil {
			h.panicked(v, debug.Stack())
		}
	}()
	src := &ConsoleSource{h: h, waits: true}
	defer src.release()
	library := h.Functions()
	if h.functions.ticked.Swap(false) {
		for _, f := range library.Tick() {
			h.RunFunction(src, f)
		}
	}
	for _, t := range h.functions.schedule.Due(h.overworld.CurrentTick()) {
		if f, ok := library.Find(t.Function); ok {
			h.functionRan(f, h.RunFunction(src, f))
		}
	}
	h.functions.mu.Lock()
	ready := h.functions.ready
	h.functions.ready = nil
	h.functions.mu.Unlock()
	for _, w := range ready {
		f, ok := library.Find(w.Function)
		if !ok {
			continue
		}
		if c, ok := h.originSource(src, w.Origin); ok {
			h.functionRan(f, h.RunFunction(c, f))
		}
	}
}

// functionRan tells the operators how many entries of a scheduled function ran; one without any is not
// told of.
func (h *Host) functionRan(f *function.Function, entries int64) {
	if entries > 0 {
		h.tellOperatorsRan(f.Name, strconv.FormatInt(entries, 10))
	}
}

// originSource is the source a function runs as that waited for its area, false when the entity it was
// to run as is gone. Runs: the functions' goroutine.
func (h *Host) originSource(console *ConsoleSource, o function.Origin) (command.Source, bool) {
	c := NewContextSource(console)
	if o.Executor != 0 {
		t := h.heldTarget(console, o.Executor)
		if t == nil {
			return nil, false
		}
		c = c.WithExecutor(t)
		if !o.Placed {
			feet, rot, d, _ := TargetPosition(t)
			return c.WithDimension(d, feet).WithPosition(feet, t).WithRotation(rot.Yaw, rot.Pitch), true
		}
	}
	if o.Placed {
		d := h.dimension(o.Dimension)
		if d == nil {
			return nil, false
		}
		c = c.WithDimension(d, o.Position).WithRotation(o.Yaw, o.Pitch)
	}
	return c, true
}

// heldTarget is the player online or the entity in any dimension with a unique ID, nil for none, its
// region held for the console. Runs: the console's goroutine.
func (h *Host) heldTarget(console *ConsoleSource, id int64) command.Target {
	if p := h.onlineByUniqueID(id); p != nil {
		return p
	}
	for _, d := range [...]*world.Dimension{h.overworld, h.nether, h.end} {
		held := console.hold(d)
		if held == nil {
			continue
		}
		for _, r := range held.Regions() {
			for _, e := range r.AppendEntities(nil) {
				if e.UniqueID() == id && !e.Removed() {
					t := EntityTarget{e: e}
					t.ensureReady()
					return t
				}
			}
		}
	}
	return nil
}

// ChunkSquare is the chunks within a radius, in chunks, of a block column's, held to what a chunk
// position can say.
func ChunkSquare(x, z int, radius int32) (lo, hi mcdb.ChunkPos) {
	for i, v := range [2]int{x >> 4, z >> 4} {
		lo[i] = int32(max(v-int(radius), math.MinInt32>>4)) //nolint:gosec // held to the range
		hi[i] = int32(min(v+int(radius), math.MaxInt32>>4)) //nolint:gosec // held to the range
	}
	return lo, hi
}
