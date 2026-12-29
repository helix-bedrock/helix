package world

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/helix-bedrock/world/mcdb"
)

// The layout of regions changes only between ticks (RFC 0002): a region
// never grows into another while either ticks. A region that must merge
// with one still ticking parks, without ticking, until that one ends its
// tick; a region a parked one waits for parks too when its tick ends, so
// the merge always happens and no tick ever waits.

// DefaultOverrunLogInterval is Config.OverrunLogInterval when it is 0.
const DefaultOverrunLogInterval = 5 * time.Second

// newRegion makes an empty region. Under d.mu.
func (d *Dimension) newRegion(next time.Time) *Region {
	d.nextID++
	r := &Region{
		d: d, id: d.nextID, seq: d.sched.workers.seq.Add(1), next: next,
		sections: map[sectionPos]struct{}{}, chunks: map[mcdb.ChunkPos]*Chunk{}, holds: map[mcdb.ChunkPos]int{},
		sectionHolds: map[sectionPos]int{}, loading: map[mcdb.ChunkPos]*chunkLoad{}, awaiting: map[mcdb.ChunkPos][]func(*Region){},
		byChunk: map[mcdb.ChunkPos][]*Entity{}, lcg: randomTickSeed, light: &lightWork{}, rnd: d.sched.newRandom(),
	}
	r.actorsByChunk, r.targetsByChunk, r.hearersByChunk, r.pushedByChunk = newChunkIndexes()
	d.regions = append(d.regions, r)
	d.sched.regions.Add(1)
	d.sched.Register(&r.gate)
	r.simTick = r.gate.tick.Load()
	return r
}

// schedule queues a ready region's next tick. Under d.mu.
func (d *Dimension) schedule(r *Region) {
	if !d.closing {
		d.sched.workers.schedule(r)
	}
}

// kill removes a region that was merged away or has nothing left. Under
// d.mu.
func (d *Dimension) kill(r *Region) {
	r.state = stateDead
	d.sched.regions.Add(-1)
	d.sched.ticked.Add(-r.ticked.Swap(0))
	d.sched.Unregister(&r.gate)
	for s := range r.sections {
		if d.sections[s] == r {
			delete(d.sections, s)
		}
	}
	d.regions = slices.DeleteFunc(d.regions, func(o *Region) bool { return o == r })
	d.parked = slices.DeleteFunc(d.parked, func(o *Region) bool { return o == r })
}

// runTick ticks r on a scheduler goroutine, then merges, splits or removes
// it as needed.
func (d *Dimension) runTick(r *Region) {
	d.mu.Lock()
	if r.state != stateReady || d.closing {
		d.mu.Unlock()
		return
	}
	if d.held {
		d.heldBack = append(d.heldBack, r)
		d.mu.Unlock()
		return
	}
	r.state = stateTicking
	d.ticking++
	d.mu.Unlock()

	start, tick := time.Now(), d.sched.CurrentTick()
	r.ticking.Store(true)
	ended := false
	defer func() {
		if !ended {
			d.tickFailed(r)
		}
	}()
	r.tick()
	took := r.phases.total()
	// Still marked ticking, so the region's chunks and entities are its own to count.
	d.observe(r, start, took, tick)
	r.ticking.Store(false)
	ended = true

	d.mu.Lock()
	defer d.mu.Unlock()
	d.ticking--
	r.state = stateReady
	r.info = RegionInfo{Chunks: len(r.chunks), Viewers: len(r.viewers), LastTick: took}
	r.meter.Add(start, took)
	if r.simulating {
		d.sched.times.add(took)
	}
	// Ticks keep to a fixed schedule, so a tick that started a little late (timers wake up
	// a millisecond or so after they were due) is made up by the next one starting a little
	// sooner, and the rate stays at 20, as BDS's. A region a whole tick or more behind starts
	// its schedule again from now: it never ticks twice in a row to catch up.
	// Pace, not TickLength: during a sprint the next tick is due at once.
	length := d.sched.Pace()
	if r.next.Add(length).Before(start) {
		r.next = start
	}
	r.next = r.next.Add(length)
	if took > length && length > sprintPace && start.Sub(r.lastWarn) > d.conf.OverrunLogInterval {
		r.lastWarn = start
		d.log.Warn("region tick over budget", "region", r.id, "took", took, "chunks", len(r.chunks), "viewers", len(r.viewers), "entities", len(r.entities), "phases", r.phases.String())
	}
	d.maintain(r)
	if r.state == stateReady && d.wantedByParked(r) {
		r.state = stateParked
		d.parked = append(d.parked, r)
	}
	reschedule := r.state == stateReady
	d.settleParked()
	if d.closing || d.held {
		d.idle.Broadcast()
	}
	if d.closing {
		return
	}
	if reschedule && r.state == stateReady {
		d.sched.workers.schedule(r)
	}
}

