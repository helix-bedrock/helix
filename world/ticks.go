package world

import (
	"math"
	"slices"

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

// blockType returns the type of block, the second half of a tick's key.
func (r *Region) blockType(block uint32) uint32 {
	typ, _ := r.d.conf.Blocks.Type(block)
	return typ
}

// chunkTicks is a chunk's tick queues on their way from the worker that builds them to the
// region that takes the chunk.
type chunkTicks struct{ pending, random, operator tickQueue }

// buildTicks returns the tick queues of the chunk at pos from its column, leaving out ticks
// outside the chunk. The saved ticking queue holds those of operator blocks too: they go to
// the operator queue (a backlog stays where it is). Runs: a worker, as a backlog takes longer than a
// tick has.
func (d *Dimension) buildTicks(pos mcdb.ChunkPos, col *chunk.Column) *chunkTicks {
	typeOf := func(block uint32) uint32 {
		typ, _ := d.conf.Blocks.Type(block)
		return typ
	}
	inside := func(p cube.Pos) bool {
		return p[0]>>4 == int(pos[0]) && p[2]>>4 == int(pos[1]) && p[1] >= d.r[0] && p[1] <= d.r[1]
	}
	t := &chunkTicks{}
	pending, operator := d.splitOperator(col.ScheduledBlocks)
	t.pending.load(pending, col.Tick, typeOf, inside)
	t.operator.load(operator, col.Tick, typeOf, inside)
	t.random.load(col.RandomTicks, col.RandomTick, typeOf, inside)
	return t
}

// splitOperator parts saved ticking-queue ticks into the rest and those of operator blocks
// (Config.OperatorTicks), in the order saved. ticks itself comes back when it has none of the
// latter.
func (d *Dimension) splitOperator(ticks []chunk.ScheduledBlockUpdate) (rest, operator []chunk.ScheduledBlockUpdate) {
	isOperator := func(t chunk.ScheduledBlockUpdate) bool {
		return t.Backlog == nil && d.flagged(t.Block, d.conf.OperatorTicks)
	}
	if !slices.ContainsFunc(ticks, isOperator) {
		return ticks, nil
	}
	rest = make([]chunk.ScheduledBlockUpdate, 0, len(ticks))
	for _, t := range ticks {
		if isOperator(t) {
			operator = append(operator, t)
		} else {
			rest = append(rest, t)
		}
	}
	return rest, operator
}

// pending is the ticking queue of c that block's ticks wait on: the operator queue or the rest's.
func (r *Region) pending(c *Chunk, block uint32) *tickQueue {
	if r.d.flagged(block, r.d.conf.OperatorTicks) {
		return &c.operatorTicks
	}
	return &c.ticks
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
	return ok && (r.pending(c, block).has(r, pos, block) || c.randomTicks.has(r, pos, block))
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
		q := r.pending(c, b)
		if at, ok := q.earliest(pos, r.blockType(b)); ok {
			dst = append(dst, int32(max(at-q.clock, 0))) //nolint:gosec // a tick delay fits int32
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
	if r.pending(c, block).cancel(pos, r.blockType(block)) {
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
	q := r.pending(c, block)
	return q.waitsAt(pos, r.blockType(block), q.clock+int64(delay))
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
	q := r.pending(c, block)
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
		c.operatorTicks.shift(n)
	}
}

// runQueue runs the ticks of q due at now, at most maxQueuedTicks, in
// order. A tick whose neighbourhood is not loaded is put back for the next
// tick. It reports whether any tick ran.
func (r *Region) runQueue(c *Chunk, q *tickQueue, now int64) (ran bool) {
	if q.clock == now {
		return false
	}
	q.clock = now
	r.due = q.due(r.due[:0], now, maxQueuedTicks)
	if len(r.due) == 0 {
		return false
	}
	c.ticksDirty = true
	around := r.loadedAround(c.pos)
	for _, t := range r.due {
		if !tickNeighboursLoaded(around, c.pos, t.pos) {
			q.putBack(t)
			continue
		}
		q.drop(t)
		r.firstTick = c.firstPasses > 0
		r.queuedTick(t.pos, t.block)
		ran = true
	}
	r.firstTick = false
	return ran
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
		c.firstPasses = maxFirstPasses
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
	ran := r.runQueue(c, &c.ticks, now)
	// Operator blocks run after the rest, with a limit of their own.
	ran = r.runQueue(c, &c.operatorTicks, now) || ran
	c.countFirstPass(ran)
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

// maxFirstPasses is how many times BDS runs a new chunk's tick queue in its first tick.
const maxFirstPasses = 200

// countFirstPass ends the first ticks of c once its tick queue has nothing waiting, or after
// maxFirstPasses runs of it that did something, as ran says of the last.
func (c *Chunk) countFirstPass(ran bool) {
	switch {
	case c.firstPasses == 0:
	case c.ticks.size() == 0 && c.operatorTicks.size() == 0:
		c.firstPasses = 0
	case ran:
		c.firstPasses--
	}
}

// InFirstTicks reports whether what happens at pos right now comes from a tick generation queued,
// or one that led to, in a chunk that still works those off. BDS does all of that at once as a
// chunk first ticks, and holds back what it would set off: lava lights no fire and no block
// starts to fall. Here it takes a while, in which what players do goes on as ever. Runs: owner of
// the chunk.
func (r *Region) InFirstTicks(pos cube.Pos) bool {
	if !r.firstTick {
		return false
	}
	c, ok := r.chunks[chunkAt(pos)]
	return ok && c.firstPasses > 0
}

// NotFirstTick says that the queued tick now running does not come from generation, so what it
// sets off is not held back (InFirstTicks). Runs: owner.
func (r *Region) NotFirstTick() { r.firstTick = false }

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
			for _, q := range [...]*tickQueue{&c.ticks, &c.operatorTicks, &c.randomTicks} {
				q.each(func(p cube.Pos, block uint32, time int64) {
					if p[0] >= lo[0] && p[0] <= hi[0] && p[1] >= lo[1] && p[1] <= hi[1] && p[2] >= lo[2] && p[2] <= hi[2] {
						fn(p, block, max(time-q.clock, 0))
					}
				})
			}
		}
	}
}
