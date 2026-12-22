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
	// maxQueuedTicks is how many due ticks one queue runs per tick; the
	// rest wait for the next.
	maxQueuedTicks = 100
	// maxPendingTicks is how many more times than its next one a block position and type may
	// wait for a tick. Lava told of a change every tick asks for one tick per tick for its whole
	// 30-tick delay, so this keeps every tick BDS would run there.
	maxPendingTicks = 64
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
	// typ is the block type of block, which with pos makes the tick's key.
	typ uint32
	// priority orders ticks due at the same time: lower runs first.
	priority int32
	// held is the slot the tick had, kept by take for putBack while runQueue runs the tick,
	// or -1 when the tick was not taken out of its slot (see take).
	held int32
}

// heapTick is a tick's entry in its queue's heap: only what orders it, 24 bytes, so moving
// it through a heap of thousands of ticks touches as little memory as it can. What it is
// for is in its slot's tickData.
type heapTick struct {
	// time is the world tick it is due at.
	time int64
	// seq orders ticks with the same time and priority by when they were added.
	seq uint64
	// priority orders ticks due at the same time: lower runs first.
	priority int32
	// slot is the tick's entry in its queue's slots and data, kept while it waits.
	slot int32
}

// tickData is what a waiting tick is for, kept per slot of its queue.
type tickData struct {
	// at is the block the tick is for, in 12 bytes: a chunk of generated terrain waits on
	// thousands of ticks.
	at tickPos
	// block is the block state the tick was last asked for.
	block uint32
	// typ is the block type of block, which with pos makes the tick's key.
	typ uint32
}

// tickPos is a block position in 32-bit coordinates, which every block of a world fits.
type tickPos [3]int32

// tickPosOf packs pos.
func tickPosOf(pos cube.Pos) tickPos {
	return tickPos{int32(pos[0]), int32(pos[1]), int32(pos[2])} //nolint:gosec // block coordinates fit int32
}

// pos is the position as the rest of the world uses it.
func (p tickPos) pos() cube.Pos { return cube.Pos{int(p[0]), int(p[1]), int(p[2])} }

// before reports whether a runs before b: earlier time, then lower priority, then added first.
func (a *heapTick) before(b *heapTick) bool {
	if a.time != b.time {
		return a.time < b.time
	}
	if a.priority != b.priority {
		return a.priority < b.priority
	}
	return a.seq < b.seq
}

// tickKey is what makes two ticks the same tick: the block position and the block type,
// packed into one word (see keyOf) so the index hashes 8 bytes instead of a 32-byte
// position and type: loading a chunk of generated terrain places thousands of ticks.
type tickKey uint64

// keyOf returns the key of a tick at pos for blocks of type typ. A queue belongs to one
// chunk and only holds ticks inside it, so x and z within the chunk and y (24 bits, far
// beyond any dimension's height) tell its positions apart.
func keyOf(pos cube.Pos, typ uint32) tickKey {
	return tickKey(uint64(typ)<<32 | uint64(pos[1]&0xffffff)<<8 | uint64(pos[2]&15)<<4 | uint64(pos[0]&15)) //nolint:gosec // masked to their bits
}