// maintain merges r with the regions it came close to, splits it if its
// sections no longer touch, and removes it once it has nothing left. Under
// d.mu, with r not ticking.
func (d *Dimension) maintain(r *Region) {
	for {
		near := d.neighbours(r, false)
		if len(near) == 0 {
			break
		}
		if anyTicking(near) {
			r.state = stateParked
			d.parked = append(d.parked, r)
			return
		}
		// A region taken in brings its new sections, and with them the regions it was itself
		// still waiting to merge with: look again until none is left.
		d.absorbAll(r, near)
	}
	if r.contested {
		// The regions it waited for let their sections go meanwhile, and neighbours claimed
		// them: what it holds there was never asked for.
		d.loadClaimed(r)
	}
	d.settle(r)
}

// settle ends a layout change of r: it splits r if needed and removes it if
// it has nothing left. Under d.mu.
func (d *Dimension) settle(r *Region) {
	r.added = r.added[:0]
	if r.reshaped {
		r.reshaped = false
		d.split(r)
	}
	if r.idle() {
		d.kill(r)
	}
}

// claim gives r the section s if no region owns it. Under d.mu.
func (d *Dimension) claim(r *Region, s sectionPos) {
	switch o, ok := d.sections[s]; {
	case !ok:
		d.sections[s] = r
		r.sections[s] = struct{}{}
		r.added = append(r.added, s)
		r.reshaped = true
	case o != r:
		r.contested = true
	}
}

