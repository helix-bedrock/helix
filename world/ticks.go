package world

import (
	"cmp"
	"math"
	"slices"
	"sync"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Block ticks, as BDS 1.26.60 runs them (API_DESIGN.md, "Regions and
// ticking"). Every chunk a player's simulation zone or a ticking ticket
// holds ticks once per tick: random ticks first, then its two tick queues. The queues are
// BDS's: the pending ticks, on the world's tick clock, and the random
// ticking queue, whose clock advances by the random tick speed each tick.
// Both are saved with the chunk in BDS's format.

// BlockTicker gives blocks their tick behaviour. Its methods run on the
// region's tick and must not block. A nil BlockTicker ticks nothing.
type BlockTicker interface {
	// RandomTicks reports whether block takes random ticks on layer (0, or
	// 1 for the extra layer, such as water in a waterlogged block). It is
	// asked for every random tick, so it must be cheap.
	RandomTicks(block uint32, layer uint8) bool
	// RandomTick runs a random tick of block at pos on layer.
	RandomTick(r *Region, pos cube.Pos, block uint32, layer uint8)
	// QueuedTick runs a tick scheduled with ScheduleTick or
	// ScheduleRandomTick, for block at pos.
	QueuedTick(r *Region, pos cube.Pos, block uint32)
	// Placed runs when SetBlock put block at pos on layer in place of
	// another state, as BDS's onPlace.
	Placed(r *Region, pos cube.Pos, block uint32, layer uint8)
	// NeighbourChanged runs for block at pos on layer when UpdateNeighbours
	// is called for its neighbour from, as BDS's neighborChanged.
	NeighbourChanged(r *Region, pos, from cube.Pos, block uint32, layer uint8)
}

// RegionTicker is a BlockTicker that also works per region and per chunk, for
// systems such as circuits that span blocks. Runs: owner of the region.
type RegionTicker interface {
	// AfterEntities runs once per region tick, after its chunks and then its entities
	// ticked: where BDS evaluates redstone.
	AfterEntities(r *Region)
	// ChunkTicked runs after a chunk's block ticks.
	ChunkTicked(r *Region, pos mcdb.ChunkPos)
	// ChunkArrived runs when a chunk has loaded into the region.
	ChunkArrived(r *Region, pos mcdb.ChunkPos)
	// RegionsMerged runs when dst took over everything src held. Neither is
	// ticking and src ends after this.
	RegionsMerged(dst, src *Region)
	// RegionSplit runs when n took the chunks in says from r. Neither is ticking.
	RegionSplit(r, n *Region, in func(pos mcdb.ChunkPos) bool)
}

// ChunkSpawner is the natural mob spawner's part of a chunk's tick. Runs: owner of the region.
type ChunkSpawner interface {
	// SpawnTick runs on the chunk at pos once per world tick, after its block ticks.
	SpawnTick(r *Region, pos mcdb.ChunkPos)
	// PopulationSpawn runs once on a newly generated chunk, on its first tick: the herd
	// BDS's post-process spawn gives it.
	PopulationSpawn(r *Region, pos mcdb.ChunkPos)
}

// WeatherTicker is weather's part of a chunk's tick (BDS's LevelChunk tick before its random
// ticks: lightning, then freezing and snow, randomtickspeed times). Runs: owner of the region.
type WeatherTicker interface {
	// ChunkWeather runs on the chunk at pos once per world tick, before its random ticks,
	// with the dimension's random tick speed.
	ChunkWeather(r *Region, pos mcdb.ChunkPos, speed int32)
}

const (
	// maxQueuedTicks is how many due ticks one queue takes per tick, also counting those
	// whose block is gone; the rest wait for the next.
	maxQueuedTicks = 100
	// tickNeighbourhood is how far around a queued tick, in blocks, every
	// chunk must be loaded for it to run. Otherwise it waits a tick.
	tickNeighbourhood = 8
	// randomTicksPerSubChunk is BDS's random ticks per sub chunk up to the
	// highest one holding a block, at random tick speed 1.
	randomTicksPerSubChunk = 2.5
	// randomTickSeed is the start of BDS's random tick position generator,
	// x = 3x + 1013904223.
	randomTickSeed = 0x283AE83
	// DefaultRandomTickSpeed is BDS's randomtickspeed game rule default.
	DefaultRandomTickSpeed = 1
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
// empty. The queue must not be used after: its chunk is unloading.
func (q *tickQueue) release() {
	if n := cap(q.ticks); n < pooledTicks || n > maxPooledTicks || q.index == nil {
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

// snapshot returns a copy of the queue that only save may be called on, by a worker while the
// queue goes on.
func (q *tickQueue) snapshot() tickQueue {
	if q.size() == 0 {
		return tickQueue{}
	}
	s := tickQueue{clock: q.clock, base: q.base, origin: q.origin, ticks: slices.Clone(q.ticks), data: slices.Clone(q.data)}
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

// blockType returns the type of block, the second half of a tick's key.
func (r *Region) blockType(block uint32) uint32 {
	typ, _ := r.d.conf.Blocks.Type(block)
	return typ
}

// chunkTicks is a chunk's two tick queues on their way from the worker that builds them to the
// region that takes the chunk.
type chunkTicks struct{ pending, random tickQueue }

// buildTicks returns the tick queues of the chunk at pos from its column, leaving out ticks
// outside the chunk. Runs: a worker, as a backlog takes longer than a tick has.
func (d *Dimension) buildTicks(pos mcdb.ChunkPos, col *chunk.Column) *chunkTicks {
	typeOf := func(block uint32) uint32 {
		typ, _ := d.conf.Blocks.Type(block)
		return typ
	}
	inside := func(p cube.Pos) bool {
		return p[0]>>4 == int(pos[0]) && p[2]>>4 == int(pos[1]) && p[1] >= d.r[0] && p[1] <= d.r[1]
	}
	t := &chunkTicks{}
	t.pending.load(col.ScheduledBlocks, col.Tick, typeOf, inside)
	t.random.load(col.RandomTicks, col.RandomTick, typeOf, inside)
	return t
}

// ScheduleTick asks for a queued tick of block at pos in delay ticks, as
// BDS's ticking queue: ticks due at the same time run lowest priority
// first. A negative delay runs the tick at once when the chunks around pos
// are loaded. False if the chunk at pos is not loaded here. Runs: owner.
func (r *Region) ScheduleTick(pos cube.Pos, block uint32, delay, priority int32) bool {
	return r.schedule(pos, block, delay, priority, false)
}

// ScheduleRandomTick is ScheduleTick on BDS's random ticking queue, whose
// clock advances by the random tick speed each tick. Runs: owner.
func (r *Region) ScheduleRandomTick(pos cube.Pos, block uint32, delay, priority int32) bool {
	return r.schedule(pos, block, delay, priority, true)
}

// HasScheduledTick reports whether a queued tick for block's type is
// waiting at pos, on either queue. Runs: owner.
func (r *Region) HasScheduledTick(pos cube.Pos, block uint32) bool {
	c, ok := r.chunkAt(pos)
	return ok && (c.ticks.has(r, pos, block) || c.randomTicks.has(r, pos, block))
}

// AppendTickDelays appends to dst how many ticks from now each tick waiting at pos on the
// ticking queue runs, for the blocks on both layers there, as a saved structure keeps them.
// Runs: owner.
func (r *Region) AppendTickDelays(dst []int32, pos cube.Pos) []int32 {
	c, ok := r.chunkAt(pos)
	if !ok {
		return dst
	}
	for layer := range uint8(2) {
		b, ok := r.Block(pos, layer)
		if !ok || (layer == 1 && b == r.d.conf.Blocks.Air()) {
			continue
		}
		if at, ok := c.ticks.earliest(pos, r.blockType(b)); ok {
			dst = append(dst, int32(max(at-c.ticks.clock, 0))) //nolint:gosec // a tick delay fits int32
		}
	}
	return dst
}

// CurrentTick returns the world's tick as this region has it: the last tick this region
// simulated, or simulates now. It goes up by one with each region tick, and may be a few off
// the world's (Dimension.CurrentTick). Runs: anywhere.
func (r *Region) CurrentTick() int64 { return r.d.sched.TickOf(&r.gate) }

// Simulating reports whether the region's current tick simulates the world: false while the
// world's ticks are frozen (Scheduler.Freeze), when only its players are served. Runs: owner.
func (r *Region) Simulating() bool { return r.simulating }

// CancelTick removes every tick for block's type waiting at pos on the ticking
// queue, as a lamp that gets power again does. Runs: owner.
func (r *Region) CancelTick(pos cube.Pos, block uint32) {
	c, ok := r.chunkAt(pos)
	if !ok {
		return
	}
	if c.ticks.cancel(pos, r.blockType(block)) {
		c.ticksDirty = true
	}
}

// ScheduledTickAt reports whether a tick for block's type is waiting at pos
// on the ticking queue, due in exactly delay ticks. Runs: owner.
func (r *Region) ScheduledTickAt(pos cube.Pos, block uint32, delay int32) bool {
	c, ok := r.chunkAt(pos)
	if !ok {
		return false
	}
	return c.ticks.waitsAt(pos, r.blockType(block), c.ticks.clock+int64(delay))
}

func (r *Region) schedule(pos cube.Pos, block uint32, delay, priority int32, random bool) bool {
	c, ok := r.chunkAt(pos)
	if !ok {
		return false
	}
	if delay < 0 && r.neighboursLoaded(pos, tickNeighbourhood) {
		r.queuedTick(pos, block)
		return true
	}
	q := &c.ticks
	if random {
		q = &c.randomTicks
	}
	q.push(pos, block, r.blockType(block), q.clock+int64(delay), priority)
	c.ticksDirty = true
	if q.backlog != nil && !q.warned {
		q.warned = true
		r.warnBacklog(c, q)
	}
	return true
}

// neighboursLoaded reports whether every chunk within n blocks of pos, in X
// and Z, is loaded here.
func (r *Region) neighboursLoaded(pos cube.Pos, n int) bool {
	for x := (pos[0] - n) >> 4; x <= (pos[0]+n)>>4; x++ {
		for z := (pos[2] - n) >> 4; z <= (pos[2]+n)>>4; z++ {
			if _, ok := r.chunks[mcdb.ChunkPos{int32(x), int32(z)}]; !ok { //nolint:gosec // chunk coordinates fit int32
				return false
			}
		}
	}
	return true
}

// loadedAround returns which of the 3 by 3 chunks centred on pos are loaded here, bit
// (dz+1)*3 + dx+1 for the chunk dx, dz away. A queued tick's neighbourhood never reaches
// further than its own chunk's neighbours (tickNeighbourhood is below 16).
func (r *Region) loadedAround(pos mcdb.ChunkPos) uint16 {
	var m uint16
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			if _, ok := r.chunks[mcdb.ChunkPos{pos[0] + dx, pos[1] + dz}]; ok {
				m |= 1 << ((dz+1)*3 + dx + 1)
			}
		}
	}
	return m
}

// tickNeighboursLoaded is neighboursLoaded(pos, tickNeighbourhood) for a tick at pos in
// chunk c, from loadedAround(c). A tick outside c's neighbours (never queued in c) waits.
func tickNeighboursLoaded(around uint16, c mcdb.ChunkPos, pos cube.Pos) bool {
	x0, x1 := (pos[0]-tickNeighbourhood)>>4-int(c[0]), (pos[0]+tickNeighbourhood)>>4-int(c[0])
	z0, z1 := (pos[2]-tickNeighbourhood)>>4-int(c[1]), (pos[2]+tickNeighbourhood)>>4-int(c[1])
	for dz := z0; dz <= z1; dz++ {
		for dx := x0; dx <= x1; dx++ {
			if dx < -1 || dx > 1 || dz < -1 || dz > 1 || around&(1<<((dz+1)*3+dx+1)) == 0 {
				return false
			}
		}
	}
	return true
}

// queuedTick runs a due tick if its block is still there: on layer 0 the
// block now there gets the tick, on layer 1 the block the tick was
// scheduled for, as BDS does. Both layers are read first.
func (r *Region) queuedTick(pos cube.Pos, block uint32) {
	ticker, blocks := r.d.conf.Ticker, r.d.conf.Blocks
	if ticker == nil {
		return
	}
	typ, _ := blocks.Type(block)
	b0, _ := r.Block(pos, 0)
	b1, _ := r.Block(pos, 1)
	air := blocks.Air()
	if t, _ := blocks.Type(b0); t == typ && b0 != air {
		ticker.QueuedTick(r, pos, b0)
	}
	if t, _ := blocks.Type(b1); t == typ && b1 != air {
		ticker.QueuedTick(r, pos, block)
	}
}

// advance starts the region tick's simulation: it takes the region's next world tick. When that
// is not the one after its last, because the region fell far behind the world or the clock was
// set, the ticks waiting in its chunks move along with it, as time the region did not simulate:
// BDS under load runs them later, not many at once.
func (r *Region) advance() {
	last := r.simTick
	r.simTick, r.simulating = r.d.sched.Advance(&r.gate)
	if r.simulating {
		last++
	}
	r.shiftTicks(r.simTick - last)
}

// shiftTicks moves the ticks waiting on the ticking queues of r's chunks by n ticks. The random
// ticking queues have a clock of their own. Runs: owner, or under d.mu with r not ticking.
func (r *Region) shiftTicks(n int64) {
	if n == 0 {
		return
	}
	for _, c := range r.chunks {
		c.ticks.shift(n)
	}
}

// runQueue runs the ticks of q due at now, at most maxQueuedTicks, in
// order. A tick whose neighbourhood is not loaded is put back for the next
// tick.
func (r *Region) runQueue(c *Chunk, q *tickQueue, now int64) {
	if q.clock == now {
		return
	}
	q.clock = now
	r.due = q.due(r.due[:0], now, maxQueuedTicks)
	if len(r.due) == 0 {
		return
	}
	c.ticksDirty = true
	around := r.loadedAround(c.pos)
	for _, t := range r.due {
		if !tickNeighboursLoaded(around, c.pos, t.pos) {
			q.putBack(t)
			continue
		}
		q.drop(t)
		r.queuedTick(t.pos, t.block)
	}
}

// tickBlocks ticks every chunk in a player's simulation zone or held by a
// ticking ticket once, in the order of the players and their zones, then
// of the tickets.
func (r *Region) tickBlocks() {
	now := r.simTick
	pass := int64(r.ticks) //nolint:gosec // a tick count
	speed := r.d.randomTickSpeed.Load()
	if now%zoneShuffleTicks == 0 {
		for _, v := range r.viewers {
			r.shuffleZone(v)
		}
	}
	r.planRandomTicks(pass, speed)
	defer clear(r.plans)
	for _, v := range r.viewers {
		if v.lastRadius < 0 {
			continue
		}
		for _, pos := range v.scratch {
			r.tickChunk(pos, now, pass, speed)
		}
	}
	for _, h := range r.tickets {
		if !h.t.ticking {
			continue
		}
		for _, pos := range h.chunks {
			r.tickChunk(pos, now, pass, speed)
		}
	}
}

// zoneShuffleTicks is how often the order the chunks round a player tick in is drawn anew.
const zoneShuffleTicks = 20

// shuffleZone draws a new order for v's simulation zone to tick in. BDS does so every second:
// measured on BDS 1.26.70, which of two chunks near a player ticks first is even odds and stays
// so for a second at most, while the chunks of a ticking area keep their order. It matters to
// what acts across a chunk border in one tick, as two projectiles that meet there.
func (r *Region) shuffleZone(v *Viewer) {
	for i := len(v.scratch) - 1; i > 0; i-- {
		j := int(r.shuffleDraw() % uint32(i+1)) //nolint:gosec // i+1 is a small count
		v.scratch[i], v.scratch[j] = v.scratch[j], v.scratch[i]
	}
}

// neverTicked is a chunk's tickedAt before its first tick, far enough below any pass that
// rebasing it between regions cannot make it look recent.
const neverTicked = math.MinInt64 / 2

// tickChunk gives the chunk at pos its block ticks, once per region pass. now is the world
// tick the queues run by.
func (r *Region) tickChunk(pos mcdb.ChunkPos, now, pass int64, speed int32) {
	c, ok := r.chunks[pos]
	if !ok || c.tickedAt == pass || !r.mobsReady(c) {
		return
	}
	if c.tickedAt < neverTicked/2 {
		r.d.ticked.add(pos)
	}
	c.tickedAt = pass
	r.source.c = c
	defer r.acted()
	r.chunkTurn.Add(1)
	if c.col.Finalisation == chunk.FinalisationNeedsPopulation {
		// BDS's LevelChunk tick: a chunk that needs population gets the spawner's
		// post-process spawn before anything else ticks, then counts as done.
		c.col.Finalisation = chunk.FinalisationDone
		c.dirty = true
		if sp := r.d.conf.Spawner; sp != nil {
			sp.PopulationSpawn(r, pos)
			if c, ok = r.chunks[pos]; !ok {
				return
			}
		}
	}
	if c.settle != nil {
		r.settleEdges(c)
	}
	if w := r.d.conf.Weather; w != nil {
		w.ChunkWeather(r, pos, speed)
		if c, ok = r.chunks[pos]; !ok {
			return
		}
	}
	if !r.runPlannedTicks(c, pass, speed) {
		r.randomTicks(c, speed)
	}
	r.runQueue(c, &c.ticks, now)
	r.runQueue(c, &c.randomTicks, c.randomTicks.clock+int64(speed))
	r.takeAdds(pos, false)
	r.markActors(pos)
	r.tickBlockEntities(c)
	if rt, ok := r.d.conf.Ticker.(RegionTicker); ok {
		rt.ChunkTicked(r, pos)
	}
	if sp := r.d.conf.Spawner; sp != nil {
		if _, ok := r.chunks[pos]; ok {
			sp.SpawnTick(r, pos)
		}
	}
}

// ChunkTicked reports whether the chunk at pos ticked in this region's current or previous
// tick (BDS's ticking chunk: anything that runs before the block ticks of this tick sees the
// last tick's), and loaded false if the region does not hold it. It counts the region's own
// ticks, so a late tick never makes chunks look unticked. Runs: owner, or a parallel think.
func (r *Region) ChunkTicked(pos mcdb.ChunkPos) (recent, loaded bool) {
	c, ok := r.chunks[pos]
	if !ok {
		return false, false
	}
	return c.tickedAt >= int64(r.ticks)-1, true //nolint:gosec // a tick count
}

// randomTicks gives random blocks of c a random tick: speed times 2.5 per
// sub chunk up to the highest one holding a block, at positions from BDS's
// generator.
func (r *Region) randomTicks(c *Chunk, speed int32) {
	ticker := r.d.conf.Ticker
	if ticker == nil || speed <= 0 {
		return
	}
	subs := c.col.Chunk.Sub()
	top := r.topSub(c)
	if top < 0 {
		return
	}
	n := int32(float32(top+1)*randomTicksPerSubChunk) * speed
	height := uint16(16 * (top + 1)) //nolint:gosec // at most a few hundred
	baseX, baseZ := int(c.pos[0])<<4, int(c.pos[1])<<4
	for ; n > 0; n-- {
		r.lcg = 3*r.lcg + 1013904223
		x, z := uint8(r.lcg>>2)&15, uint8(r.lcg>>10)&15
		y := uint16(r.lcg>>18) % height
		sub := subs[y>>4]
		if sub == nil {
			continue
		}
		pos := cube.Pos{baseX + int(x), r.d.r[0] + int(y), baseZ + int(z)}
		layers := sub.Layers()
		if len(layers) > 0 {
			if b := layers[0].At(x, uint8(y&15), z); ticker.RandomTicks(b, 0) {
				ticker.RandomTick(r, pos, b, 0)
			}
		}
		if len(layers) > 1 {
			if b := layers[1].At(x, uint8(y&15), z); ticker.RandomTicks(b, 1) {
				ticker.RandomTick(r, pos, b, 1)
			}
		}
	}
}

// EachChunk calls fn for each chunk the region holds, in a repeatable order.
// Runs: owner.
func (r *Region) EachChunk(fn func(pos mcdb.ChunkPos)) {
	list := make([]mcdb.ChunkPos, 0, len(r.chunks))
	for pos := range r.chunks {
		list = append(list, pos)
	}
	slices.SortFunc(list, func(a, b mcdb.ChunkPos) int {
		if c := cmp.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return cmp.Compare(a[1], b[1])
	})
	for _, pos := range list {
		fn(pos)
	}
}

// FindBlocks calls fn for each block of the chunk at pos on layer 0 that want
// accepts. want is asked once per palette entry, so a chunk without any is cheap.
// fn may change blocks. Runs: owner.
func (r *Region) FindBlocks(pos mcdb.ChunkPos, want func(block uint32) bool, fn func(p cube.Pos, block uint32)) {
	c, ok := r.chunks[pos]
	if !ok {
		return
	}
	type found struct {
		p     cube.Pos
		block uint32
	}
	var hits []found
	baseX, baseZ := int(pos[0])<<4, int(pos[1])<<4
	for i, sub := range c.col.Chunk.Sub() {
		if sub == nil || len(sub.Layers()) == 0 {
			continue
		}
		layer := sub.Layers()[0]
		palette := layer.Palette()
		any := false
		for j := range palette.Len() {
			if want(palette.Value(uint16(j))) { //nolint:gosec // palettes are small
				any = true
				break
			}
		}
		if !any {
			continue
		}
		for x := range byte(16) {
			for z := range byte(16) {
				for y := range byte(16) {
					if b := layer.At(x, y, z); want(b) {
						hits = append(hits, found{cube.Pos{baseX + int(x), r.d.r[0] + i<<4 + int(y), baseZ + int(z)}, b})
					}
				}
			}
		}
	}
	for _, h := range hits {
		fn(h.p, h.block)
	}
}

// subEmpty reports whether every layer of sub is all air.
func subEmpty(sub *chunk.SubChunk, air uint32) bool {
	if sub == nil {
		return true
	}
	for _, l := range sub.Layers() {
		if p := l.Palette(); p.Len() != 1 || p.Value(0) != air {
			return false
		}
	}
	return true
}

// ColumnTop walks the column x, z down from the top of its highest sub chunk holding a block
// and returns the Y above the first cell for which stop, given the cell's two layers, is true;
// the bottom of the world if none is. BDS's rain height map is found this way. false if the
// chunk is not loaded in this region. Runs: owner.
func (r *Region) ColumnTop(x, z int, stop func(layer0, layer1 uint32) bool) (int, bool) {
	c, ok := r.chunks[mcdb.ChunkPos{int32(x >> 4), int32(z >> 4)}] //nolint:gosec // block X and Z fit int32 chunks
	if !ok {
		return 0, false
	}
	air := r.d.conf.Blocks.Air()
	subs := c.col.Chunk.Sub()
	bx, bz := byte(x&15), byte(z&15) //nolint:gosec // 0 to 15
	// The sub chunks above the highest one holding a block are all empty: start there when
	// it is known (only read here, as this may run in a Parallel phase).
	from := len(subs) - 1
	if top, ok := c.knownTop(); ok {
		from = top
	}
	for i := from; i >= 0; i-- {
		if subEmpty(subs[i], air) {
			continue
		}
		layers := subs[i].Layers()
		for y := 15; y >= 0; y-- {
			b0, b1 := layers[0].At(bx, byte(y), bz), air //nolint:gosec // 0 to 15
			if len(layers) > 1 {
				b1 = layers[1].At(bx, byte(y), bz) //nolint:gosec // 0 to 15
			}
			if stop(b0, b1) {
				return i<<4 + y + 1 + r.d.r[0], true
			}
		}
	}
	return r.d.r[0], true
}

// FindBlocksIn calls fn for each block on layer 0 with lo <= pos <= hi, in the chunks this
// region holds, that want accepts. want is asked once per palette entry of each sub-chunk
// the box touches, so sub-chunks holding none of the blocks are skipped without reading
// them; nothing outside the box is read. fn must not change blocks. Runs: owner.
func (r *Region) FindBlocksIn(lo, hi cube.Pos, want func(block uint32) bool, fn func(p cube.Pos, block uint32)) {
	if !r.ticking.Load() {
		return
	}
	lo[1], hi[1] = max(lo[1], r.d.r[0]), min(hi[1], r.d.r[1])
	for cx := lo[0] >> 4; cx <= hi[0]>>4; cx++ {
		for cz := lo[2] >> 4; cz <= hi[2]>>4; cz++ {
			c, ok := r.chunks[mcdb.ChunkPos{int32(cx), int32(cz)}] //nolint:gosec // block X and Z fit int32 chunks
			if !ok {
				continue
			}
			subs := c.col.Chunk.Sub()
			for si := (lo[1] - r.d.r[0]) >> 4; si <= (hi[1]-r.d.r[0])>>4 && si < len(subs); si++ {
				sub := subs[si]
				if si < 0 || sub == nil || len(sub.Layers()) == 0 {
					continue
				}
				layer := sub.Layers()[0]
				palette := layer.Palette()
				found := false
				for j := range palette.Len() {
					if want(palette.Value(uint16(j))) { //nolint:gosec // palettes are small
						found = true
						break
					}
				}
				if !found {
					continue
				}
				baseY := r.d.r[0] + si<<4
				for x := max(lo[0], cx<<4); x <= min(hi[0], cx<<4+15); x++ {
					for z := max(lo[2], cz<<4); z <= min(hi[2], cz<<4+15); z++ {
						for y := max(lo[1], baseY); y <= min(hi[1], baseY+15); y++ {
							if b := layer.At(byte(x&15), byte(y-baseY), byte(z&15)); want(b) { //nolint:gosec // masked to a sub-chunk
								fn(cube.Pos{x, y, z}, b)
							}
						}
					}
				}
			}
		}
	}
}

// EachTickIn calls fn for each block state with ticks waiting in the chunks this region holds with
// lo <= pos <= hi, on both queues (ticks and random-delay ticks), with the block it is for
// and how many ticks from now the first of them runs. fn must not change the world. Runs: owner.
func (r *Region) EachTickIn(lo, hi cube.Pos, fn func(pos cube.Pos, block uint32, left int64)) {
	if !r.ticking.Load() {
		return
	}
	for cx := lo[0] >> 4; cx <= hi[0]>>4; cx++ {
		for cz := lo[2] >> 4; cz <= hi[2]>>4; cz++ {
			c, ok := r.chunks[mcdb.ChunkPos{int32(cx), int32(cz)}] //nolint:gosec // block X and Z fit int32 chunks
			if !ok {
				continue
			}
			for _, q := range [...]*tickQueue{&c.ticks, &c.randomTicks} {
				q.each(func(p cube.Pos, block uint32, time int64) {
					if p[0] >= lo[0] && p[0] <= hi[0] && p[1] >= lo[1] && p[1] <= hi[1] && p[2] >= lo[2] && p[2] <= hi[2] {
						fn(p, block, max(time-q.clock, 0))
					}
				})
			}
		}
	}
}