// tickQueue is one of a chunk's two tick queues: a heap ordered by time,
// then priority. clock is the tick it last ran at, which new ticks are
// scheduled from.
//
// Beyond BDS, which keeps every tick asked for (lead 2026-11-14): a queue holds at most one
// heap entry per block position and type. A tick asked for while one waits at the same key is
// merged into it: the entry runs at the earliest time and keeps the other times asked for in
// its slot's pending list, and runs again at each of them in turn. Like BDS, a block asking for
// ticks at different times gets every one of them, so lava told of a change every tick also
// ticks every tick (helix#31); two asked for at the same time run once. The pending list holds
// at most maxPendingTicks times: past that, only the latest time asked for is kept. So a queue
// is never longer than its chunk has blocks times that, however fast a contraption asks for
// ticks or however many a world file lists, and no block is cut off.
type tickQueue struct {
	// clock is the world tick the queue last ran at; new ticks are scheduled from it.
	clock int64
	// ticks is the heap, earliest tick first.
	ticks []heapTick
	// index is the slot of each key's tick, and slots the heap position of the tick in each
	// slot: a tick moving in the heap writes its slot, and only adding a tick writes the map.
	// data is, per slot, what its tick is for. free lists the slots not in use.
	//
	// Taking a tick out leaves its entry in index: deleting from a map that ticks go in and
	// out of all the time fills it with deleted markers that every lookup has to step over
	// (most of the cost of taking a tick out). An entry counts only while its slot is in use
	// for the same key (see slotOf); reindex drops the stale ones once they outnumber the ticks.
	index map[tickKey]int32
	slots []int32
	data  []tickData
	free  []int32
	// pending holds, per slot, the later times its tick also waits for, sorted and distinct
	// (see later). It only reaches as far as the last slot that ever had one, so the queues of
	// generated terrain, thousands of ticks with one time each, have none. A free slot's list
	// is empty and keeps its memory for the next tick in it.
	pending [][]int64
	// seq numbers ticks in the order they were added, for heapTick.seq.
	seq uint64
	// gen counts the times slots was emptied, which ends every slot held by take: runQueue
	// lets go of a held slot only while gen is what it was when the slot was taken.
	gen uint64
}

// keptTicks is how many slots an empty queue keeps for its next ticks: a queue that grew past
// it in a burst gives its memory back once it is empty.
const keptTicks = 1024

// load fills the queue from a saved one. typeOf gives a block's type and present reports
// whether a block of that type is at pos: a tick for a block no longer there would do nothing
// when it ran, so it is left out instead of taking memory until then.
func (q *tickQueue) load(ticks []chunk.ScheduledBlockUpdate, clock int64, typeOf func(block uint32) uint32, present func(pos cube.Pos, typ uint32) bool) {
	q.clock = clock
	if q.index == nil && len(ticks) > 0 {
		if len(ticks) >= pooledTicks {
			q.reuse()
		}
		if q.index == nil {
			q.index = make(map[tickKey]int32, len(ticks))
		}
		q.ticks = slices.Grow(q.ticks, len(ticks)-len(q.ticks))
		q.slots = slices.Grow(q.slots, len(ticks)-len(q.slots))
		q.data = slices.Grow(q.data, max(0, len(ticks)-len(q.data)))
	}
	for _, t := range ticks {
		if typ := typeOf(t.Block); present(t.Pos, typ) {
			q.push(t.Pos, t.Block, typ, t.Tick, 0)
		}
	}
}

// pooledTicks is how many ticks a queue must hold for its memory to go back to tickPool when its
// chunk unloads, and how many a saved queue must list to take memory from it: generated terrain
// loads thousands of ticks per chunk, and a player walking loads and unloads chunks all the time.
const pooledTicks = 256

// tickPool holds the memory of unloaded chunks' big tick queues, as *tickQueue with no ticks.
var tickPool sync.Pool

// reuse takes an unloaded queue's memory from tickPool, if there is one. The queue is empty.
func (q *tickQueue) reuse() {
	p, ok := tickPool.Get().(*tickQueue)
	if !ok {
		return
	}
	q.ticks, q.index, q.slots, q.data, q.free, q.pending = p.ticks, p.index, p.slots, p.data, p.free, p.pending
}

// release gives the queue's memory to tickPool if it is big enough to be worth keeping, and
// leaves the queue empty. The queue must not be used after: its chunk is unloading.
func (q *tickQueue) release() {
	if cap(q.ticks) < pooledTicks || q.index == nil {
		*q = tickQueue{}
		return
	}
	for i := range q.pending {
		q.pending[i] = q.pending[i][:0]
	}
	clear(q.index)
	p := &tickQueue{ticks: q.ticks[:0], index: q.index, slots: q.slots[:0], data: q.data, free: q.free[:0], pending: q.pending}
	*q = tickQueue{}
	tickPool.Put(p)
}

