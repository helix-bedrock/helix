package world

import (
	"math"
	"slices"
	"sync"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
)

// scheduledTick is a tick taken out of a queue to run.
type scheduledTick struct {
	// pos is the block the tick is for.
	pos cube.Pos
	// block is the block state the tick was asked for.
	block uint32
	// typ is the block type of block.
	typ uint32
	// priority orders ticks due at the same time: lower runs first.
	priority int32
	// slot is the tick's slot in its queue, held until putBack or drop.
	slot int32
}

// heapTick is a waiting tick, in one word: its time in the top 32 bits, counted from its
// queue's base, then its priority plus priorityBias in 8 bits, then the slot saying what it is
// for in slotBits. A machine can leave a million ticks waiting on a few blocks, so a tick that
// repeats costs these 8 bytes and nothing else.
type heapTick uint64

const (
	// slotBits is how many bits of a heapTick name its slot.
	slotBits = 24
	// maxSlots is the most slots a queue can name.
	maxSlots = 1 << slotBits
	// priorityBits is how many bits of a heapTick hold its priority.
	priorityBits = 8
	// timeShift is where a heapTick's time starts.
	timeShift = slotBits + priorityBits
	// priorityBias makes a priority unsigned. Priorities outside -128 to 127 count as the
	// nearest of these; every block uses small ones.
	priorityBias = 1 << (priorityBits - 1)
)

// slot is the slot saying what t is for.
func (t heapTick) slot() int32 { return int32(t & (maxSlots - 1)) } //nolint:gosec // 24 bits

// priority is t's priority: lower runs first at the same time.
func (t heapTick) priority() int32 {
	return int32(t>>slotBits&(1<<priorityBits-1)) - priorityBias //nolint:gosec // 8 bits
}

// before reports whether a must run before b: earlier time, then lower priority. Ticks alike
// in both are not ordered by age: which one runs first follows from where the heap has them.
func (t heapTick) before(b heapTick) bool { return t>>slotBits < b>>slotBits }

// tickData is what the ticks of one slot are for: a block position and state. Every tick
// waiting for the same two shares the slot.
type tickData struct {
	// at is the block's position in its chunk (see packPos).
	at uint32
	// block is the block state the ticks were asked for, and typ its block type.
	block, typ uint32
	// n is how many ticks of the slot wait in the heap.
	n uint32
	// late is the latest time one of them waits for, counted from the queue's base.
	late uint32
	// next is the next slot of the same position and type but another state, or noSlot.
	next int32
	// held is how many ticks of the slot are being run (take), which keeps it in use.
	held uint8
	// dead is set once its ticks were cancelled: they stay in the heap until their turn, as in
	// BDS, where they still decide which of two equal ticks comes first, but never run.
	dead bool
	// chained is set while other slots of the same position and type are, or were, linked.
	chained bool
}

// noSlot ends a chain of slots.
const noSlot = int32(-1)

// packPos packs a position within a chunk: 24 bits of y, then z and x in 4 bits each.
func packPos(pos cube.Pos) uint32 {
	return uint32(pos[1]&0xffffff)<<8 | uint32(pos[2]&15)<<4 | uint32(pos[0]&15) //nolint:gosec // masked to their bits
}

// tickKey is a block position and block type: what has, cancel and the like look ticks up by.
type tickKey uint64

// keyOf returns the key of ticks at pos for blocks of type typ. A queue belongs to one chunk
// and only holds ticks inside it, so the position within the chunk is enough.
func keyOf(pos cube.Pos, typ uint32) tickKey { return tickKey(typ)<<32 | tickKey(packPos(pos)) }

// key is the key of d's ticks.
func (d *tickData) key() tickKey { return tickKey(d.typ)<<32 | tickKey(d.at) }

// used reports whether any tick, waiting or being run, is d's.
func (d *tickData) used() bool { return d.n != 0 || d.held != 0 }

