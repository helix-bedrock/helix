package world

import (
	"container/heap"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/world/mcdb"
)

// pool runs chunk loads, generation, encoding and saves off the tick, the
// most urgent first (priority). Jobs for one chunk position run one at a time
// in the order they were queued, so a load never overtakes the save of the
// same chunk, while any free worker takes any chunk: a chunk that takes
// seconds to read holds up only its own jobs. Queues never block the caller:
// the tick never waits for a worker.
type pool struct {
	mu     sync.Mutex
	cond   *sync.Cond
	ready  chainHeap
	chains map[mcdb.ChunkPos]*chain
	// fifo is the ready chains in the order they became ready (with stale
	// entries left behind, recognised by seq): every oldestEvery-th pick
	// takes the oldest, so saves and far chunks are never starved.
	fifo  []fifoEntry
	picks uint64
	// again is that the last pick of the oldest did no work: the next one is the oldest too.
	again  bool
	seq    uint64
	closed bool
	spare  []*chain
	wg     sync.WaitGroup
}

// priority orders the pool's jobs: higher runs first.
type priority int64

const (
	// prioAutoSave is the periodic save of loaded chunks.
	prioAutoSave priority = iota << 40
	// prioView is a chunk players are shown but that does not tick, one player's
	// after another's and nearer first (see viewPriority).
	prioView
	// prioZone is a chunk players' simulation zones hold loaded, nearer to its player first,
	// and before those what players who join wait for (see Viewer.zonePriority).
	prioZone
	// prioSave is the save of a chunk unloading or of Close. It is a small part of the work of
	// making a chunk, and the copy to be saved takes memory until it is done: behind the loads,
	// copies would pile up for as long as players fly over new land.
	prioSave
	// prioNeeded is work something waits on to go on: chunks tickets and RunAt hold loaded and
	// block entities being opened.
	prioNeeded
)

const (
	// distBits is how many bits of a view priority hold the distance.
	distBits = 20
	// maxTurn is the last turn a view priority can tell apart: later ones share it.
	maxTurn = 1<<(39-distBits) - 1
)

// viewPriority is prioView for a chunk dist2 (squared chunks) from a player whose view has
// turn turn (see Viewer.nextTurn): earlier turns first, and in a turn the nearer chunk.
func viewPriority(turn, dist2 int64) priority { return prioView - behind(turn, dist2) }

// zonePriority is viewPriority for a chunk a simulation zone holds (see Viewer.zonePriority).
func zonePriority(turn, dist2 int64) priority { return prioZone - behind(turn, dist2) }

// behind is how far below the most urgent of its kind a chunk of turn turn and distance dist2 is.
func behind(turn, dist2 int64) priority {
	return priority(min(turn, maxTurn)<<distBits + min(max(dist2, 0), 1<<distBits-1))
}

// oldestEvery is how often a worker takes the oldest ready chain instead of
// the most urgent.
const oldestEvery = 8

// chain is the queued jobs of one chunk position.
type chain struct {
	pos  mcdb.ChunkPos
	jobs []poolJob
	// prio is the highest priority of its jobs: a job behind an urgent one
	// of the same chunk must run first, so it runs as urgently.
	prio priority
	busy bool
	// idx is its place in the ready heap, -1 when not in it; seq when it
	// entered it.
	idx int
	seq uint64
}

type poolJob struct {
	// fn runs the job. It reports false if there was nothing left to do: a load nobody waits for.
	fn   func() bool
	prio priority
	// load marks the load of a chunk, whose priority follows the players (reorder).
	load bool
}

// loadOrder is how urgent the load of the chunk at pos is now that a player moved. atLeast
// leaves a load that is more urgent as it is: others wait for it too.
type loadOrder struct {
	pos     mcdb.ChunkPos
	prio    priority
	atLeast bool
}

type fifoEntry struct {
	c   *chain
	seq uint64
}

func newPool(n int) *pool {
	p := &pool{chains: map[mcdb.ChunkPos]*chain{}}
	p.cond = sync.NewCond(&p.mu)
	for range max(n, 1) {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.run()
		}()
	}
	return p
}

// do queues job for the chunk at pos.
func (p *pool) do(pos mcdb.ChunkPos, prio priority, job func()) {
	p.queue(pos, poolJob{fn: func() bool { job(); return true }, prio: prio})
}

