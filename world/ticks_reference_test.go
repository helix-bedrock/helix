package world

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
)

// plainTick is a waiting tick of plainQueue.
type plainTick struct {
	// cancelled ticks keep their place in the heap but never run.
	cancelled  bool
	pos        cube.Pos
	block, typ uint32
	priority   int32
	time       int64
}

// plainQueue is a tick queue as BDS has it, every tick on its own and nothing packed or looked
// up: what tickQueue must do, in the plainest way.
type plainQueue struct {
	clock int64
	heap  []plainTick
}

// later reports whether a runs after b.
func (a *plainTick) later(b *plainTick) bool {
	return a.time > b.time || a.time == b.time && a.priority > b.priority
}

// plainPush adds t to heap h.
func plainPush(h []plainTick, t plainTick) []plainTick {
	h = append(h, t)
	for i := len(h) - 1; i > 0 && h[(i-1)/2].later(&h[i]); i = (i - 1) / 2 {
		h[i], h[(i-1)/2] = h[(i-1)/2], h[i]
	}
	return h
}

// plainPop takes the first tick out of heap h: the hole goes down to a leaf, then the last tick
// fills it and moves up.
func plainPop(h []plainTick) ([]plainTick, plainTick) {
	top, last := h[0], h[len(h)-1]
	h = h[:len(h)-1]
	if len(h) == 0 {
		return h, top
	}
	hole := 0
	for 2*hole+1 < len(h) {
		c := 2*hole + 1
		if c+1 < len(h) && h[c].later(&h[c+1]) {
			c++
		}
		h[hole] = h[c]
		hole = c
	}
	h[hole] = last
	for i := hole; i > 0 && h[(i-1)/2].later(&h[i]); i = (i - 1) / 2 {
		h[i], h[(i-1)/2] = h[(i-1)/2], h[i]
	}
	return h, top
}

// push adds a tick.
func (q *plainQueue) push(pos cube.Pos, block, typ uint32, time int64, priority int32) {
	q.heap = plainPush(q.heap, plainTick{pos: pos, block: block, typ: typ, time: time, priority: priority})
}

// run gives each tick due by now to fn in turn, at most limit, putting back those fn refuses.
func (q *plainQueue) run(now int64, limit int, fn func(t plainTick) bool) {
	q.clock = now
	var due []plainTick
	n := 0
	for limit = min(limit, len(q.heap)); len(q.heap) > 0 && n < limit; {
		if q.heap[0].cancelled {
			q.heap, _ = plainPop(q.heap)
			continue
		}
		if q.heap[0].time > now {
			break
		}
		var t plainTick
		q.heap, t = plainPop(q.heap)
		due = plainPush(due, t)
		n++
	}
	for len(due) > 0 {
		var t plainTick
		due, t = plainPop(due)
		if !fn(t) {
			t.time = now
			q.heap = plainPush(q.heap, t)
		}
	}
}

// cancel marks the ticks waiting at pos for typ.
func (q *plainQueue) cancel(pos cube.Pos, typ uint32) {
	for i := range q.heap {
		if t := &q.heap[i]; t.pos == pos && t.typ == typ {
			t.cancelled = true
		}
	}
}

// times returns when the ticks waiting at pos for typ are due, in order.
func (q *plainQueue) times(pos cube.Pos, typ uint32) []int64 {
	var out []int64
	for _, t := range q.heap {
		if t.pos == pos && t.typ == typ && !t.cancelled {
			out = append(out, t.time)
		}
	}
	slices.Sort(out)
	return out
}

// save returns the ticks as they are saved.
func (q *plainQueue) save() []chunk.ScheduledBlockUpdate {
	var out []chunk.ScheduledBlockUpdate
	for _, t := range q.heap {
		if !t.cancelled {
			out = append(out, chunk.ScheduledBlockUpdate{Pos: t.pos, Block: t.block, Tick: t.time})
		}
	}
	return out
}