// tickQueue is one of a chunk's two tick queues. As in BDS every tick asked for waits and
// runs, however many there are for the same block: machines are built on that backlog
// (helix#59). The ticks are a binary heap ordered by time, then priority, and it is the same
// heap as BDS's step for step (up, popTop), so ticks alike in both come out in BDS's order.
// That is why repeats are not stored as counts: where each one sits decides the order.
type tickQueue struct {
	// clock is the world tick the queue last ran at; new ticks are scheduled from it.
	clock int64
	// base is the world tick a heapTick's time counts from.
	base int64
	// ticks is the heap, the first tick to run first.
	ticks []heapTick
	// data is what each slot's ticks are for, and free the slots not in use.
	data []tickData
	free []int32
	// index is the first slot of each key.
	//
	// A slot that is freed leaves its entry: deleting from a map that ticks go in and out of
	// all the time fills it with deleted markers that every lookup has to step over. An entry
	// counts only while its slot is in use for the same key (see first); reindex drops the
	// stale ones once they outnumber the slots in use.
	index map[tickKey]int32
	// origin is the lowest block of the chunk, in x and z.
	origin [2]int
	// deadSlots is how many slots are dead and not yet free (see foldDead).
	deadSlots int
	// foldAt is how many dead slots the next foldDead waits for.
	foldAt int
	// backlog holds the ticks behind the heap, or is nil when the heap has them all.
	backlog *tickBacklog
	// warned is set once the backlog was logged.
	warned bool
}

const (
	// keptTicks is how many slots an empty queue keeps for its next ticks: a queue that grew
	// past it in a burst gives its memory back once it is empty.
	keptTicks = 1024
	// shrinkTicks is the heap capacity from which a queue gives memory back while it drains.
	shrinkTicks = 1 << 15
	// staleTicks is how many more entries than twice its slots in use a queue's index may
	// hold before reindex drops the stale ones.
	staleTicks = 64
	// foldTicks is how many dead slots a queue holds before foldDead joins them.
	foldTicks = 1024
	// timeReach is how far from its clock, either way, a queue can hold a time. Delays are
	// 32-bit, and so is the clock BDS saves.
	timeReach = 1 << 31
)

// load fills the queue from a saved one, adding the ticks in the order saved, as BDS does.
// typeOf gives a block's type and inside reports whether a position is in the chunk. Ticks for
// a block no longer there are kept: they do nothing when they run but take a turn.
func (q *tickQueue) load(ticks []chunk.ScheduledBlockUpdate, clock int64, typeOf func(block uint32) uint32, inside func(pos cube.Pos) bool) {
	q.clock = clock
	if len(ticks) == 0 {
		return
	}
	if q.index == nil && len(ticks) >= pooledTicks {
		q.reuse()
	}
	q.ticks = slices.Grow(q.ticks, min(len(ticks), maxHeapTicks))
	if at := slices.IndexFunc(ticks, func(t chunk.ScheduledBlockUpdate) bool { return t.Backlog != nil }); at >= 0 {
		q.loadBacklog(ticks[at].Backlog, typeOf, inside)
	}
	if q.index == nil {
		// No more slots than a big queue of generated terrain has: a longer list is a backlog
		// of many ticks for few blocks.
		n := min(len(ticks), 1<<12)
		q.index = make(map[tickKey]int32, n)
		q.data = slices.Grow(q.data, n)
	}
	block, typ := ticks[0].Block, typeOf(ticks[0].Block)
	// recent is the slot last used per column: a backlog names the same few blocks over and
	// over, and its load must not take a map lookup for each of a million ticks.
	var recent [256]int32
	for i := range ticks {
		t := &ticks[i]
		if t.Backlog != nil || !inside(t.Pos) {
			continue
		}
		if t.Block != block {
			block, typ = t.Block, typeOf(t.Block)
		}
		at := packPos(t.Pos)
		s := recent[at&255]
		if int(s) >= len(q.data) || q.data[s].at != at || q.data[s].block != block || q.data[s].n == 0 || q.data[s].dead {
			if s = q.slotFor(t.Pos, block, typ); s == noSlot {
				continue
			}
			recent[at&255] = s
		}
		// The ticks saved one by one go back in the heap, whatever the backlog holds.
		if h := q.count(s, min(max(t.Tick, clock-timeReach), clock+timeReach-1), 0); len(q.ticks) < maxHeapTicks {
			q.put(h)
		} else {
			q.addBehind(h)
		}
	}
}