// queue queues j for the chunk at pos.
func (p *pool) queue(pos mcdb.ChunkPos, j poolJob) {
	p.mu.Lock()
	c, ok := p.chains[pos]
	if !ok {
		c = p.newChain(pos)
	}
	c.jobs = append(c.jobs, j)
	p.raiseLocked(c, j.prio)
	if !c.busy && c.idx < 0 {
		p.push(c)
	}
	p.mu.Unlock()
	p.cond.Signal()
}

// raise makes the queued jobs of pos at least prio urgent: a player came
// nearer to a chunk already asked for.
func (p *pool) raise(pos mcdb.ChunkPos, prio priority) {
	p.mu.Lock()
	if c, ok := p.chains[pos]; ok {
		p.raiseLocked(c, prio)
	}
	p.mu.Unlock()
}

func (p *pool) raiseLocked(c *chain, prio priority) {
	for i := range c.jobs {
		c.jobs[i].prio = max(c.jobs[i].prio, prio)
	}
	if prio <= c.prio {
		return
	}
	c.prio = prio
	if c.idx >= 0 {
		heap.Fix(&p.ready, c.idx)
	}
}

// reorder gives the queued loads of the chunks in list their new priorities, lower ones too: a
// player who flies leaves chunks behind, and those ahead must not wait for them.
func (p *pool) reorder(list []loadOrder) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, o := range list {
		c, ok := p.chains[o.pos]
		if !ok || len(c.jobs) == 0 {
			continue
		}
		if o.atLeast {
			p.raiseLocked(c, o.prio)
			continue
		}
		top := priority(-1 << 62)
		for i := range c.jobs {
			if c.jobs[i].load {
				c.jobs[i].prio = o.prio
			}
			top = max(top, c.jobs[i].prio)
		}
		if top != c.prio {
			c.prio = top
			if c.idx >= 0 {
				heap.Fix(&p.ready, c.idx)
			}
		}
	}
}

func (p *pool) newChain(pos mcdb.ChunkPos) *chain {
	var c *chain
	if n := len(p.spare); n > 0 {
		c, p.spare = p.spare[n-1], p.spare[:n-1]
	} else {
		c = &chain{}
	}
	*c = chain{pos: pos, jobs: c.jobs[:0], prio: -1 << 62, idx: -1}
	p.chains[pos] = c
	return c
}

func (p *pool) push(c *chain) {
	p.seq++
	c.seq = p.seq
	heap.Push(&p.ready, c)
	p.fifo = append(p.fifo, fifoEntry{c: c, seq: c.seq})
}

// next takes the chain to run next, and reports whether it was the oldest one's turn. Under p.mu,
// with p.ready not empty.
func (p *pool) next() (c *chain, oldest bool) {
	// A save is no turn: the loads it runs before would lose more of theirs to the oldest one.
	turn := p.ready[0].prio != prioSave
	if turn && !p.again {
		p.picks++
	}
	if turn && (p.again || p.picks%oldestEvery == 0) {
		p.again = false
		for len(p.fifo) > 0 {
			f := p.fifo[0]
			p.fifo[0] = fifoEntry{}
			p.fifo = p.fifo[1:]
			if f.c.idx >= 0 && f.c.seq == f.seq {
				heap.Remove(&p.ready, f.c.idx)
				return f.c, true
			}
		}
	}
	c, _ = heap.Pop(&p.ready).(*chain)
	if len(p.fifo) > 4*p.ready.Len()+64 {
		p.compactFifo()
	}
	return c, false
}

// compactFifo drops the stale entries of fifo.
func (p *pool) compactFifo() {
	n := 0
	for _, f := range p.fifo {
		if f.c.idx >= 0 && f.c.seq == f.seq {
			p.fifo[n] = f
			n++
		}
	}
	clear(p.fifo[n:])
	p.fifo = p.fifo[:n]
}

// close runs every queued job, then stops the workers.
func (p *pool) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.cond.Broadcast()
	p.wg.Wait()
}

