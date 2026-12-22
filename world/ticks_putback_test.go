package world

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// tickView is a waiting tick as the queue orders and runs it, without its slot, which is not
// observable.
type tickView struct {
	// time, seq and priority order the tick; pos, block and typ are what it runs.
	time     int64
	seq      uint64
	priority int32
	pos      cube.Pos
	block    uint32
	typ      uint32
	// pending is the later times the tick also waits for.
	pending []int64
}

// viewOf returns q's heap as tickViews, in heap order.
func viewOf(q *tickQueue) []tickView {
	out := make([]tickView, len(q.ticks))
	for i, h := range q.ticks {
		d := q.data[h.slot]
		out[i] = tickView{time: h.time, seq: h.seq, priority: h.priority, pos: d.at.pos(), block: d.block, typ: d.typ, pending: slices.Clone(q.later(h.slot))}
	}
	return out
}

// TestPutBackMatchesPush runs two queues through the same random runs, one putting blocked
// ticks back with push as runQueue used to and one with take, putBack and drop, with ticks
// asked for while the due ones run (some under the keys of ticks being put back): the heaps
// must stay the same entry for entry.
func TestPutBackMatchesPush(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // test data
	key := func() (cube.Pos, uint32) {
		i := rnd.IntN(600)
		return cube.Pos{i & 15, i >> 8, i >> 4 & 15}, uint32(rnd.IntN(2)) //nolint:gosec // small
	}
	var a, b tickQueue
	for range 400 {
		pos, typ := key()
		at, prio := int64(rnd.IntN(20)), int32(rnd.IntN(3)-1) //nolint:gosec // small
		a.push(pos, typ+5, typ, at, prio)
		b.push(pos, typ+5, typ, at, prio)
	}
	var dueA, dueB []scheduledTick
	for now := int64(1); now < 400; now++ {
		a.clock, b.clock = now, now
		dueA, dueB = dueA[:0], dueB[:0]
		gen := b.gen
		for n := min(maxQueuedTicks, len(a.ticks)); len(a.ticks) > 0 && len(dueA) < n && a.ticks[0].time <= now; {
			dueA = append(dueA, a.next())
		}
		for n := min(maxQueuedTicks, len(b.ticks)); len(b.ticks) > 0 && len(dueB) < n && b.ticks[0].time <= now; {
			dueB = append(dueB, b.take())
		}
		if len(dueA) != len(dueB) {
			t.Fatalf("tick %d: %d due, want %d", now, len(dueB), len(dueA))
		}
		blocked := now%50 < 30
		for i, ta := range dueA {
			tb := dueB[i]
			if ta.pos != tb.pos || ta.block != tb.block || ta.typ != tb.typ || ta.priority != tb.priority {
				t.Fatalf("tick %d: due %d is %+v, want %+v", now, i, tb, ta)
			}
			if blocked && rnd.IntN(4) != 0 {
				a.push(ta.pos, ta.block, ta.typ, a.clock, ta.priority)
				b.putBack(tb, gen)
				continue
			}
			b.drop(tb, gen)
			// The tick runs and asks for ticks: sometimes under a due tick's key.
			for range rnd.IntN(3) {
				pos, typ := key()
				if j := rnd.IntN(len(dueA)); rnd.IntN(3) == 0 {
					pos, typ = dueA[j].pos, dueA[j].typ
				}
				d, prio := int64(rnd.IntN(4)), int32(rnd.IntN(3)-1) //nolint:gosec // small
				a.push(pos, typ+5, typ, now+d, prio)
				b.push(pos, typ+5, typ, now+d, prio)
			}
		}
		va, vb := viewOf(&a), viewOf(&b)
		if !slices.EqualFunc(va, vb, func(x, y tickView) bool {
			return x.time == y.time && x.seq == y.seq && x.priority == y.priority && x.pos == y.pos &&
				x.block == y.block && x.typ == y.typ && slices.Equal(x.pending, y.pending)
		}) {
			t.Fatalf("tick %d: heaps differ", now)
		}
	}
}

// BenchmarkRunQueueBlocked runs a chunk at the edge of the loaded area: its 2,800 due fluid
// ticks all need a neighbour that is not loaded, so each run takes 100 and puts them back.
// Must report 0 allocs/op.
func BenchmarkRunQueueBlocked(b *testing.B) {
	r := &Region{chunks: map[mcdb.ChunkPos]*Chunk{}}
	c := &Chunk{}
	r.chunks[c.pos] = c
	for i := range 2800 {
		c.ticks.push(cube.Pos{i & 15, -64 + i>>8, i >> 4 & 15}, 1, 1, int64(i%3), 0)
	}
	now := int64(10)
	b.ReportAllocs()
	for b.Loop() {
		now++
		r.runQueue(c, &c.ticks, now)
	}
}