const (
	// pooledTicks is how many ticks a queue must hold for its memory to go back to tickPool when
	// its chunk unloads, and how many a saved queue must list to take memory from it: generated
	// terrain loads thousands of ticks per chunk, and a player walking loads and unloads chunks
	// all the time.
	pooledTicks = 256
	// maxPooledTicks is the longest queue whose memory is kept: a backlog's goes back to the
	// runtime.
	maxPooledTicks = 1 << 14
)

// tickPool holds the memory of unloaded chunks' big tick queues, as *tickQueue with no ticks.
var tickPool sync.Pool

// reuse takes an unloaded queue's memory from tickPool, if there is one. The queue is empty.
func (q *tickQueue) reuse() {
	if p, ok := tickPool.Get().(*tickQueue); ok {
		q.ticks, q.index, q.data, q.free = p.ticks, p.index, p.data, p.free
	}
}

// release gives the queue's memory to tickPool if it is worth keeping, and leaves the queue
// empty. The queue must not be used after: its chunk is unloading. Without reuse the memory stays its own: a world that is
// recorded may be put back to when the chunk had it.
func (q *tickQueue) release(reuse bool) {
	if n := cap(q.ticks); n < pooledTicks || n > maxPooledTicks || q.index == nil || !reuse {
		*q = tickQueue{}
		return
	}
	clear(q.index)
	p := &tickQueue{ticks: q.ticks[:0], index: q.index, data: q.data[:0], free: q.free[:0]}
	*q = tickQueue{}
	tickPool.Put(p)
}

// rebase moves the queue back to now if its clock is ahead of it, which happens when the world
// tick went back because the server was killed before saving it. Each tick keeps how long it had
// left: otherwise it would wait for however long was lost. Beyond BDS, and only for this.
func (q *tickQueue) rebase(now int64) {
	if ahead := q.clock - now; ahead > 0 {
		q.shift(-ahead)
	}
}

// shift moves the queue's clock and every tick waiting by n ticks: each keeps how long it has
// left.
func (q *tickQueue) shift(n int64) {
	q.clock += n
	q.base += n
	if b := q.backlog; b != nil {
		b.shift += n
		q.findMin()
	}
}

// timeOf is the world tick t is due at.
func (q *tickQueue) timeOf(t heapTick) int64 { return q.base + int64(t>>timeShift) } //nolint:gosec // 32 bits

// offset is time counted from the queue's base, which it moves if time is out of its reach.
// Only ticks more than timeReach ticks old, years at one a tick, lose their order then.
func (q *tickQueue) offset(time int64) uint32 {
	if len(q.ticks) == 0 && q.backlog == nil {
		q.base = q.clock - timeReach
	}
	if d := time - q.base; d >= 0 && d <= math.MaxUint32 {
		return uint32(d)
	}
	base := q.clock - timeReach
	move := func(off uint32) uint32 {
		return uint32(min(max(q.base+int64(off)-base, 0), math.MaxUint32)) //nolint:gosec // clamped
	}
	all := [2][]heapTick{q.ticks}
	if q.backlog != nil {
		all[1] = q.backlog.open
	}
	for _, ticks := range all {
		for i, t := range ticks {
			ticks[i] = heapTick(move(uint32(t>>timeShift)))<<timeShift | t&(1<<timeShift-1) //nolint:gosec // 32 bits
		}
	}
	for i := range q.data {
		q.data[i].late = move(q.data[i].late)
	}
	q.base = base
	return uint32(min(max(time-base, 0), math.MaxUint32)) //nolint:gosec // clamped
}

// tickLists holds the lists generated chunks' ticks were in, as *[]chunk.ScheduledBlockUpdate,
// empty.
var tickLists sync.Pool