// rebase moves the queue back to now if its clock is ahead of it, which happens when the world
// tick went back because the server was killed before saving it. Each tick keeps how long it had
// left: otherwise it would wait for however long was lost. Beyond BDS, and only for this.
func (q *tickQueue) rebase(now int64) {
	ahead := q.clock - now
	if ahead <= 0 {
		return
	}
	q.clock = now
	for i := range q.ticks {
		q.ticks[i].time -= ahead
		later := q.later(q.ticks[i].slot)
		for j := range later {
			later[j] -= ahead
		}
	}
}

// save returns the queue as the world library stores it, in heap order as BDS saves it. A
// merged tick is saved as each of its times, which load merges again.
func (q *tickQueue) save() []chunk.ScheduledBlockUpdate {
	if len(q.ticks) == 0 {
		return nil
	}
	out := make([]chunk.ScheduledBlockUpdate, 0, len(q.ticks))
	for _, t := range q.ticks {
		d := &q.data[t.slot]
		out = append(out, chunk.ScheduledBlockUpdate{Pos: d.at.pos(), Block: d.block, Tick: t.time})
	}
	for _, t := range q.ticks {
		d := &q.data[t.slot]
		for _, time := range q.later(t.slot) {
			out = append(out, chunk.ScheduledBlockUpdate{Pos: d.at.pos(), Block: d.block, Tick: time})
		}
	}
	return out
}

// push asks for a tick of block, of type typ, at pos at time, merged into the tick waiting at
// the same key if there is one.
func (q *tickQueue) push(pos cube.Pos, block, typ uint32, time int64, priority int32) {
	k := keyOf(pos, typ)
	if s, ok := q.index[k]; ok && int(s) < len(q.slots) {
		d := &q.data[s]
		if d.typ != freeType && d.typ != heldType && keyOf(d.at.pos(), d.typ) == k {
			q.merge(int(q.slots[s]), block, time, priority)
			return
		}
		if d.typ == heldType {
			// The slot index still names for k is held by take, perhaps for k: k gets a
			// new slot below, so the held one must not be put back as k's without a lookup.
			d.typ = stolenType
		}
	}
	if q.index == nil {
		q.index = make(map[tickKey]int32)
	} else if len(q.index) >= 2*len(q.ticks)+staleTicks {
		q.reindex()
	}
	s := q.newSlot()
	q.index[k] = s
	q.data[s] = tickData{at: tickPosOf(pos), block: block, typ: typ}
	q.seq++
	q.ticks = append(q.ticks, heapTick{time: time, priority: priority, slot: s, seq: q.seq})
	i := len(q.ticks) - 1
	q.slots[s] = int32(i) //nolint:gosec // at most a chunk of ticks
	q.up(i)
}

// staleTicks is how many more entries than twice its ticks a queue's index may hold before
// reindex drops the stale ones.
const staleTicks = 64

const (
	// freeType marks a slot not in use in its data: no block type has it.
	freeType = ^uint32(0)
	// heldType marks a slot held by take whose tick can be put back into it by putBack: no
	// tick waits under its key, and index still names the slot for it.
	heldType = freeType - 1
	// stolenType marks a slot held by take that putBack must not reuse: a tick may have been
	// added under its key since, or index rebuilt without it. Its tick goes back through push.
	stolenType = freeType - 2
)

// slotOf returns the slot of the tick waiting with key k, if there is one: index's entry
// for k, if that slot is in use for k.
func (q *tickQueue) slotOf(k tickKey) (int32, bool) {
	s, ok := q.index[k]
	if !ok || int(s) >= len(q.slots) {
		return 0, false
	}
	d := &q.data[s]
	if d.typ >= stolenType || keyOf(d.at.pos(), d.typ) != k {
		return 0, false
	}
	return s, true
}

// reindex rebuilds index from the ticks waiting, dropping the entries of ticks taken out.
// Slots held by take lose their entries, so none of them can be put back without push.
func (q *tickQueue) reindex() {
	for i := range q.data {
		if q.data[i].typ == heldType {
			q.data[i].typ = stolenType
		}
	}
	clear(q.index)
	for i := range q.ticks {
		s := q.ticks[i].slot
		d := &q.data[s]
		q.index[keyOf(d.at.pos(), d.typ)] = s
	}
}

