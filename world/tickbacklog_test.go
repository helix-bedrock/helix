package world

import (
	"bytes"
	"cmp"
	"errors"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
)

// tickModel is what a queue with a backlog must keep: every tick, and their order by time and
// priority. Which of those alike in both runs first is free.
type tickModel map[tickModelKey]int

// tickModelKey is a tick as tickModel counts them.
type tickModelKey struct {
	time     int64
	priority int32
	pos      cube.Pos
	block    uint32
}

// next is the time and priority of the first tick to run.
func (m tickModel) next() (int64, int32) {
	first, found := tickModelKey{}, false
	for k := range m {
		if !found || cmp.Or(cmp.Compare(k.time, first.time), cmp.Compare(k.priority, first.priority)) < 0 {
			first, found = k, true
		}
	}
	return first.time, first.priority
}

// times is when the ticks waiting at pos for typ are due, in order.
func (m tickModel) times(pos cube.Pos, typ uint32) []int64 {
	var out []int64
	for k := range m {
		if k.pos == pos && k.block/2 == typ {
			out = append(out, k.time)
		}
	}
	slices.Sort(out)
	return out
}

// lowLimits makes queues start a backlog early for the test.
func lowLimits(t *testing.T, heap, seal, fold int) {
	h, s, f := maxHeapTicks, sealTicks, foldPagedTicks
	maxHeapTicks, sealTicks, foldPagedTicks = heap, seal, fold
	t.Cleanup(func() { maxHeapTicks, sealTicks, foldPagedTicks = h, s, f })
}

