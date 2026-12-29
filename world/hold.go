package world

import (
	"slices"
	"time"

	"github.com/helix-bedrock/world/mcdb"
)

// Held is a dimension whose regions stand still between two ticks, so that one goroutine may
// read and change the blocks and entities of all of them, as BDS's one tick thread always may.
// Dimension.Hold makes one; nothing of the dimension ticks until Release.
type Held struct {
	d *Dimension
	// regions are the dimension's regions when the hold began, or after the last tick run in it (renew).
	regions []*Region
	// guest is set on a hold let in by another one, which holds on after it (Yield).
	guest bool
}

// Hold waits for the regions ticking now to end their tick, keeps every region of the dimension
// from starting another, and runs the work already queued for them, so what was asked for before
// is seen. No scheduler goroutine waits meanwhile: other dimensions tick on. Every Hold needs a
// Release, soon: the world stands still for its players. It reports false once the dimension
// closes. It is for rare work such as a command typed on the console. Runs: on a goroutine of
// its own; never on a region, which would wait for itself.
func (d *Dimension) Hold() (*Held, bool) {
	d.mu.Lock()
	d.asking++
	for d.held && !d.lent && !d.closing {
		d.idle.Wait()
	}
	d.asking--
	if d.closing {
		d.mu.Unlock()
		return nil, false
	}
	if d.lent {
		d.lent = false
		h := &Held{d: d, regions: slices.Clone(d.regions), guest: true}
		d.mu.Unlock()
		h.Settle()
		return h, true
	}
	// From here on no region starts a tick, so the count only falls.
	d.held = true
	for d.ticking > 0 {
		d.idle.Wait()
	}
	h := &Held{d: d, regions: slices.Clone(d.regions)}
	d.mu.Unlock()
	for _, r := range h.regions {
		r.ticking.Store(true)
	}
	h.Settle()
	return h, true
}

// settleRounds is how many times over Settle runs queued work: a mob spawned in a chunk asked
// for is two steps, and work that queues itself again each time is left for the ticks.
const settleRounds = 4

// Settle runs the work queued for the regions, and what that queues in turn, so what it does,
// such as an entity joining, is seen before the next tick.
func (h *Held) Settle() {
	for range settleRounds {
		for _, r := range h.regions {
			r.drain()
		}
	}
}

// Release lets the regions tick again, those that were due meanwhile at once. The Held and what
// it gave out are not to be used after it.
func (h *Held) Release() {
	if h.guest {
		h.d.mu.Lock()
		h.d.guestLeft = true
		h.d.idle.Broadcast()
		h.d.mu.Unlock()
		return
	}
	for _, r := range h.regions {
		r.ticking.Store(false)
	}
	d := h.d
	d.mu.Lock()
	defer d.mu.Unlock()
	d.held = false
	for _, r := range d.regions {
		if r.state == stateReady && !r.queued {
			d.schedule(r)
		}
	}
	d.idle.Broadcast()
}

// Yield lets every other Hold waiting for the dimension in, such as a console command's, and returns when they are
// done: a long hold calls it between two ticks. came reports whether there was one, and ok is false once the dimension
// closes: then Release it. The regions stay held all the while.
func (h *Held) Yield() (came, ok bool) {
	defer h.renew()
	d := h.d
	d.mu.Lock()
	defer d.mu.Unlock()
	for d.asking > 0 && !d.closing {
		d.lent, d.guestLeft = true, false
		d.idle.Broadcast()
		for !d.guestLeft && (!d.lent || !d.closing) {
			d.idle.Wait()
		}
		d.lent, came = false, true
	}
	return came, !d.closing
}

// renew holds the regions the dimension has now: work and ticks run meanwhile make new ones and join others.
func (h *Held) renew() {
	h.d.mu.Lock()
	if !slices.Equal(h.regions, h.d.regions) {
		h.regions = slices.Clone(h.d.regions)
	}
	h.d.mu.Unlock()
	for _, r := range h.regions {
		r.ticking.Store(true)
	}
}

// arrange joins and splits the regions as they do between two ticks (Dimension.maintain), in the order they were made.
func (h *Held) arrange() {
	h.d.mu.Lock()
	for _, r := range h.regions {
		if r.state == stateReady {
			h.d.maintain(r)
		}
	}
	h.d.mu.Unlock()
	h.renew()
}

// Regions are the dimension's regions, in the order they were made. Do not change the slice.
func (h *Held) Regions() []*Region { return h.regions }

// RegionAt is the region that owns the section of the chunk at pos; false if none did when the
// hold began. The chunk itself may still be missing.
func (h *Held) RegionAt(pos mcdb.ChunkPos) (*Region, bool) {
	s := h.d.sectionOf(pos)
	for _, r := range h.regions {
		if _, ok := r.sections[s]; ok {
			return r, true
		}
	}
	return nil, false
}

// Holds reports whether r is one of the regions held.
func (h *Held) Holds(r *Region) bool { return slices.Contains(h.regions, r) }

// Tick runs one world tick of the dimensions held, on this goroutine: their regions tick one after the other, by
// dimension and then in the order they were made, so that the same world runs the same way every time, which regions
// ticking side by side do not promise. It is how /playback records and runs a recording again. The world stays held
// and its clock stands at the tick run; it is frozen when it is released, and Unfreeze lets it go on by itself. A
// region whose tick panics is reported to the panic handler. Regions join and split once all of them have ticked.
func Tick(held ...*Held) {
	if len(held) == 0 {
		return
	}
	held[0].d.sched.tickOnce()
	for _, h := range held {
		for _, r := range h.regions {
			h.d.guarded(r.tick)
		}
		h.arrange()
	}
}

// tickOnce lets every part of the frozen world run one tick more, whatever the time is.
func (s *Scheduler) tickOnce() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.halt()
	s.clock.Store(&tickClock{tick: now + 1, start: time.Now(), length: s.TickLength(), gated: true, floor: now})
}
