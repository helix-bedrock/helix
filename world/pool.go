package world

import (
	"container/heap"
	"slices"
	"sync"

	"github.com/helix-bedrock/world/mcdb"
)

// pool runs chunk loads, generation, encoding and saves off the tick, the
// most urgent first (priority). Jobs for one chunk position run one at a time
// in the order they were queued, so a load never overtakes the save of the
// same chunk, while any free worker takes any chunk: a chunk that takes
// seconds to read holds up only its own jobs. Queues never block the caller:
// the tick never waits for a worker.
type pool struct {
	mu   sync.Mutex
	cond *sync.Cond
	// done is told when no job is queued or running (quiet).
	done *sync.Cond
	// ready is the chains to run but for those whose turn is that of a save, which are in saves.
	ready, saves chainHeap
	// savesRun is how many saves ran since the last other job (savesPerJob).
	savesRun int
	chains   map[mcdb.ChunkPos]*chain
	// fifo is the ready chains in the order they became ready (with stale
	// entries left behind, recognised by seq): every oldestEvery-th pick
	// takes the oldest, so far chunks are never starved.
	fifo   []fifoEntry
	picks  uint64
	seq    uint64
	closed bool
	spare  []*chain
	wg     sync.WaitGroup
}

// priority orders the pool's jobs: higher runs first.
type priority int64

const (
	// prioView is a chunk players are shown but that does not tick, one player's
	// after another's and nearer first (see viewPriority).
	prioView priority = (iota + 1) << classShift
	// prioZone is a chunk players' simulation zones hold loaded, one player's after another's and
	// nearer first, and before those what players who join wait for (see Viewer.zonePriority).
	prioZone
	// prioSend is making the network form of a chunk that is there already and that a player waits
	// for: a small part of the work of making a chunk. Behind the loads, the chunks of a player
	// who stands beside one who flies would come only in the turns of the oldest load, each of
	// them a turn less for the chunks still to be made.
	prioSend
	// prioSave is the save of a chunk: the periodic one, that of one unloading and of Close. It is a
	// small part of the work of making a chunk, and the copy to be saved takes memory until it is
	// done: behind the loads, copies would pile up for as long as players fly over new land, and
	// the turns of the oldest load would go to them (every chunk made is saved soon after). They
	// run before the loads, but only savesPerJob of them in a row.
	prioSave
	// prioNeeded is work something waits on to go on: chunks tickets and RunAt hold loaded and
	// block entities being opened.
	prioNeeded
)

const (
	// classShift is where the bits of a priority's kind begin (prioView and on), above its turn.
	classShift = 56
	// distBits is how many bits of a view priority hold the distance.
	distBits = 20
	// maxTurn is the last turn a view priority can tell apart: later ones share it.
	maxTurn = 1<<(classShift-1-distBits) - 1
)

// viewPriority is prioView for a chunk dist2 (squared chunks) from a player whose view has
// turn turn (see viewTurn): earlier turns first, and in a turn the nearer chunk.
func viewPriority(turn, dist2 int64) priority { return prioView - behind(turn, dist2) }

// zonePriority is viewPriority for a chunk a simulation zone holds (see Viewer.zonePriority).
func zonePriority(turn, dist2 int64) priority { return prioZone - behind(turn, dist2) }

// behind is how far below the most urgent of its kind a chunk of turn turn and distance dist2 is.
func behind(turn, dist2 int64) priority {
	return priority(min(turn, maxTurn)<<distBits + min(max(dist2, 0), 1<<distBits-1))
}

// noPriority is below every other: that of a chain without jobs.
const noPriority priority = -1 << 62

// savesPerJob is how many saves may run for each load or other job that waits behind them. A chunk
// flown over is saved twice, when it was made and as it unloads: twice that keeps the copies from
// piling up, while a burst, such as every chunk changed at once or many players leaving, holds
// each load up for no more than these few.
const savesPerJob = 4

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
	// idx is its place in its heap (pool.heapOf), -1 when in none; seq when it
	// entered it.
	idx int
	seq uint64
}

type poolJob struct {
	// fn runs the job.
	fn   func()
	prio priority
	// load is the load of a chunk the job is, whose priority follows the players (reorder) and
	// which goes when nobody waits for it any more (cancel). Nil for any other job.
	load *chunkLoad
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
	p.cond, p.done = sync.NewCond(&p.mu), sync.NewCond(&p.mu)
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
	p.queue(pos, poolJob{fn: job, prio: prio})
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
	if prio > c.prio {
		p.moveLocked(c, prio)
	}
}

// heapOf is the heap a chain of priority prio waits in.
func (p *pool) heapOf(prio priority) *chainHeap {
	if prio == prioSave {
		return &p.saves
	}
	return &p.ready
}

// moveLocked gives c the priority prio, and the place in the queue that goes with it.
func (p *pool) moveLocked(c *chain, prio priority) {
	from, to := p.heapOf(c.prio), p.heapOf(prio)
	switch {
	case c.idx < 0:
		c.prio = prio
	case from == to:
		c.prio = prio
		heap.Fix(from, c.idx)
	default:
		heap.Remove(from, c.idx)
		c.prio = prio
		p.push(c)
	}
}

// has reports whether a job for the chunk at pos is queued or running.
func (p *pool) has(pos mcdb.ChunkPos) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.chains[pos]
	return ok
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
		for i := range c.jobs {
			if c.jobs[i].load != nil {
				c.jobs[i].prio = o.prio
			}
		}
		p.settleLocked(c)
	}
}