// lendTickList returns an empty list for a generator to put a new chunk's ticks in.
func lendTickList() []chunk.ScheduledBlockUpdate {
	if l, ok := tickLists.Get().(*[]chunk.ScheduledBlockUpdate); ok {
		return *l
	}
	return nil
}

// returnTickList keeps a list from lendTickList for the next chunk, once nothing reads it any more.
// got is the list the chunk had in the end. If that is another one, longer or the generator's own,
// it is left alone, and the next chunk gets a new one as long.
func returnTickList(lent, got []chunk.ScheduledBlockUpdate) {
	if n := cap(got); n < pooledTicks || n > maxPooledTicks {
		got = lent
	} else if cap(lent) == 0 || &lent[:1][0] != &got[:1][0] {
		got = make([]chunk.ScheduledBlockUpdate, 0, n)
	}
	if cap(got) == 0 {
		return
	}
	clear(got)
	got = got[:0]
	tickLists.Put(&got)
}

// tickCopies holds the memory of snapshots whose ticks were listed, as *tickQueue with no ticks.
var tickCopies sync.Pool

// releaseCopy gives the memory of a queue from snapshot to the next one, unless reuse is false (release). The queue must
// not be used after.
func (q *tickQueue) releaseCopy(reuse bool) {
	if n := cap(q.ticks); reuse && n >= pooledTicks && n <= maxPooledTicks {
		tickCopies.Put(&tickQueue{ticks: q.ticks[:0], data: q.data[:0]})
	}
	*q = tickQueue{}
}

// snapshot returns a copy of the queue that only save may be called on, by a worker while the
// queue goes on, and then releaseCopy.
func (q *tickQueue) snapshot() tickQueue {
	if q.size() == 0 {
		return tickQueue{}
	}
	s := tickQueue{clock: q.clock, base: q.base, origin: q.origin}
	if len(q.ticks) >= pooledTicks {
		if p, ok := tickCopies.Get().(*tickQueue); ok {
			s.ticks, s.data = p.ticks, p.data
		}
	}
	s.ticks, s.data = append(s.ticks, q.ticks...), append(s.data, q.data...)
	if b := q.backlog; b != nil {
		// Pages never change.
		s.backlog = &tickBacklog{open: slices.Clone(b.open), pages: slices.Clone(b.pages), shift: b.shift, paged: b.paged}
	}
	return s
}

// save returns the queue as the world library stores it, in heap order and without cancelled
// ticks, as BDS saves it. Like BDS's, it does not keep the priorities. The backlog, which does,
// is its last entry.
func (q *tickQueue) save() []chunk.ScheduledBlockUpdate {
	if q.size() == 0 {
		return nil
	}
	out := make([]chunk.ScheduledBlockUpdate, 0, len(q.ticks)+1)
	for _, t := range q.ticks {
		if d := &q.data[t.slot()]; !d.dead {
			out = append(out, chunk.ScheduledBlockUpdate{Pos: q.posOf(d), Block: d.block, Tick: q.timeOf(t)})
		}
	}
	if q.backlog != nil {
		out = append(out, chunk.ScheduledBlockUpdate{Backlog: q.saveBacklog()})
	}
	return out
}

// posOf is the block d's ticks are for.
func (q *tickQueue) posOf(d *tickData) cube.Pos {
	return cube.Pos{q.origin[0] + int(d.at&15), int(int32(d.at) >> 8), q.origin[1] + int(d.at>>4&15)} //nolint:gosec // y is the top 24 bits, signed
}

// push asks for a tick of block, of type typ, at pos at time.
func (q *tickQueue) push(pos cube.Pos, block, typ uint32, time int64, priority int32) {
	if s := q.slotFor(pos, block, typ); s != noSlot {
		q.add(s, time, priority)
	}
}

// add adds a tick of slot s, to the heap unless it belongs in the backlog.
func (q *tickQueue) add(s int32, time int64, priority int32) {
	t := q.count(s, time, priority)
	if (q.backlog != nil || len(q.ticks) >= maxHeapTicks) && q.behind(t) {
		return
	}
	q.put(t)
}