// TestTickBacklogOrder drives queues that keep only a few ticks in the heap through a random
// life and checks that no tick is lost, run twice or run after one due later, whatever their
// delays are: near and far ticks mixed, cancelled ones, ones put back, saves and loads, a world
// clock that went back.
func TestTickBacklogOrder(t *testing.T) {
	for _, tc := range []struct {
		name               string
		keys, asks, cancel int
		delay              func(r *rand.Rand) int64
	}{
		{"near", 40, 60, 0, func(r *rand.Rand) int64 { return int64(r.IntN(4)) }},
		{"far", 300, 45, 0, func(r *rand.Rand) int64 { return int64(r.IntN(4) * r.IntN(2) * r.IntN(3000)) }},
		{"cancelled", 60, 50, 2, func(r *rand.Rand) int64 { return int64(1 + r.IntN(200)) }},
		{"late", 20, 45, 0, func(r *rand.Rand) int64 { return int64(r.IntN(2)*70_000 + r.IntN(3) - 5) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lowLimits(t, 64, 40, 30)
			rnd := rand.New(rand.NewPCG(7, 8)) //nolint:gosec // test data
			q, want := &tickQueue{clock: 1000}, tickModel{}
			waiting, most := 0, 0
			random := func() (cube.Pos, uint32) {
				i := rnd.IntN(tc.keys)
				return cube.Pos{-32 + i&15, i>>8 - 64, 48 + i>>4&15}, uint32(rnd.IntN(4)) //nolint:gosec // small
			}
			ask := func(n int) {
				for range n {
					pos, block := random()
					k := tickModelKey{q.clock + tc.delay(rnd), int32(rnd.IntN(3) - 1), pos, block} //nolint:gosec // small
					q.push(pos, block, block/2, k.time, k.priority)
					want[k]++
					waiting++
				}
			}
			remove := func(k tickModelKey, n int) {
				waiting -= n
				if want[k] -= n; want[k] == 0 {
					delete(want, k)
				}
			}
			var due []scheduledTick
			for round := range 600 {
				if round < 350 {
					ask(rnd.IntN(2 * tc.asks))
				}
				if tc.cancel > 0 && rnd.IntN(tc.cancel) == 0 {
					pos, block := random()
					if had := len(want.times(pos, block/2)) > 0; q.cancel(pos, block/2) != had {
						t.Fatalf("round %d: cancel reports %v", round, !had)
					}
					for k, n := range want {
						if k.pos == pos && k.block/2 == block/2 {
							remove(k, n)
						}
					}
				}
				now := q.clock + 1
				if round > 450 {
					now += 200
				}
				q.clock = now
				most = max(most, waiting)
				due = q.due(due[:0], now, 25)
				for i, d := range due {
					at, priority := want.next()
					k := tickModelKey{at, priority, d.pos, d.block}
					if at > now || d.priority != priority || want[k] == 0 {
						t.Fatalf("round %d: tick %d is %+v, next is %d with priority %d", round, i, d, at, priority)
					}
					remove(k, 1)
				}
				if at, _ := want.next(); len(due) < 25 && waiting > 0 && at <= now {
					t.Fatalf("round %d: %d ticks ran, but one of %d waits since %d", round, len(due), waiting, at)
				}
				for _, d := range due {
					if rnd.IntN(10) == 0 {
						q.putBack(d)
						want[tickModelKey{now, d.priority, d.pos, d.block}]++
						waiting++
						continue
					}
					q.drop(d)
				}
				if tc.cancel == 0 && round%10 == 0 {
					at, _ := want.next()
					soon := 0
					for k, n := range want {
						if k.time < at+64 {
							soon += n
						}
					}
					if len(q.ticks) > maxHeapTicks+2*sealTicks+soon {
						t.Fatalf("round %d: %d ticks in the heap, %d due soon", round, len(q.ticks), soon)
					}
				}
				pos, block := random()
				times := want.times(pos, block/2)
				if at, ok := q.earliest(pos, block/2); ok != (len(times) > 0) || ok && at != times[0] || q.waits(pos, block/2) != ok {
					t.Fatalf("round %d: earliest %d, %v, want %v", round, at, ok, times)
				}
				if at := now + tc.delay(rnd); q.waitsAt(pos, block/2, at) != slices.Contains(times, at) {
					t.Fatalf("round %d: waitsAt %d is wrong: %v", round, at, times)
				}
				if round%100 != 99 {
					continue
				}
				first := map[tickModelKey]int64{}
				for k := range want {
					b := tickModelKey{pos: k.pos, block: k.block}
					if at, ok := first[b]; !ok || k.time < at {
						first[b] = k.time
					}
				}
				q.each(func(pos cube.Pos, block uint32, time int64) {
					b := tickModelKey{pos: pos, block: block}
					if at, ok := first[b]; !ok || at != time {
						t.Fatalf("round %d: first tick at %v is %d, want %d, %v", round, pos, time, at, ok)
					}
					delete(first, b)
				})
				if len(first) != 0 {
					t.Fatalf("round %d: %d blocks not listed", round, len(first))
				}
				// The chunk unloads and comes back, once with the world clock behind. A save keeps
				// no priorities but the backlog's.
				saved := q.save()
				plain, err := chunk.PlainTicks(saved)
				if err != nil || len(plain) != waiting {
					t.Fatalf("round %d: %d ticks saved, want %d: %v", round, len(plain), waiting, err)
				}
				if round%200 == 199 {
					// Saving changed nothing: the old queue goes on.
					continue
				}
				near := len(saved)
				clear(want)
				if at := near - 1; near > 0 && saved[at].Backlog != nil {
					near = at
					b := saved[at].Backlog
					ticks := slices.Clone(b.Open)
					for i := range b.Pages {
						paged, err := b.Pages[i].Append(nil)
						if err != nil {
							t.Fatal(err)
						}
						for _, p := range paged {
							p.Time += b.Shift
							ticks = append(ticks, p)
						}
					}
					for _, p := range ticks {
						if k := &b.Blocks[p.Block]; !k.Cancelled {
							want[tickModelKey{p.Time, int32(p.Priority), k.Pos, k.Block}]++
						}
					}
				}
				for _, s := range saved[:near] {
					want[tickModelKey{s.Tick, 0, s.Pos, s.Block}]++
				}
				q.release(true)
				q = &tickQueue{}
				q.load(saved, now, func(b uint32) uint32 { return b / 2 }, func(cube.Pos) bool { return true })
				if round == 299 {
					q.rebase(now - 300)
					back := tickModel{}
					for k, n := range want {
						k.time -= 300
						back[k] = n
					}
					want = back
				}
			}
			if most < 300 {
				t.Errorf("at most %d ticks waited, too few for a backlog", most)
			}
			for q.size() > 0 {
				q.clock += 1000
				for _, d := range q.due(nil, q.clock, maxQueuedTicks) {
					q.drop(d)
					waiting--
				}
			}
			if waiting != 0 || q.backlog != nil || len(q.free) != len(q.data) {
				t.Errorf("%d ticks left over, backlog %v, %d of %d slots free", waiting, q.backlog != nil, len(q.free), len(q.data))
			}
		})
	}
}