// settleLocked puts c, which has jobs, where the most urgent of them belongs.
func (p *pool) settleLocked(c *chain) {
	top := noPriority
	for i := range c.jobs {
		top = max(top, c.jobs[i].prio)
	}
	if top != c.prio {
		p.moveLocked(c, top)
	}
}

// cancel takes the queued loads of the chunk at pos that are over out of the queue, its other
// jobs stay. False if there was none: a load a worker has begun is no longer queued.
func (p *pool) cancel(pos mcdb.ChunkPos, over func(*chunkLoad) bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, ok := p.chains[pos]
	if !ok {
		return false
	}
	n := len(c.jobs)
	c.jobs = slices.DeleteFunc(c.jobs, func(j poolJob) bool { return j.load != nil && over(j.load) })
	switch {
	case len(c.jobs) == n:
		return false
	case len(c.jobs) > 0:
		p.settleLocked(c)
	case !c.busy: // or the worker on it forgets it (finished)
		heap.Remove(p.heapOf(c.prio), c.idx)
		p.forget(c)
	}
	return true
}

func (p *pool) newChain(pos mcdb.ChunkPos) *chain {
	var c *chain
	if n := len(p.spare); n > 0 {
		c, p.spare = p.spare[n-1], p.spare[:n-1]
	} else {
		c = &chain{}
	}
	*c = chain{pos: pos, jobs: c.jobs[:0], prio: noPriority, idx: -1}
	p.chains[pos] = c
	return c
}

func (p *pool) push(c *chain) {
	p.seq++
	c.seq = p.seq
	heap.Push(p.heapOf(c.prio), c)
	if c.prio != prioSave {
		p.fifo = append(p.fifo, fifoEntry{c: c, seq: c.seq})
	}
}

// queued is how many chains wait to run.
func (p *pool) queued() int { return p.ready.Len() + p.saves.Len() }

// next takes the chain to run next. Under p.mu, with one queued.
func (p *pool) next() *chain {
	// A save is no turn: the loads it runs before would lose more of theirs to the oldest one.
	if p.saves.Len() > 0 && (p.ready.Len() == 0 || p.ready[0].prio < prioSave && p.savesRun < savesPerJob) {
		p.savesRun++
		c, _ := heap.Pop(&p.saves).(*chain)
		return c
	}
	p.savesRun = 0
	p.picks++
	if p.picks%oldestEvery == 0 {
		for len(p.fifo) > 0 {
			f := p.fifo[0]
			p.fifo[0] = fifoEntry{}
			p.fifo = p.fifo[1:]
			if f.c.idx >= 0 && f.c.seq == f.seq {
				heap.Remove(&p.ready, f.c.idx)
				return f.c
			}
		}
	}
	c, _ := heap.Pop(&p.ready).(*chain)
	if len(p.fifo) > 4*p.ready.Len()+64 {
		p.compactFifo()
	}
	return c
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
		for p.queued() == 0 && (!p.closed || !p.idleLocked()) {
			p.cond.Wait()
		}
		if p.queued() == 0 {
			p.cond.Broadcast()
			return
		}
		c := p.next()
		c.busy = true
		job := c.jobs[0]
		c.jobs[0] = poolJob{}
		c.jobs = c.jobs[1:]
		p.mu.Unlock()
		job.fn()
		p.mu.Lock()
		c.busy = false
		p.finished(c)
	}
}

// finished puts a chain with jobs left back in the queue, or forgets it.
func (p *pool) finished(c *chain) {
	if len(c.jobs) == 0 {
		p.forget(c)
		return
	}
	p.settleLocked(c)
	p.push(c)
	p.cond.Signal()
}

// forget drops c, which has no jobs left and is not in the queue.
func (p *pool) forget(c *chain) {
	delete(p.chains, c.pos)
	c.jobs = c.jobs[:0]
	p.spare = append(p.spare, c)
	if !p.idleLocked() {
		return
	}
	p.done.Broadcast()
	if p.closed {
		p.cond.Broadcast()
	}
}

// quiet waits until no job is queued or running.
func (p *pool) quiet() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for !p.idleLocked() {
		p.done.Wait()
	}
}

// still reports whether no job is queued or running.
func (p *pool) still() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.idleLocked()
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

// chunkLoad is one load of a chunk, from the time it is asked for until the chunk arrives. A
// player who flies passes chunks faster than they can be generated: the load of a chunk nobody
// waits for any more is taken out of the queue (cancel), or the workers would make everything
// the player ever passed, and it would stand in the way of the chunks others wait for.
type chunkLoad struct {
	// whole is that a region holds the chunk (Region.loading). Otherwise it is only made as far as
	// players are shown it.
	whole bool
}

// cancelLoad takes l, whose chunk at pos the region holds no more, out of the queue. A player who
// only sees the chunk still gets it. A load a worker has begun goes on, and stays in Region.loading:
// its chunk is used if it is held again by then. Runs: owner.
func (r *Region) cancelLoad(pos mcdb.ChunkPos, l *chunkLoad) {
	if !r.d.pool.cancel(pos, func(o *chunkLoad) bool { return o == l }) {
		return
	}
	delete(r.loading, pos)
	if r.d.wanted(pos) {
		r.d.poolLoad(pos, prioView, nil)
	}
}
