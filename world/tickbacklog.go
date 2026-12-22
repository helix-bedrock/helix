package world

import (
	"cmp"
	"math"
	"slices"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
)

// A machine can ask for far more ticks than the 100 a chunk runs a tick, for as long as it is
// left on: a chunk full of pulsing dust on sand asks for 4,000 a tick. No tick may be lost, so
// the queue grows. It keeps the first maxHeapTicks one by one, in BDS's heap. Those due after
// them go into its backlog: sorted by when they are due and packed by the page (see
// chunk.TickBacklog), at about a hundredth of a byte each, until their turn comes.
//
// The backlog keeps the order by time and priority. It does not keep the order ticks alike in
// both would have come out of BDS's heap in: that is lost for a tick that waited behind
// maxHeapTicks others, over eight minutes at 100 a tick, and only for those.

var (
	// maxHeapTicks is how many ticks a queue keeps in its heap, 8 MB, before it starts a
	// backlog. Changed only by tests.
	maxHeapTicks = 1 << 20
	// sealTicks is how many ticks go into a page at once, and half of it how many of the latest
	// stay open, as earlier ones may still come. Changed only by tests.
	sealTicks = 1 << 15
	// foldPagedTicks is how many slots of cancelled ticks make foldDead rewrite the pages. Ticks
	// are nearly always cancelled before they are in one. Changed only by tests.
	foldPagedTicks = 1 << 20
)

// tickBacklog is the part of a tickQueue behind its heap. Its ticks count in their slots like
// those in the heap.
type tickBacklog struct {
	// open are the ticks asked for last, in no order.
	open []heapTick
	// openMin is the order of the first of open to run (see tickQueue.order).
	openMin int64
	// pages are packed ticks, the page with the first tick to run first.
	pages []chunk.TickPage
	// shift is added to the times in pages.
	shift int64
	// min is the order of the first tick to run of them all.
	min int64
	// paged is how many ticks pages hold.
	paged int
	// scratch is where a page is read to.
	scratch []chunk.BacklogTick
	// taken is where open ticks on their way to the heap are sorted.
	taken []heapTick
}

// soonTicks is how far ahead, in ticks, refill takes open ticks into a full heap.
const soonTicks = 64

// never is the order of a tick that is not there.
const never = math.MaxInt64

// orderOf is time and priority as one number: the lower runs first.
func orderOf(time int64, priority int32) int64 {
	return time<<priorityBits + int64(priority) + priorityBias
}

// order is t's time and priority as orderOf has it.
func (q *tickQueue) order(t heapTick) int64 { return orderOf(q.timeOf(t), t.priority()) }

// size is how many ticks wait, cancelled ones included.
func (q *tickQueue) size() int {
	if q.backlog == nil {
		return len(q.ticks)
	}
	return len(q.ticks) + len(q.backlog.open) + q.backlog.paged
}

// pageMin is the order of the first tick to run of the pages.
func (b *tickBacklog) pageMin() int64 {
	if len(b.pages) == 0 {
		return never
	}
	return orderOf(b.pages[0].First+b.shift, int32(b.pages[0].Priority))
}

// behind puts t in the backlog if it belongs there: the heap is full, or t is not due before
// everything in the backlog.
func (q *tickQueue) behind(t heapTick) bool {
	b := q.backlog
	switch {
	case len(q.ticks) >= maxHeapTicks:
	case b == nil || q.order(t) < b.min:
		return false
	}
	q.addBehind(t)
	return true
}

// addBehind puts t in the backlog.
func (q *tickQueue) addBehind(t heapTick) {
	if q.backlog == nil {
		q.backlog = &tickBacklog{openMin: never, min: never}
	}
	b := q.backlog
	b.open = append(b.open, t)
	o := q.order(t)
	b.openMin, b.min = min(b.openMin, o), min(b.min, o)
	if len(b.open) < sealTicks+sealTicks/2 {
		return
	}
	// Cancelled ticks are let go here, so that a machine cancelling its ticks fills no page.
	q.dropCancelled()
	if len(b.open) < sealTicks {
		return
	}
	slices.Sort(b.open)
	b.scratch = q.unpacked(b.scratch[:0], b.open[:sealTicks], b.shift)
	b.open = b.open[:copy(b.open, b.open[sealTicks:])]
	q.addPages(b.scratch)
	q.findMin()
}