// newSlot returns a slot not in use.
func (q *tickQueue) newSlot() int32 {
	if n := len(q.free); n > 0 {
		s := q.free[n-1]
		q.free = q.free[:n-1]
		return s
	}
	q.slots = append(q.slots, 0)
	if len(q.data) < len(q.slots) {
		q.data = append(q.data, tickData{})
	}
	return int32(len(q.slots) - 1) //nolint:gosec // at most a chunk of ticks
}

// later is the later times the tick in slot s also waits for, nil when it never had any.
func (q *tickQueue) later(s int32) []int64 {
	if int(s) >= len(q.pending) {
		return nil
	}
	return q.pending[s]
}

// addPending adds time to the times slot s also waits for, unless it is there. A full list
// keeps only the latest time: a time before its last one is dropped, and a later one takes
// the last one's place.
func (q *tickQueue) addPending(s int32, time int64) {
	for int(s) >= len(q.pending) {
		q.pending = append(q.pending, nil)
	}
	p := q.pending[s]
	i, found := slices.BinarySearch(p, time)
	switch {
	case found:
	case len(p) < maxPendingTicks:
		q.pending[s] = slices.Insert(p, i, time)
	case i == len(p):
		p[len(p)-1] = time
	}
}

// next takes the first tick out of the queue to run, and returns it. A tick that also waits for
// later times stays in the queue for the first of them.
func (q *tickQueue) next() scheduledTick {
	h := &q.ticks[0]
	p := q.later(h.slot)
	if len(p) == 0 {
		return q.pop()
	}
	t := q.taken(h)
	h.time = p[0]
	q.pending[h.slot] = append(p[:0], p[1:]...)
	q.seq++
	h.seq = q.seq
	q.down(0)
	return t
}

// take is next for runQueue: a tick taken out of the queue keeps its slot, in held, until
// runQueue puts it back with putBack or lets the slot go with drop, both given q.gen from
// before the first take.
func (q *tickQueue) take() scheduledTick {
	if len(q.later(q.ticks[0].slot)) != 0 {
		return q.next()
	}
	return q.removeAt(0, true)
}

// putBack puts tick t, taken by take while q.gen was gen, back to wait until the queue's
// clock, as push(t.pos, t.block, t.typ, q.clock, t.priority) does. While its held slot is
// unchanged (no tick was added under any key that slot had, and index was not rebuilt) the
// tick is put back into that slot without looking up index: no tick waits under its key and
// index already names the slot for it.
func (q *tickQueue) putBack(t scheduledTick, gen uint64) {
	s := t.held
	if s < 0 || q.gen != gen || int(s) >= len(q.slots) || q.data[s].typ != heldType {
		q.drop(t, gen)
		q.push(t.pos, t.block, t.typ, q.clock, t.priority)
		return
	}
	q.data[s] = tickData{at: tickPosOf(t.pos), block: t.block, typ: t.typ}
	q.seq++
	q.ticks = append(q.ticks, heapTick{time: q.clock, priority: t.priority, slot: s, seq: q.seq})
	i := len(q.ticks) - 1
	q.slots[s] = int32(i) //nolint:gosec // at most a chunk of ticks
	q.up(i)
}

// drop frees the slot tick t held since take, unless slots was emptied since (gen changed),
// which already freed it.
func (q *tickQueue) drop(t scheduledTick, gen uint64) {
	if t.held < 0 || q.gen != gen || int(t.held) >= len(q.slots) {
		return
	}
	q.data[t.held].typ = freeType
	q.free = append(q.free, t.held)
}

// taken returns heap entry h as the tick it runs.
func (q *tickQueue) taken(h *heapTick) scheduledTick {
	d := &q.data[h.slot]
	return scheduledTick{pos: d.at.pos(), block: d.block, typ: d.typ, priority: h.priority, held: -1}
}