// refusingStore is a Helix world that refuses chunks while fails is set.
type refusingStore struct {
	*hxdb.DB
	fails   atomic.Bool
	refused atomic.Int32
}

// StoreColumn refuses the column or passes it on.
func (s *refusingStore) StoreColumn(pos mcdb.ChunkPos, dim mcdb.Dimension, col *chunk.Column) error {
	if s.fails.Load() {
		s.refused.Add(1)
		return errors.New("disk full")
	}
	return s.DB.StoreColumn(pos, dim, col)
}

// lockedLog is a log to read while it is written.
type lockedLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

// Write adds to the log.
func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// count is how often s was logged.
func (l *lockedLog) count(s string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.b.String(), s)
}

// TestTickBacklogSaved checks that a chunk's backlog is there, whole, after its save failed while
// it unloaded, after an ordinary unload and after a restart, that each of its ticks then runs
// once, and that it was logged once with the block that asks.
func TestTickBacklogSaved(t *testing.T) {
	lowLimits(t, 200, 100, 1<<20)
	const asked = 3000
	at := mcdb.ChunkPos{4, -7}
	pos := cube.Pos{4*16 + 3, -40, -7*16 + 9}
	reg, dir, log := vanillaRegistry(t), t.TempDir(), &lockedLog{}
	stone, _ := reg.Blocks.Block(blockname.Stone)
	tt := &testTicker{air: reg.Blocks.Air()}
	var store *refusingStore
	open := func() (*Dimension, func()) {
		db, err := hxdb.Config{Blocks: reg.Blocks}.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		store = &refusingStore{DB: db}
		d, unused := openDimWith(t, reg, t.TempDir(), func(c *Config) {
			c.Store, c.Ticker, c.Log = store, tt, slog.New(slog.NewTextHandler(log, nil))
		})
		return d, func() {
			_, _, _ = d.Close(), db.Close(), unused.Close()
		}
	}
	area := Radius(at[0]*16+8, at[1]*16+8, 1)
	waiting := func(d *Dimension, when string) {
		t.Helper()
		runAt(t, d, at, func(r *Region) {
			q := &r.chunks[at].ticks
			if q.size() != asked || q.backlog == nil {
				t.Errorf("%s: %d ticks wait, want %d with a backlog", when, q.size(), asked)
			}
		})
	}
	unloaded := func(d *Dimension) {
		t.Helper()
		waitFor(t, "the chunk to unload", func() bool { return loadedChunks(d) == 0 })
	}

	d, stop := open()
	store.fails.Store(true) // from the first save on
	hold := d.KeepLoaded(area, false)
	runAt(t, d, at, func(r *Region) {
		r.SetBlock(pos, 0, stone)
		for i := range asked {
			r.ScheduleTick(pos, stone, int32(i%40), 0) //nolint:gosec // small
		}
	})
	waiting(d, "asked")
	hold.Release()
	unloaded(d)
	waitFor(t, "a refused save", func() bool { return store.refused.Load() > 0 })
	hold = d.KeepLoaded(area, false)
	waiting(d, "after a refused save")
	store.fails.Store(false)
	hold.Release()
	unloaded(d)
	hold = d.KeepLoaded(area, false)
	waiting(d, "after unloading")
	hold.Release()
	unloaded(d)
	// Unloading before the worker is done with the chunk, or while it stores it.
	for i := range 30 {
		h := d.KeepLoaded(area, false)
		time.Sleep(time.Duration(i%6) * time.Millisecond)
		h.Release()
	}
	d.KeepLoaded(area, false)
	waiting(d, "after quick loads and unloads")
	stop()

	if n := log.count("more block ticks"); n != 1 {
		t.Errorf("logged %d times, want once", n)
	}
	if want := "\"most at\"=" + pos.String(); log.count(want) != 1 {
		t.Errorf("no %s in the log: %s", want, log.b.String())
	}

	d, stop = open()
	defer stop()
	d.KeepLoaded(area, false)
	waiting(d, "after a restart")
	d.KeepLoaded(Radius(at[0]*16+8, at[1]*16+8, 24), true)
	waitFor(t, "all ticks to run", func() bool { return len(tt.queuedTicks()) >= asked })
	time.Sleep(5 * TickDuration)
	if n := len(tt.queuedTicks()); n != asked {
		t.Errorf("%d ticks ran, want %d", n, asked)
	}
}