// unpacked appends ticks to dst as a backlog has them, their times without shift.
func (q *tickQueue) unpacked(dst []chunk.BacklogTick, ticks []heapTick, shift int64) []chunk.BacklogTick {
	dst = slices.Grow(dst, len(ticks))
	for _, t := range ticks {
		dst = append(dst, chunk.BacklogTick{Time: q.timeOf(t) - shift, Block: t.slot(), Priority: int8(t.priority())}) //nolint:gosec // 8 bits
	}
	return dst
}

// addPages packs ticks into pages of the backlog.
func (q *tickQueue) addPages(ticks []chunk.BacklogTick) {
	b := q.backlog
	b.paged += len(ticks)
	b.pages = chunk.PackTickPages(b.pages, ticks)
	first := func(a, b chunk.TickPage) int {
		return cmp.Or(cmp.Compare(a.First, b.First), cmp.Compare(a.Priority, b.Priority))
	}
	if !slices.IsSortedFunc(b.pages, first) {
		slices.SortStableFunc(b.pages, first)
	}
}

// findMin sets openMin and min after ticks left the backlog, and drops the backlog once empty.
func (q *tickQueue) findMin() {
	b := q.backlog
	if len(b.open)+len(b.pages) == 0 {
		q.backlog = nil
		return
	}
	b.openMin = never
	if len(b.open) > 0 {
		first := b.open[0]
		for _, t := range b.open {
			first = min(first, t)
		}
		b.openMin = q.order(first)
	}
	b.min = min(b.openMin, b.pageMin())
}

// leave takes a cancelled tick of slot s out of the queue.
func (q *tickQueue) leave(s int32) {
	q.data[s].n--
	q.letGo(s)
}

// dropCancelled lets go of the cancelled ticks not in a page.
func (q *tickQueue) dropCancelled() {
	b := q.backlog
	kept := b.open[:0]
	for _, t := range b.open {
		if q.data[t.slot()].dead {
			q.leave(t.slot())
			continue
		}
		kept = append(kept, t)
	}
	b.open = kept
}

// dropPaged lets go of the cancelled ticks in pages, which reads and packs every page.
func (q *tickQueue) dropPaged() {
	b := q.backlog
	pages := b.pages
	b.pages, b.paged = nil, 0
	for i := range pages {
		kept := b.scratch[:0]
		for _, t := range q.read(&pages[i]) {
			if q.data[t.Block].dead {
				q.leave(t.Block)
				continue
			}
			kept = append(kept, t)
		}
		q.addPages(kept)
	}
}

// read returns the ticks of page p, until the next call. It cannot fail: the page was packed
// here, or read once by the store when the chunk was loaded, which refuses a damaged one.
func (q *tickQueue) read(p *chunk.TickPage) []chunk.BacklogTick {
	ticks, _ := p.Append(q.backlog.scratch[:0])
	q.backlog.scratch = ticks
	return ticks
}

// refill moves ticks from the backlog to the heap until the first tick due by now is there. A
// tick is never left behind one due later, whichever was asked for first.
func (q *tickQueue) refill(now int64) {
	for b := q.backlog; b != nil && b.min>>priorityBits <= now && (len(q.ticks) == 0 || b.min < q.order(q.ticks[0])); b = q.backlog {
		until := b.pageMin()
		if b.openMin >= until {
			b.paged -= b.pages[0].N
			ticks := q.read(&b.pages[0])
			b.pages[0] = chunk.TickPage{}
			b.pages = b.pages[1:]
			for _, t := range ticks {
				if q.data[t.Block].dead {
					q.leave(t.Block)
					continue
				}
				q.put(q.pack(t.Block, q.offset(t.Time+b.shift), int32(t.Priority)))
			}
			q.findMin()
			continue
		}
		if len(q.ticks) >= maxHeapTicks {
			// Most of the heap is due far later: take only what is due soon, or it would grow.
			until = min(until, b.openMin+soonTicks<<priorityBits)
		}
		q.takeOpen(until)
		q.findMin()
	}
}