// TestTickQueueMatchesPlain drives a tickQueue and a plainQueue through the same random life:
// ticks asked for in between and while others run, many alike in time and priority, repeats of
// the same block, cancelled ones, chunks around that are not loaded, saves and loads, a world
// clock that went back. Both must run the same ticks in the same order and save the same list.
func TestTickQueueMatchesPlain(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		keys, asks, delays, cancelOne int
	}{
		{"backlog", 40, 130, 5, 200},
		{"spread", 3000, 60, 40, 50},
		{"cancelled", 30, 60, 3000, 1},
		{"quiet", 200, 3, 4, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rnd := rand.New(rand.NewPCG(5, 9)) //nolint:gosec // test data
			q, want := &tickQueue{clock: 1000}, &plainQueue{clock: 1000}
			random := func() (cube.Pos, uint32) {
				i := rnd.IntN(tc.keys)
				return cube.Pos{-32 + i&15, i>>8 - 64, 48 + i>>4&15}, uint32(rnd.IntN(4)) //nolint:gosec // small
			}
			ask := func(n int) {
				for range n {
					pos, block := random()
					time := q.clock + int64(rnd.IntN(tc.delays))
					prio := int32(max(rnd.IntN(10)-7, 0)) - int32(rnd.IntN(5)/4) //nolint:gosec // small
					q.push(pos, block, block/2, time, prio)
					want.push(pos, block, block/2, time, prio)
				}
			}
			var due []scheduledTick
			for round := range 1500 {
				ask(rnd.IntN(tc.asks*2 + 1))
				if rnd.IntN(tc.cancelOne) == 0 {
					for range 1 + rnd.IntN(20) {
						pos, block := random()
						if had := len(want.times(pos, block/2)) > 0; q.cancel(pos, block/2) != had {
							t.Fatalf("round %d: cancel reports %v", round, !had)
						}
						want.cancel(pos, block/2)
					}
				}
				now := q.clock + 1
				q.clock = now
				due = q.due(due[:0], now, maxQueuedTicks)
				i, loaded := 0, round%40 > 8
				want.run(now, maxQueuedTicks, func(w plainTick) bool {
					if i == len(due) {
						t.Fatalf("round %d: only %d ticks ran", round, i)
					}
					g := due[i]
					i++
					if g.pos != w.pos || g.block != w.block || g.typ != w.typ || g.priority != w.priority {
						t.Fatalf("round %d: tick %d is %+v, want %+v", round, i-1, g, w)
					}
					if !loaded && rnd.IntN(3) > 0 {
						q.putBack(g)
						return false
					}
					q.drop(g)
					if rnd.IntN(4) == 0 {
						ask(rnd.IntN(4))
					}
					if rnd.IntN(40*tc.cancelOne) == 0 {
						q.cancel(w.pos, w.typ)
						want.cancel(w.pos, w.typ)
					}
					return true
				})
				if i != len(due) {
					t.Fatalf("round %d: %d ticks ran, want %d", round, len(due), i)
				}
				for range 5 {
					pos, block := random()
					times := want.times(pos, block/2)
					if q.waits(pos, block/2) != (len(times) > 0) {
						t.Fatalf("round %d: waits is wrong, %d wait", round, len(times))
					}
					if at, ok := q.earliest(pos, block/2); ok != (len(times) > 0) || ok && at != times[0] {
						t.Fatalf("round %d: earliest %d, %v, want %v", round, at, ok, times)
					}
					at := now + int64(rnd.IntN(tc.delays))
					if q.waitsAt(pos, block/2, at) != slices.Contains(times, at) {
						t.Fatalf("round %d: waitsAt %d is wrong: %v", round, at, times)
					}
				}
				if round%50 != 49 {
					continue
				}
				saved := q.save()
				if !slices.Equal(saved, want.save()) {
					t.Fatalf("round %d: saved lists differ", round)
				}
				if round%200 != 199 {
					continue
				}
				// The chunk unloads and comes back, once with the world clock behind.
				q.release(true)
				q, want = &tickQueue{}, &plainQueue{clock: now}
				q.load(saved, now, func(b uint32) uint32 { return b / 2 }, func(cube.Pos) bool { return true })
				for _, s := range saved {
					want.push(s.Pos, s.Block, s.Block/2, s.Tick, 0)
				}
				if round == 399 {
					q.rebase(now - 300)
					want.clock -= 300
					for i := range want.heap {
						want.heap[i].time -= 300
					}
				}
			}
			if tc.name == "cancelled" && len(q.data) > len(q.ticks)/4+4*foldTicks {
				t.Errorf("%d slots for %d ticks: cancelled ticks were not joined", len(q.data), len(q.ticks))
			}
		})
	}
}