// count returns a new tick of slot s, counted there.
func (q *tickQueue) count(s int32, time int64, priority int32) heapTick {
	off := q.offset(time)
	d := &q.data[s]
	if d.n == 0 || off > d.late {
		d.late = off
	}
	d.n++
	return q.pack(s, off, priority)
}

// pack returns a tick of slot s at off, counted from the queue's base.
func (*tickQueue) pack(s int32, off uint32, priority int32) heapTick {
	p := min(max(priority, -priorityBias), priorityBias-1) + priorityBias
	return heapTick(off)<<timeShift | heapTick(p)<<slotBits | heapTick(s) //nolint:gosec // none is negative
}

// put adds t to the heap.
func (q *tickQueue) put(t heapTick) {
	q.ticks = append(q.ticks, t)
	up(q.ticks)
}

// first returns the first slot of key k, if one is in use.
func (q *tickQueue) first(k tickKey) (int32, bool) {
	s, ok := q.index[k]
	if !ok || int(s) >= len(q.data) {
		return 0, false
	}
	d := &q.data[s]
	return s, d.key() == k && !d.dead && d.used()
}

// slotFor returns the slot of ticks at pos for block, a new one if there is none.
func (q *tickQueue) slotFor(pos cube.Pos, block, typ uint32) int32 {
	k := keyOf(pos, typ)
	head, chained := q.first(k)
	if chained {
		for s := head; s != noSlot; s = q.data[s].next {
			if q.data[s].block == block {
				return s
			}
		}
	}
	d := tickData{at: packPos(pos), block: block, typ: typ, next: noSlot}
	if chained {
		// The new slot goes second: index keeps naming the first.
		h := &q.data[head]
		d.next, d.chained = h.next, true
		h.chained = true
	}
	var s int32
	if n := len(q.free); n > 0 {
		s = q.free[n-1]
		q.free = q.free[:n-1]
		q.data[s] = d
	} else {
		if len(q.data) == maxSlots {
			// 16 million different states waiting in one chunk: no block asks for that.
			return noSlot
		}
		s = int32(len(q.data)) //nolint:gosec // at most maxSlots
		q.data = append(q.data, d)
	}
	q.origin = [2]int{pos[0] &^ 15, pos[2] &^ 15}
	if chained {
		q.data[head].next = s
		return s
	}
	if q.index == nil {
		q.index = make(map[tickKey]int32)
	} else if len(q.index) >= 2*(len(q.data)-len(q.free))+staleTicks {
		q.reindex()
	}
	q.index[k] = s
	return s
}

// reindex rebuilds index from the slots in use.
func (q *tickQueue) reindex() {
	clear(q.index)
	for i := range q.data {
		d := &q.data[i]
		if !d.used() || d.dead {
			continue
		}
		d.next, d.chained = noSlot, false
		s := int32(i) //nolint:gosec // at most maxSlots
		if head, ok := q.index[d.key()]; ok {
			h := &q.data[head]
			d.next, d.chained, h.chained = h.next, true, true
			h.next = s
			continue
		}
		q.index[d.key()] = s
	}
}

// letGo frees slot s if none of its ticks is left.
func (q *tickQueue) letGo(s int32) {
	d := &q.data[s]
	if d.used() {
		return
	}
	if d.dead {
		q.deadSlots--
	} else if d.chained {
		q.unlink(s)
	}
	q.free = append(q.free, s)
	if len(q.free) < len(q.data) {
		return
	}
	// The last tick is gone.
	if len(q.data) > keptTicks || cap(q.ticks) > shrinkTicks {
		q.ticks, q.index, q.data, q.free = nil, nil, nil, nil
		return
	}
	q.data, q.free = q.data[:0], q.free[:0]
}

// unlink takes slot s out of its key's chain.
func (q *tickQueue) unlink(s int32) {
	d := &q.data[s]
	k := d.key()
	head := q.index[k]
	if head == s {
		if d.next != noSlot {
			q.index[k] = d.next
		}
		return
	}
	for i := head; i != noSlot; i = q.data[i].next {
		if q.data[i].next == s {
			q.data[i].next = d.next
			return
		}
	}
}