// neighbours returns the regions r must merge with, ordered by ID: the
// owners of sections r holds chunks in, and the regions within
// MergeDistance of its new sections (of all its sections if all is set), without crashed ones.
// Sections r waited for that are free now are claimed. Under d.mu.
func (d *Dimension) neighbours(r *Region, all bool) []*Region {
	var out []*Region
	add := func(o *Region) {
		if o != r && o.state != stateCrashed && !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	if r.contested {
		for s := range r.sectionHolds {
			if _, own := r.sections[s]; own {
				continue
			}
			if o, ok := d.sections[s]; ok {
				add(o)
			} else {
				d.claim(r, s)
			}
		}
	}
	secs := r.added
	if all {
		secs = slices.Collect(maps.Keys(r.sections))
	}
	m := d.conf.MergeDistance
	for _, s := range secs {
		for dx := -m; dx <= m; dx++ {
			for dz := -m; dz <= m; dz++ {
				if o, ok := d.sections[sectionPos{s[0] + dx, s[1] + dz}]; ok {
					add(o)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b *Region) int { return cmp.Compare(a.id, b.id) })
	return out
}

func anyTicking(regions []*Region) bool {
	return slices.ContainsFunc(regions, func(o *Region) bool { return o.state == stateTicking })
}

// absorbAll merges every region of near into r, then loads what r holds in
// the sections it gained. Under d.mu, with none of them ticking.
func (d *Dimension) absorbAll(r *Region, near []*Region) {
	for _, o := range near {
		d.absorb(r, o)
	}
	d.loadClaimed(r)
}

// loadClaimed loads what r holds in the sections it gained, and leaves it contested while it
// still holds chunks in a section another region owns. Under d.mu, with r not ticking.
func (d *Dimension) loadClaimed(r *Region) {
	r.contested = false
	for s := range r.sectionHolds {
		if _, own := r.sections[s]; !own {
			r.contested = true
			break
		}
	}
	r.requestMissing()
}

// absorb moves everything src owns into dst, by pointer. Under d.mu.
func (d *Dimension) absorb(dst, src *Region) {
	for s := range src.sections {
		d.sections[s] = dst
		dst.sections[s] = struct{}{}
	}
	clear(src.sections)
	// The two may be at different world ticks: what waits keeps how long it has left.
	src.shiftTicks(dst.simTick - src.simTick)
	// Chunk tick stamps count the region's own ticks: move src's onto dst's count.
	shift := int64(dst.ticks) - int64(src.ticks) //nolint:gosec // tick counts
	for _, c := range src.chunks {
		c.tickedAt += shift
		c.plannedAt = -1
		c.r = dst
	}
	maps.Copy(dst.chunks, src.chunks)
	src.chunkDrops++ // for ChunkCache: src is going away
	for pos, n := range src.holds {
		dst.holds[pos] += n
	}
	for s, n := range src.sectionHolds {
		dst.sectionHolds[s] += n
	}
	// Work run between two ticks (Held.Settle) leaves what it has to send to the next one.
	dst.encodes = append(dst.encodes, src.encodes...)
	dst.chunkPackets = append(dst.chunkPackets, src.chunkPackets...)
	dst.outbox = append(dst.outbox, src.outbox...)
	maps.Copy(dst.loading, src.loading)
	for pos, fns := range src.awaiting {
		dst.awaiting[pos] = append(dst.awaiting[pos], fns...)
	}
	for _, h := range src.tickets {
		dst.addTicketHold(h)
	}
	src.tickets = nil
	for _, v := range src.viewers {
		v.region = dst
	}
	dst.viewers = append(dst.viewers, src.viewers...)
	slices.SortFunc(dst.viewers, func(a, b *Viewer) int { return cmp.Compare(a.id, b.id) })
	for _, e := range src.entities {
		e.setRegion(dst)
		dst.insertEntity(e)
	}
	dst.added = append(dst.added, src.added...)
	dst.reshaped = dst.reshaped || src.reshaped
	dst.contested = dst.contested || src.contested
	src.inMu.Lock()
	// A viewer on its way here follows its queued work.
	for _, q := range src.in {
		if q.v != nil && q.v.region == src {
			q.v.region = dst
		}
	}
	dst.inMu.Lock()
	dst.in = append(dst.in, src.in...)
	dst.addsWait.Store(true)
	src.in = nil
	dst.queueLoaded()
	dst.inMu.Unlock()
	src.inMu.Unlock()
	if rt, ok := d.conf.Ticker.(RegionTicker); ok {
		rt.RegionsMerged(dst, src)
	}
	d.kill(src)
}

// queueLoaded moves the work waiting for chunks r has loaded to its next tick: a merge can
// bring a chunk and the work waiting for it together, and no arrival is left to run that
// work. Under d.mu and r.inMu, with r not ticking.
func (r *Region) queueLoaded() {
	var ready []mcdb.ChunkPos
	for pos := range r.awaiting {
		if _, ok := r.chunks[pos]; ok {
			ready = append(ready, pos)
		}
	}
	slices.SortFunc(ready, func(a, b mcdb.ChunkPos) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	for _, pos := range ready {
		for _, fn := range r.awaiting[pos] {
			// The chunk is here, so runAt runs fn at once; the hold taken while it waited goes.
			r.in = append(r.in, entry{fn: func(r *Region) { r.runAt(pos, fn); r.release(pos) }, pos: pos, at: true})
		}
		delete(r.awaiting, pos)
	}
}

// wantedByParked reports whether a parked region waits to merge with r.
// Under d.mu.
func (d *Dimension) wantedByParked(r *Region) bool {
	for _, p := range d.parked {
		if p != r && slices.Contains(d.neighbours(p, true), r) {
			return true
		}
	}
	return false
}

// settleParked merges every parked region whose neighbours all stopped
// ticking, and schedules it again. Under d.mu.
func (d *Dimension) settleParked() {
	for changed := true; changed; {
		changed = false
		for _, p := range slices.Clone(d.parked) {
			if p.state != stateParked {
				continue
			}
			if !d.absorbNear(p) {
				continue
			}
			d.parked = slices.DeleteFunc(d.parked, func(o *Region) bool { return o == p })
			p.state = stateReady
			d.settle(p)
			if p.state == stateReady {
				d.schedule(p)
			}
			changed = true
		}
	}
}

// absorbNear merges p, a parked region, with every region near it, and with those near the
// ones it takes in; false if one of them is ticking, and p has to wait on. Under d.mu.
func (d *Dimension) absorbNear(p *Region) bool {
	for {
		near := d.neighbours(p, true)
		if anyTicking(near) {
			return false
		}
		d.absorbAll(p, near)
		if len(near) == 0 {
			return true
		}
	}
}

// split gives each group of r's sections that no longer touches the rest
// its own region; the largest group stays in r. What is tied has to be saved from one
// region: r then stays whole for one more tick, which saves it (handOff). Under d.mu, with r not
// ticking.
func (d *Dimension) split(r *Region) {
	groups := d.sectionGroups(r.sections)
	if len(groups) < 2 {
		return
	}
	if r.anyTied() {
		r.reshaped = true
		return
	}
	for _, g := range groups[1:] {
		n := d.newRegion(r.next)
		// The chunks keep their tick stamps, so the new region counts on from r.
		n.ticks = r.ticks
		n.simTick = r.simTick
		n.gate.tick.Store(r.simTick)
		in := func(pos mcdb.ChunkPos) bool { _, ok := g[d.sectionOf(pos)]; return ok }
		for s := range g {
			d.sections[s] = n
			n.sections[s] = struct{}{}
			delete(r.sections, s)
			if h, ok := r.sectionHolds[s]; ok {
				n.sectionHolds[s] = h
				delete(r.sectionHolds, s)
			}
		}
		moveIf(n.chunks, r.chunks, in)
		for _, c := range n.chunks {
			c.r = n
		}
		r.chunkDrops++ // for ChunkCache
		moveIf(n.holds, r.holds, in)
		moveIf(n.loading, r.loading, in)
		moveIf(n.awaiting, r.awaiting, in)
		if rt, ok := d.conf.Ticker.(RegionTicker); ok {
			rt.RegionSplit(r, n, in)
		}
		kept := r.tickets[:0]
		for _, h := range r.tickets {
			var mine, theirs []mcdb.ChunkPos
			for _, pos := range h.chunks {
				if in(pos) {
					theirs = append(theirs, pos)
				} else {
					mine = append(mine, pos)
				}
			}
			if len(theirs) > 0 {
				n.tickets = append(n.tickets, ticketHold{t: h.t, chunks: theirs})
			}
			if len(mine) > 0 {
				kept = append(kept, ticketHold{t: h.t, chunks: mine})
			}
		}
		clear(r.tickets[len(kept):])
		r.tickets = kept
		r.viewers = slices.DeleteFunc(r.viewers, func(v *Viewer) bool {
			if v.lastRadius < 0 || !in(v.lastCentre) {
				return false
			}
			v.region = n
			n.viewers = append(n.viewers, v)
			return true
		})
		// A player's entity goes with its viewer, any other with its chunk.
		r.entities = slices.DeleteFunc(r.entities, func(e *Entity) bool {
			if v := e.conf.Viewer; (v != nil && v.region != n) || (v == nil && !in(e.chunk)) {
				return false
			}
			r.unindex(e)
			e.setRegion(n)
			n.insertEntity(e)
			return true
		})
		r.syncPlayers()
		r.inMu.Lock()
		n.addsWait.Store(true)
		r.in = slices.DeleteFunc(r.in, func(e entry) bool {
			if e.every {
				n.in = append(n.in, e)
				return false
			}
			if (e.at && in(e.pos)) || (e.v != nil && e.v.region == n) {
				n.in = append(n.in, e)
				return true
			}
			return false
		})
		r.inMu.Unlock()
		d.schedule(n)
	}
}

// moveIf moves the entries of src whose key passes in to dst.
func moveIf[V any](dst, src map[mcdb.ChunkPos]V, in func(mcdb.ChunkPos) bool) {
	for pos, v := range src {
		if in(pos) {
			dst[pos] = v
			delete(src, pos)
		}
	}
}

// sectionGroups splits sections into groups whose members are within
// MergeDistance of each other, largest first, in a fixed order.
func (d *Dimension) sectionGroups(sections map[sectionPos]struct{}) []map[sectionPos]struct{} {
	keys := slices.SortedFunc(maps.Keys(sections), func(a, b sectionPos) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	seen := make(map[sectionPos]bool, len(keys))
	var groups []map[sectionPos]struct{}
	m := d.conf.MergeDistance
	for _, k := range keys {
		if seen[k] {
			continue
		}
		g := map[sectionPos]struct{}{}
		stack := []sectionPos{k}
		seen[k] = true
		for len(stack) > 0 {
			s := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			g[s] = struct{}{}
			for dx := -m; dx <= m; dx++ {
				for dz := -m; dz <= m; dz++ {
					o := sectionPos{s[0] + dx, s[1] + dz}
					if _, ok := sections[o]; ok && !seen[o] {
						seen[o] = true
						stack = append(stack, o)
					}
				}
			}
		}
		groups = append(groups, g)
	}
	slices.SortStableFunc(groups, func(a, b map[sectionPos]struct{}) int { return len(b) - len(a) })
	return groups
}