// merge folds a tick asked for at time into the one at heap position i.
func (q *tickQueue) merge(i int, block uint32, time int64, priority int32) {
	t := &q.ticks[i]
	switch {
	case time < t.time:
		q.addPending(t.slot, t.time)
		t.time, t.priority = time, priority
		q.data[t.slot].block = block
		q.seq++
		t.seq = q.seq
		q.up(i)
	case time > t.time:
		q.addPending(t.slot, time)
	default:
		if priority < t.priority {
			t.priority = priority
			q.up(i)
		}
	}
}

// place puts t at heap position i and records it in its slot.
func (q *tickQueue) place(i int, t heapTick) {
	q.ticks[i] = t
	q.slots[t.slot] = int32(i) //nolint:gosec // at most a chunk of ticks
}

// up moves the tick at heap position i towards the root. Ticks it passes shift down into the hole it
// leaves, so each moved tick writes the index once instead of twice per swap.
func (q *tickQueue) up(i int) {
	t := q.ticks[i]
	start := i
	for i > 0 {
		parent := (i - 1) / 2
		if !t.before(&q.ticks[parent]) {
			break
		}
		q.place(i, q.ticks[parent])
		i = parent
	}
	if i != start {
		q.place(i, t)
	}
}

// down moves the tick at heap position i towards the leaves, as up does the other way.
//
// It sifts bottom-up: the hole goes all the way down the path of earlier children, one
// comparison per level, then the tick climbs back up that path to where it belongs. The
// tick taken from the heap's end (removeAt) belongs near the leaves, so this compares about
// half as often as testing the tick against both children at each level. It ends with the
// same layout as the plain sift (the path's ticks are in order, so both stop between the
// same two of them), which matters: save writes the heap in its order.
func (q *tickQueue) down(i int) {
	n := len(q.ticks)
	t := q.ticks[i]
	start := i
	for {
		c := 2*i + 1
		if c >= n {
			break
		}
		if r := c + 1; r < n && q.ticks[r].before(&q.ticks[c]) {
			c = r
		}
		q.place(i, q.ticks[c])
		i = c
	}
	if i == start {
		return
	}
	for i > start {
		parent := (i - 1) / 2
		if !t.before(&q.ticks[parent]) {
			break
		}
		q.place(i, q.ticks[parent])
		i = parent
	}
	q.place(i, t)
}

// remove takes the tick at heap position i out of the queue and returns it.
func (q *tickQueue) remove(i int) scheduledTick { return q.removeAt(i, false) }

// removeAt is remove; with hold the tick's slot is not freed but held for take.
func (q *tickQueue) removeAt(i int, hold bool) scheduledTick {
	h := q.ticks[i]
	t := q.taken(&h)
	last := len(q.ticks) - 1
	if hold {
		q.data[h.slot].typ = heldType
		t.held = h.slot
	} else {
		q.data[h.slot].typ = freeType
		q.free = append(q.free, h.slot)
	}
	if int(h.slot) < len(q.pending) {
		q.pending[h.slot] = q.pending[h.slot][:0]
	}
	if i != last {
		q.place(i, q.ticks[last])
	}
	q.ticks = q.ticks[:last]
	if i < last {
		q.down(i)
		q.up(i)
	}
	if last == 0 {
		// slots never shrinks while ticks wait: its length is the most ticks the queue held.
		q.gen++
		if len(q.slots) > keptTicks {
			q.ticks, q.index, q.slots, q.data, q.free, q.pending = nil, nil, nil, nil, nil, nil
		} else {
			q.slots, q.free = q.slots[:0], q.free[:0]
		}
	}
	return t
}

func (q *tickQueue) pop() scheduledTick { return q.remove(0) }

// at returns the tick waiting at pos for blocks of type typ, and its heap position.
func (q *tickQueue) at(pos cube.Pos, typ uint32) (*heapTick, int, bool) {
	s, ok := q.slotOf(keyOf(pos, typ))
	if !ok {
		return nil, 0, false
	}
	i := q.slots[s]
	return &q.ticks[i], int(i), true
}