// cancel cancels every tick waiting at pos for blocks of type typ. Ticks being run are no
// longer waiting. False if there was none.
func (q *tickQueue) cancel(pos cube.Pos, typ uint32) bool {
	k := keyOf(pos, typ)
	s, ok := q.first(k)
	found := false
	for ok && s != noSlot {
		d := &q.data[s]
		next := d.next
		if d.n > 0 {
			if d.chained {
				q.unlink(s)
				d.next, d.chained = noSlot, false
			}
			d.dead = true
			q.deadSlots++
			found = true
		}
		s = next
	}
	if q.deadSlots >= max(foldTicks, q.foldAt) && q.deadSlots >= len(q.ticks)/8 {
		q.foldDead()
		// Slots with ticks in the backlog's pages stay: do not look again for every tick.
		q.foldAt = 2 * q.deadSlots
	}
	return found
}

// foldDead gives all cancelled ticks one slot: a machine cancelling a far tick over and over
// must not fill the queue with slots. Their places in the heap stay.
func (q *tickQueue) foldDead() {
	into := noSlot
	for i, t := range q.ticks {
		s := t.slot()
		d := &q.data[s]
		if !d.dead || s == into || d.held != 0 {
			continue
		}
		if into == noSlot {
			into = s
			continue
		}
		q.ticks[i] = t&^(maxSlots-1) | heapTick(into) //nolint:gosec // a slot is not negative
		q.data[into].n++
		d.n--
		q.letGo(s)
	}
	if q.backlog == nil {
		return
	}
	q.dropCancelled()
	if q.deadSlots >= foldPagedTicks {
		q.dropPaged()
	}
	if q.backlog != nil {
		q.findMin()
	}
}

// due prepares ticks due by now to run: it takes at most limit out of the heap and appends
// them to dst in the order they run. Each must be given to putBack or drop. As in BDS, a tick
// counts towards the limit even if it will do nothing, but a cancelled one does not; and the
// ticks taken go through a second heap, which is what orders those alike in time and priority.
func (q *tickQueue) due(dst []scheduledTick, now int64, limit int) []scheduledTick {
	var run [maxQueuedTicks]heapTick
	limit = min(limit, len(run))
	n := 0
	for n < limit {
		if q.backlog != nil {
			q.refill(now)
		}
		if len(q.ticks) == 0 {
			break
		}
		t := q.ticks[0]
		d := &q.data[t.slot()]
		if d.dead {
			q.popTop()
			d.n--
			q.letGo(t.slot())
			continue
		}
		if q.timeOf(t) > now {
			break
		}
		q.popTop()
		d.n--
		d.held++
		// They come in order, so adding each to the second heap never moves one.
		run[n] = t
		n++
	}
	for h := run[:n]; len(h) > 0; {
		t := h[0]
		h = popHeap(h)
		d := &q.data[t.slot()]
		dst = append(dst, scheduledTick{pos: q.posOf(d), block: d.block, typ: d.typ, priority: t.priority(), slot: t.slot()})
	}
	return dst
}

// putBack puts tick t, taken by due, back to wait until the queue's clock.
func (q *tickQueue) putBack(t scheduledTick) {
	d := &q.data[t.slot]
	d.held--
	if !d.dead {
		q.add(t.slot, q.clock, t.priority)
		return
	}
	// The ticks waiting beside it were cancelled since; it was not waiting, so it was not.
	q.letGo(t.slot)
	q.push(t.pos, t.block, t.typ, q.clock, t.priority)
}

// drop lets go of tick t, taken by due.
func (q *tickQueue) drop(t scheduledTick) {
	q.data[t.slot].held--
	q.letGo(t.slot)
}

// popTop takes the first tick out of the heap.
func (q *tickQueue) popTop() {
	q.ticks = popHeap(q.ticks)
	if n := len(q.ticks); cap(q.ticks) > shrinkTicks && n < cap(q.ticks)/4 {
		q.ticks = append(make([]heapTick, 0, 2*n), q.ticks...)
	}
}