func (p *pool) run() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		for p.ready.Len() == 0 && (!p.closed || !p.idleLocked()) {
			p.cond.Wait()
		}
		if p.ready.Len() == 0 {
			p.cond.Broadcast()
			return
		}
		c, oldest := p.next()
		c.busy = true
		job := c.jobs[0]
		c.jobs[0] = poolJob{}
		c.jobs = c.jobs[1:]
		p.mu.Unlock()
		worked := job.fn()
		p.mu.Lock()
		// Players who fly leave more loads behind than there are turns of the oldest: those would
		// go to loads nobody waits for, and none to who stands and waits.
		p.again = p.again || oldest && !worked
		c.busy = false
		p.finished(c)
	}
}

// finished puts a chain with jobs left back in the queue, or forgets it.
func (p *pool) finished(c *chain) {
	if len(c.jobs) == 0 {
		delete(p.chains, c.pos)
		c.jobs = c.jobs[:0]
		p.spare = append(p.spare, c)
		if p.closed && p.idleLocked() {
			p.cond.Broadcast()
		}
		return
	}
	c.prio = c.jobs[0].prio
	for _, j := range c.jobs[1:] {
		c.prio = max(c.prio, j.prio)
	}
	p.push(c)
	p.cond.Signal()
}

// idleLocked reports whether no job is queued or running.
func (p *pool) idleLocked() bool { return len(p.chains) == 0 }

// chainHeap is the ready chains, most urgent first, then oldest.
type chainHeap []*chain

func (h chainHeap) Len() int { return len(h) }
func (h chainHeap) Less(i, j int) bool {
	if h[i].prio != h[j].prio {
		return h[i].prio > h[j].prio
	}
	return h[i].seq < h[j].seq
}
func (h chainHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].idx, h[j].idx = i, j
}
func (h *chainHeap) Push(x any) {
	c, _ := x.(*chain)
	c.idx = len(*h)
	*h = append(*h, c)
}
func (h *chainHeap) Pop() any {
	old := *h
	n := len(old)
	c := old[n-1]
	old[n-1] = nil
	c.idx = -1
	*h = old[:n-1]
	return c
}

// chunkLoad is one load of a chunk a region asked for, from startLoad until the chunk arrives. A
// player who flies passes chunks faster than they can be generated: a load nobody holds the
// chunk of any more when its turn comes is skipped, or the workers would make everything the
// player ever passed, in that order, before the chunks around it now.
type chunkLoad struct{ state atomic.Int32 }

const (
	// loadQueued is a load whose turn has not come.
	loadQueued int32 = iota
	// loadDropped is one queued whose chunk nothing holds now.
	loadDropped
	// loadStarted is one a worker took on: its chunk arrives.
	loadStarted
	// loadSkipped is one that was dropped when its turn came: no chunk arrives.
	loadSkipped
)

// drop has the load skipped unless it has started or keep is called before its turn. Runs: owner.
func (l *chunkLoad) drop() { l.state.CompareAndSwap(loadQueued, loadDropped) }

// keep takes a drop back, the chunk being held again: false if the load was skipped already and
// another must be asked for. Runs: owner.
func (l *chunkLoad) keep() bool {
	return l.state.CompareAndSwap(loadDropped, loadQueued) || l.state.Load() != loadSkipped
}

// start begins the load on its worker, false if it is to be skipped.
func (l *chunkLoad) start() bool {
	for {
		switch l.state.Load() {
		case loadQueued:
			if l.state.CompareAndSwap(loadQueued, loadStarted) {
				return true
			}
		case loadDropped:
			if l.state.CompareAndSwap(loadDropped, loadSkipped) {
				return false
			}
		default:
			return false // never: a load runs once
		}
	}
}

// again puts a started load back in the queue: the store cannot give the chunk yet.
func (l *chunkLoad) again() { l.state.Store(loadQueued) }

// skipLoad ends the skipped load l of the chunk at pos, on its worker. A player who only sees
// the chunk still gets it: true if one waited.
func (d *Dimension) skipLoad(pos mcdb.ChunkPos, l *chunkLoad) bool {
	seen := d.wanted(pos)
	if seen {
		d.loadView(pos)
	}
	forgot := d.postArrival(pos, func(o *Region) {
		if o.loading[pos] == l {
			delete(o.loading, pos)
		}
		// Asked for since, while the load still looked under way (produce).
		if d.waitedFor(pos) {
			o.produce(pos, prioView)
		}
	})
	if !forgot && d.waitedFor(pos) {
		d.poolLoad(pos, prioView, nil)
	}
	return seen
}