// takeOpen moves the backlog's open ticks before until, an order, to the heap.
func (q *tickQueue) takeOpen(until int64) {
	b := q.backlog
	kept, taken := b.open[:0], b.taken[:0]
	for _, t := range b.open {
		switch {
		case q.data[t.slot()].dead:
			q.leave(t.slot())
		case q.order(t) < until:
			taken = append(taken, t)
		default:
			kept = append(kept, t)
		}
	}
	slices.Sort(taken)
	for _, t := range taken {
		q.put(t)
	}
	b.open, b.taken = kept, taken
}

// saveBacklog returns the backlog as it is saved.
func (q *tickQueue) saveBacklog() *chunk.TickBacklog {
	b := q.backlog
	out := &chunk.TickBacklog{
		Blocks: make([]chunk.TickBlock, len(q.data)),
		Pages:  slices.Clone(b.pages),
		Open:   q.unpacked(nil, b.open, 0),
		Shift:  b.shift,
	}
	for i := range q.data {
		d := &q.data[i]
		out.Blocks[i] = chunk.TickBlock{Pos: q.posOf(d), Block: d.block, N: int(d.n), Late: q.base + int64(d.late), Cancelled: d.dead}
	}
	for _, t := range q.ticks {
		out.Blocks[t.slot()].N--
	}
	return out
}

// loadBacklog gives an empty queue a saved backlog. Its blocks take the slots they had.
func (q *tickQueue) loadBacklog(b *chunk.TickBacklog, typeOf func(block uint32) uint32, inside func(pos cube.Pos) bool) {
	n := b.Len()
	if n == 0 {
		return
	}
	q.base = q.clock - timeReach
	q.backlog = &tickBacklog{pages: slices.Clone(b.Pages), paged: n - len(b.Open), shift: b.Shift}
	if q.index == nil {
		q.index = make(map[tickKey]int32, len(b.Blocks))
	}
	q.data = slices.Grow(q.data[:0], len(b.Blocks))
	for i := range b.Blocks {
		k := &b.Blocks[i]
		d := tickData{at: packPos(k.Pos), block: k.Block, typ: typeOf(k.Block), next: noSlot}
		if k.N == 0 {
			q.free = append(q.free, int32(i)) //nolint:gosec // at most maxSlots
		} else {
			d.n, d.late, d.dead = uint32(k.N), q.offset(k.Late), k.Cancelled || !inside(k.Pos) //nolint:gosec // a count
			q.origin = [2]int{k.Pos[0] &^ 15, k.Pos[2] &^ 15}
			if d.dead {
				q.deadSlots++
			}
		}
		q.data = append(q.data, d)
	}
	for _, t := range b.Open {
		q.backlog.open = append(q.backlog.open, q.pack(t.Block, q.offset(t.Time), int32(t.Priority)))
	}
	q.reindex()
	q.findMin()
}

// waitsBehind reports whether a tick of slot s in the backlog is due at time.
func (q *tickQueue) waitsBehind(s int32, time int64) bool {
	b := q.backlog
	if slices.ContainsFunc(b.open, func(t heapTick) bool { return t.slot() == s && q.timeOf(t) == time }) {
		return true
	}
	for i := range b.pages {
		p := &b.pages[i]
		if p.First+b.shift <= time && time <= p.Last+b.shift &&
			slices.ContainsFunc(q.read(p), func(t chunk.BacklogTick) bool { return t.Block == s && t.Time+b.shift == time }) {
			return true
		}
	}
	return false
}

// eachBehind calls fn with the slot and time of the backlog's ticks. It leaves out pages with no
// tick due before until, which it asks for again for each page.
func (q *tickQueue) eachBehind(until func() int64, fn func(s int32, time int64)) {
	b := q.backlog
	for _, t := range b.open {
		fn(t.slot(), q.timeOf(t))
	}
	for i := range b.pages {
		p := &b.pages[i]
		if p.First+b.shift >= until() {
			return
		}
		for _, t := range q.read(p) {
			fn(t.Block, t.Time+b.shift)
		}
	}
}

// warnBacklog logs where a chunk is whose queue has started a backlog, with the block most of
// its ticks are for, so that the machine can be found.
func (r *Region) warnBacklog(c *Chunk, q *tickQueue) {
	most := &q.data[0]
	for i := range q.data {
		if d := &q.data[i]; !d.dead && (most.dead || d.n > most.n) {
			most = d
		}
	}
	r.d.log.Warn("a machine asks for more block ticks than its chunk can run, the rest wait",
		"waiting", q.size(), "chunk", c.pos, "most at", q.posOf(most))
}