// TestTickQueueSnapshot checks that a copy listed by a worker while the queue goes on has the
// ticks of when it was taken.
func TestTickQueueSnapshot(t *testing.T) {
	lowLimits(t, 500, 200, 1<<20)
	q := &tickQueue{clock: 1}
	rnd := rand.New(rand.NewPCG(1, 1)) //nolint:gosec // test data
	var wg sync.WaitGroup
	for range 300 {
		for range 40 {
			i := rnd.IntN(200)
			q.push(cube.Pos{i & 15, 3, i >> 4}, uint32(i&1), 0, q.clock+int64(rnd.IntN(90)), 0) //nolint:gosec // small
		}
		if rnd.IntN(4) == 0 {
			q.cancel(cube.Pos{rnd.IntN(16), 3, rnd.IntN(12)}, 0)
		}
		want, err := chunk.PlainTicks(q.save())
		if err != nil {
			t.Fatal(err)
		}
		s := q.snapshot()
		wg.Go(func() {
			got, err := chunk.PlainTicks(s.save())
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("%d ticks listed, want %d, or others: %v", len(got), len(want), err)
			}
		})
		q.clock++
		for _, d := range q.due(nil, q.clock, 25) {
			q.drop(d)
		}
	}
	wg.Wait()
}

// TestTickBacklogCancelled checks that a machine that cancels each tick it asks for, behind a
// backlog, fills neither the pages nor the slots.
func TestTickBacklogCancelled(t *testing.T) {
	lowLimits(t, 1000, 1000, 5000)
	q := &tickQueue{clock: 1}
	for i := range 3000 {
		q.push(cube.Pos{i & 15, 0, 0}, 1, 1, int64(i), 0)
	}
	for i := range 200_000 {
		q.push(cube.Pos{0, 5, 0}, 2, 2, 5000+int64(i), 0)
		if i%2 == 0 || i > 100_000 {
			q.cancel(cube.Pos{0, 5, 0}, 2)
		}
	}
	if q.size() > 20_000 || len(q.data) > 20_000 {
		t.Errorf("%d ticks and %d slots are kept", q.size(), len(q.data))
	}
}

// BenchmarkTickBacklog asks for ticks as a chunk full of pulsing dust on sand does, 3,700 a tick
// for 18,000 blocks, runs 100 a tick, and reports the time of one such tick, the longest one and
// the memory of a waiting tick.
func BenchmarkTickBacklog(b *testing.B) {
	q := &tickQueue{clock: 1}
	var due []scheduledTick
	longest := time.Duration(0)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		start := time.Now()
		for j := range 3700 {
			at := (j*5 + i%4) % 18_000
			q.push(cube.Pos{at & 15, at >> 8, at >> 4 & 15}, 1, 1, q.clock+1+int64(j&1), 0)
		}
		q.clock++
		due = q.due(due[:0], q.clock, maxQueuedTicks)
		for _, d := range due {
			q.drop(d)
		}
		longest = max(longest, time.Since(start))
	}
	size := 8 * cap(q.ticks)
	if q.backlog != nil {
		size += 8*cap(q.backlog.open) + 16*cap(q.backlog.scratch)
		for i := range q.backlog.pages {
			size += 64 + q.backlog.pages[i].Size()
		}
	}
	b.ReportMetric(float64(longest.Microseconds()), "longest-us")
	b.ReportMetric(float64(size)/float64(q.size()), "B/waiting")
	b.ReportMetric(float64(q.size()), "waiting")
}