// has reports whether a tick for block's type is waiting at pos.
func (q *tickQueue) has(r *Region, pos cube.Pos, block uint32) bool {
	_, _, ok := q.at(pos, r.blockType(block))
	return ok
}

// blockType returns the type of block, the second half of a tick's key.
func (r *Region) blockType(block uint32) uint32 {
	typ, _ := r.d.conf.Blocks.Type(block)
	return typ
}

// loadTicks fills c's tick queues from its column, leaving out ticks outside the chunk and
// ticks for blocks no longer there.
func (r *Region) loadTicks(c *Chunk, col *chunk.Column) {
	air := r.d.conf.Blocks.Air()
	present := func(pos cube.Pos, typ uint32) bool {
		if pos[0]>>4 != int(c.pos[0]) || pos[2]>>4 != int(c.pos[1]) || pos[1] < r.d.r[0] || pos[1] > r.d.r[1] {
			return false
		}
		x, y, z := uint8(pos[0]&15), int16(pos[1]), uint8(pos[2]&15) //nolint:gosec // masked and range-checked
		for layer := range uint8(2) {
			if b := col.Chunk.Block(x, y, z, layer); b != air && r.blockType(b) == typ {
				return true
			}
		}
		return false
	}
	c.ticks.load(col.ScheduledBlocks, col.Tick, r.blockType, present)
	c.ticks.rebase(r.CurrentTick())
	c.randomTicks.load(col.RandomTicks, col.RandomTick, r.blockType, present)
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
		if t, _, ok := c.ticks.at(pos, r.blockType(b)); ok {
			dst = append(dst, int32(max(t.time-c.ticks.clock, 0))) //nolint:gosec // a tick delay fits int32
		}
	}
	return dst
}

// CurrentTick returns the world's tick as this region has it: the world's while it runs
// normally, and while the ticks are frozen, stepped or sprinted the last tick this region
// simulated. Runs: anywhere.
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
	if _, i, ok := c.ticks.at(pos, r.blockType(block)); ok {
		c.ticks.remove(i)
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
	t, _, ok := c.ticks.at(pos, r.blockType(block))
	if !ok {
		return false
	}
	at := c.ticks.clock + int64(delay)
	_, pending := slices.BinarySearch(c.ticks.later(t.slot), at)
	return t.time == at || pending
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

// runQueue runs the ticks of q due at now, at most maxQueuedTicks, in
// order. A tick whose neighbourhood is not loaded is put back for the next
// tick.
func (r *Region) runQueue(c *Chunk, q *tickQueue, now int64) {
	if q.clock == now {
		return
	}
	q.clock = now
	r.due = r.due[:0]
	gen := q.gen
	for n := min(maxQueuedTicks, len(q.ticks)); len(q.ticks) > 0 && len(r.due) < n && q.ticks[0].time <= now; {
		r.due = append(r.due, q.take())
	}
	if len(r.due) == 0 {
		return
	}
	c.ticksDirty = true
	around := r.loadedAround(c.pos)
	for _, t := range r.due {
		if !tickNeighboursLoaded(around, c.pos, t.pos) {
			// A chunk at the edge of the loaded area puts most of its ticks back every tick:
			// putBack skips the index lookup that push would pay for each.
			q.putBack(t, gen)
			continue
		}
		q.drop(t, gen)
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

// EachTickIn calls fn for each block tick waiting in the chunks this region holds with
// lo <= pos <= hi, on both queues (ticks and random-delay ticks), with the block it is for
// and how many ticks from now it runs. fn must not change the world. Runs: owner.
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
				for i := range q.ticks {
					t := &q.ticks[i]
					d := &q.data[t.slot]
					if p := d.at.pos(); p[0] >= lo[0] && p[0] <= hi[0] && p[1] >= lo[1] && p[1] <= hi[1] && p[2] >= lo[2] && p[2] <= hi[2] {
						fn(p, d.block, max(t.time-q.clock, 0))
					}
				}
			}
		}
	}
}