// up moves the last tick of h, just added, towards the root past every tick it runs before.
func up(h []heapTick) {
	i := len(h) - 1
	t := h[i]
	for i > 0 {
		parent := (i - 1) / 2
		if !t.before(h[parent]) {
			break
		}
		h[i] = h[parent]
		i = parent
	}
	h[i] = t
}

// popHeap takes the first tick out of heap h. The hole it leaves goes down to a leaf along the
// earlier children, the first of two alike; the last tick fills it and moves up. Another way of
// popping would be right too, but would order ticks alike in time and priority differently from
// BDS.
func popHeap(h []heapTick) []heapTick {
	n := len(h) - 1
	t := h[n]
	h = h[:n]
	i := 0
	for c := 1; c < n; c = 2*i + 1 {
		if r := c + 1; r < n && h[r].before(h[c]) {
			c = r
		}
		h[i] = h[c]
		i = c
	}
	if i < n {
		h[i] = t
		up(h[:i+1])
	}
	return h
}

// waits reports whether a tick waits at pos for blocks of type typ.
func (q *tickQueue) waits(pos cube.Pos, typ uint32) bool {
	s, ok := q.first(keyOf(pos, typ))
	for ok && s != noSlot {
		if q.data[s].n > 0 {
			return true
		}
		s = q.data[s].next
	}
	return false
}

// waitsAt reports whether a tick waits at pos for blocks of type typ, due at time.
func (q *tickQueue) waitsAt(pos cube.Pos, typ uint32, time int64) bool {
	s, ok := q.first(keyOf(pos, typ))
	for ; ok && s != noSlot; s = q.data[s].next {
		d := &q.data[s]
		// The usual question is about a time no earlier than any asked for before.
		late := q.base + int64(d.late)
		if d.n == 0 || time > late {
			continue
		}
		if time == late {
			return true
		}
		for _, t := range q.ticks {
			if t.slot() == s && q.timeOf(t) == time {
				return true
			}
		}
		if q.backlog != nil && q.waitsBehind(s, time) {
			return true
		}
	}
	return false
}

// earliest is when the first tick waiting at pos for blocks of type typ is due.
func (q *tickQueue) earliest(pos cube.Pos, typ uint32) (int64, bool) {
	s, ok := q.first(keyOf(pos, typ))
	best, found := int64(0), false
	for ; ok && s != noSlot; s = q.data[s].next {
		d := &q.data[s]
		if d.n == 0 {
			continue
		}
		time := q.base + int64(d.late)
		if d.n > 1 {
			for _, t := range q.ticks {
				if t.slot() == s {
					time = min(time, q.timeOf(t))
				}
			}
			if q.backlog != nil {
				q.eachBehind(func() int64 { return time }, func(of int32, at int64) {
					if of == s {
						time = min(time, at)
					}
				})
			}
		}
		if !found || time < best {
			best, found = time, true
		}
	}
	return best, found
}

// each calls fn for every block with ticks waiting, with its state and when the first is due.
func (q *tickQueue) each(fn func(pos cube.Pos, block uint32, time int64)) {
	if q.size() == 0 {
		return
	}
	first := make([]uint32, len(q.data))
	for i := range first {
		first[i] = math.MaxUint32
	}
	for _, t := range q.ticks {
		first[t.slot()] = min(first[t.slot()], uint32(t>>timeShift)) //nolint:gosec // 32 bits
	}
	if q.backlog != nil {
		q.eachBehind(func() int64 {
			late := uint32(0)
			for i := range q.data {
				if d := &q.data[i]; d.n > 0 && !d.dead {
					late = max(late, first[i])
				}
			}
			return q.base + int64(late)
		}, func(s int32, time int64) {
			first[s] = min(first[s], q.offset(time))
		})
	}
	for i := range q.data {
		if d := &q.data[i]; d.n > 0 && !d.dead {
			fn(q.posOf(d), d.block, q.base+int64(first[i]))
		}
	}
}

// has reports whether a tick for block's type is waiting at pos.
func (q *tickQueue) has(r *Region, pos cube.Pos, block uint32) bool {
	return q.waits(pos, r.blockType(block))
}
