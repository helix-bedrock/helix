package world

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// sectionPos is a section's position: a square of 1<<SectionShift chunks a
// side. Regions are made of sections (RFC 0002, "Sections and regions").
type sectionPos [2]int32

type regionState uint8

const (
	stateReady regionState = iota
	stateTicking
	// stateParked waits, without ticking, to merge with a region that is
	// ticking, or for a parked region to take it.
	stateParked
	stateDead
	// stateCrashed is after a tick that panicked: the region never ticks nor merges again and
	// only waits for Close to save it (crash.go).
	stateCrashed
)

// Region is a group of sections close together that ticks on its own, in
// parallel with other regions (RFC 0002). It owns the chunks it holds and
// the viewers standing in it. Regions merge when they come within
// MergeDistance sections of each other and split when their sections no
// longer touch, between ticks only.
type Region struct {
	d   *Dimension
	id  uint64
	seq uint64
	// ticking is set while the region's tick runs, for owner checks.
	ticking atomic.Bool
	// gate is the region's place in the world's ticks (tickstate.go); simTick is the world tick
	// this region tick simulates, and simulating whether it simulates at all (false while
	// frozen). Both set at each tick's start (advance).
	gate       SimGate
	simTick    int64
	simulating bool
	// simulated is simulating of the tick before, to tell when the simulation stops.
	simulated bool
	// parallel is set while a Parallel phase runs, when reads must not write; job is that
	// phase, reused.
	parallel atomic.Bool
	job      parallelJob
	// thinkers are the entities with a Physics, Publish or Think this tick, and physicsFn,
	// publishFn and thinkFn run one's (made once, so the phases allocate nothing).
	thinkers  []*Entity
	physicsFn func(i int)
	publishFn func(i int)
	thinkFn   func(i int)
	// seers are the players for the visibility and movement phases, visR2 and visN the view
	// disc, visFn and fanFn those phases' per-player parts.
	seers        []*Entity
	visR2, visN  int32
	visFn, fanFn func(i int)
	// fanout is set while the movement phase builds moves: Send and SendTo then queue in
	// outbox, sent to each player after.
	fanout bool
	outbox []outItem
	// raw encodes each outbox packet once for every player, into rawArena (rawEnds where
	// each one stops), reused tick after tick.
	raw      *packet.RawWriter
	rawArena []byte
	rawEnds  []int
	// plans and planned are this tick's random tick plans (randomplan.go); planFn draws one.
	plans   []chunkPlan
	planned []plannedTick
	planFn  func(i int)
	// viewPlanFn is planViewer, made once.
	viewPlanFn func(i int)
	// lightClusters, lightCells and lightSky are the relight split up by distance
	// (lightparallel.go); lightFn relights one cluster.
	lightClusters []lightCluster
	lightCells    map[[2]int32]int
	lightOrder    [][2]int32
	lightSky      bool
	lightFn       func(i int)
	// packetViewers are the players sendChunkPackets goes through, packetFn their part.
	packetViewers []*Viewer
	packetFn      func(i int)

	// Guarded by d.mu. sections, added, reshaped and contested are also
	// changed by the region's own tick, under d.mu.
	state    regionState
	next     time.Time
	sections map[sectionPos]struct{}
	// added are sections claimed since the last tick ended.
	added []sectionPos
	// reshaped means sections were added or given up: the region may need
	// to split.
	reshaped bool
	// contested means the region holds chunks in a section another region
	// owns: the two must merge.
	contested bool
	info      RegionInfo
	lastWarn  time.Time
	// meter times the region's ticks for TPS and MSPT.
	meter TickMeter
	// phases is how long each part of the last tick took, for the over-budget warning.
	phases tickPhases
	// phaseRec is the record of the last ticks' parts, nil unless PhaseTimes was asked
	// lately (phases.go).
	phaseRec *phaseRecord
	// late is drain's scratch list of the work it leaves for the next tick.
	late []entry

	// seenNext is the entity publishEntity writes down.
	seenNext Seen
	inMu     sync.Mutex
	in       []entry
	run      []entry

	// Owned by the region's tick, and by the dimension while it does not
	// tick.
	chunks map[mcdb.ChunkPos]*Chunk
	// chunkDrops counts the chunks taken out of chunks, so a ChunkCache knows its chunk may
	// be gone.
	chunkDrops uint64
	// light is the working space for relighting.
	light *lightWork
	// blocks is the chunk chunkAt found last, for the owner's reads outside Parallel: block
	// reads come in runs close together (a liquid tick reads the cells around one block).
	blocks ChunkCache
	// missed are the chunks reached this tick that were not loaded (Reach), for holdTouched;
	// reused.
	missed       []mcdb.ChunkPos
	holds        map[mcdb.ChunkPos]int
	sectionHolds map[sectionPos]int
	// loading is the load the region waits for at a chunk. A load of a section given up
	// meanwhile is forgotten: its chunk may find no region to go to.
	loading  map[mcdb.ChunkPos]*chunkLoad
	awaiting map[mcdb.ChunkPos][]func(*Region)
	viewers  []*Viewer
	entities []*Entity // ordered by runtime ID
	// players are the entities of entities that are shown others (players), in the same
	// order: kept up to date as entities come and go (insertEntity, syncPlayers), so finding
	// who sees an entity walks only the players, however many entities the region holds.
	players []*Entity
	byChunk map[mcdb.ChunkPos][]*Entity
	// actorsByChunk are the entities of byChunk added with EntityConfig.Actor, in the same
	// order.
	actorsByChunk map[mcdb.ChunkPos]*actorList
	// blockWrites counts the blocks set in the region (BlockWrites).
	blockWrites uint64
	// leaving are the entities that moved out of the region's sections this
	// tick, handed off at its end.
	leaving []*Entity
	// strays are the entities kept in a chunk that does not tick although something moved
	// them out of it (settleStrays).
	strays []*Entity
	// crossing are the entities, players' aside, that moved to another chunk and are not in
	// its lists yet (settleCrossings).
	crossing []*Entity
	// listsHeld is set while chunks and entities tick, when such moves wait in crossing.
	listsHeld bool
	// sweeping is set while the removed entities are taken out of the region's list: what their
	// removal adds waits for the queue (takesNow).
	sweeping bool
	// addsWait is set while in may hold entities to add, so a chunk's tick looks through it only
	// then. Set under inMu.
	addsWait atomic.Bool
	// source is what acts now, addsNew is set while in may hold entities not tied to what added
	// them, and addsAt is tieAdds' scratch list (ties.go).
	source  tieSource
	addsNew atomic.Bool
	addsAt  []*Chunk
	// unloading is the chunk release saves for the last time.
	unloading *Chunk
	// chunkTurn counts the chunks ticked, so an entity a block's tick adds is told from work
	// queued before that chunk's turn (takeAdds).
	chunkTurn atomic.Uint64
	// adding is takeAdds' scratch list.
	adding []*Entity
	// flying are the entities with a Flight that tick this tick, in the order the chunks marked
	// them (markActors); reused, empty between ticks.
	flying []*Entity
	// ticked is how many of its entities ticked in its last tick, in Scheduler.ticked.
	ticked atomic.Int64
	// tickets are the ticket holds in the region's sections, by ticket.
	tickets []ticketHold
	// lcg is BDS's random tick position generator, one per region so
	// regions tick in parallel; due is reused by runQueue.
	lcg uint32
	due []scheduledTick
	// shuffleState is the splitmix64 state that shuffles each chunk's block entities
	// before they tick and the order chunks tick in (shuffleZone), standing in for BDS's level random (one per region, so regions
	// tick in parallel); shuffled is the reused list of them in that order.
	shuffleState uint64
	shuffled     []shuffledTicker
	ticks        uint64
	// chunkPackets are the packets for the players who have a chunk, block
	// changes among them, sent at the end of the tick.
	chunkPackets []chunkPacket
	// encodes are the chunks whose network form is made from their state at the end of this
	// tick (startEncodes).
	encodes []*Chunk
	// locals is the working state systems keep on the region (Local), one entry per
	// system key. A handful of systems use it, so a scan beats hashing an interface key.
	locals []regionLocal
	// updateDepth is how many UpdateNeighbours calls are running inside each other, and
	// deferred the positions whose neighbours wait to be told because the chain got too deep.
	updateDepth int
	deferred    []cube.Pos
}

// RegionInfo describes a region, as of the end of its last tick.
type RegionInfo struct {
	ID       uint64
	Sections int
	Chunks   int
	Viewers  int
	LastTick time.Duration
	// TPS is the region's ticks per second over its last 5 seconds (Region.TPS), MSPT the
	// mean time those ticks took.
	TPS  float64
	MSPT time.Duration
}

// entry is work queued for a region's next tick. Work for a chunk position
// or a viewer follows them when regions merge and split.
type entry struct {
	fn  func(*Region)
	pos mcdb.ChunkPos
	at  bool
	// load runs fn once the chunk at pos is loaded (RunAt), loading it if needed.
	load bool
	v    *Viewer
	// every goes to each region a split makes, as well as staying.
	every bool
	// arrival is a loaded chunk joining the region, which drain spreads over ticks.
	arrival bool
	// add is an entity new to the world to put in the region (Dimension.Add), in place of fn; tied
	// is set once its chunk is tied to what added it (Region.tieAdds).
	add  *Entity
	tied bool
	// pass is add's passage to a chunk that was not loaded (ties.go), nil for none.
	pass *passage
	// turn is the region's chunkTurn when it was queued.
	turn uint64
}

// ID returns the region's ID, unique within its dimension. Runs: anywhere.
func (r *Region) ID() uint64 { return r.id }

// Dimension returns the region's dimension. Runs: anywhere.
func (r *Region) Dimension() *Dimension { return r.d }

const (
	// maxUpdateDepth is how many UpdateNeighbours calls may run inside each other before the
	// next waits: twice the height of the tallest dimension, far above any vanilla chain, and a
	// few megabytes of stack.
	maxUpdateDepth = 1024
	// maxDeferredUpdates is how many waiting positions one outermost call works through before
	// it gives up on a chain that never ends.
	maxDeferredUpdates = 1 << 20
)

// runDeferred tells the neighbours of the positions that waited, last first, so the chain goes
// on depth first as it would have. Each may go maxUpdateDepth deep again.
func (r *Region) runDeferred(t BlockTicker) {
	for n := 0; len(r.deferred) > 0; n++ {
		if n == maxDeferredUpdates {
			r.d.log.Warn("neighbour updates: a chain that does not end was stopped", "region", r.id, "left", len(r.deferred))
			clear(r.deferred)
			r.deferred = r.deferred[:0]
			break
		}
		last := len(r.deferred) - 1
		pos := r.deferred[last]
		r.deferred = r.deferred[:last]
		r.notifyNeighbours(t, pos)
	}
	if cap(r.deferred) > maxUpdateDepth {
		r.deferred = nil
	}
}

// Local returns the value systems keep on the region under key, made with
// newFn the first time. It is for working state of a system that runs on
// region ticks, which run one at a time per region; it is not saved, and
// regions that merge or split start with none. Runs: owner.
func (r *Region) Local(key any, newFn func() any) any {
	for i := range r.locals {
		if r.locals[i].key == key {
			return r.locals[i].value
		}
	}
	v := newFn()
	r.locals = append(r.locals, regionLocal{key: key, value: v})
	return v
}

// regionLocal is one system's working state on a region (Region.Local).
type regionLocal struct {
	// key is the system's own key, compared with ==.
	key any
	// value is what the system's newFn made the first time.
	value any
}

func (r *Region) chunkAt(pos cube.Pos) (*Chunk, bool) {
	if pos[1] < r.d.r[0] || pos[1] > r.d.r[1] {
		return nil, false
	}
	if !r.parallel.Load() {
		return r.cachedChunk(&r.blocks, pos[0], pos[2])
	}
	// Many goroutines read at once: no cache.
	if !r.ticking.Load() {
		return nil, false
	}
	c, ok := r.chunks[mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)}] //nolint:gosec // block X and Z fit int32 chunks
	return c, ok
}

// post queues e for the region's next tick.
func (r *Region) post(e entry) {
	r.inMu.Lock()
	e.turn = r.chunkTurn.Load()
	r.in = append(r.in, e)
	if e.add != nil {
		r.addsWait.Store(true)
		r.addsNew.Store(true)
	}
	r.inMu.Unlock()
}

// tick runs one tick, in BDS's order where it decides a result: queued work and player
// input (BDS handles packets before its level tick), the view and chunk sending, then the
// chunks' block ticks and block entities, then the entities, then the circuits (BDS ticks
// chunks, then actors, then evaluates redstone). Then what players see (BDS's order:
// entities entering and leaving view, then movement), one flush per player, saving, and
// handing the entities that left to their new region. While the world's ticks are frozen
// (Scheduler.Freeze) the chunks, the entities that are not players and the circuits are left
// out; everything else runs, so players still move, build and are sent what changes.
func (r *Region) tick() {
	t := &r.phases
	t.start()
	r.ticks++
	// Frozen ticks simulate nothing: the region still ticks for its players.
	r.advance()
	r.drain()
	t.mark(PhaseDrain)
	r.tickPlayers()
	t.mark(PhasePlayers)
	r.planViewers()
	r.viewers = slices.DeleteFunc(r.viewers, func(v *Viewer) bool { return !r.updateViewer(v) })
	t.mark(PhaseViewers)
	r.takeAdds(mcdb.ChunkPos{}, true)
	r.listsHeld = true
	if r.simulating {
		r.tickBlocks()
	}
	t.mark(PhaseBlocks)
	if r.simulating != r.simulated {
		r.simulated = r.simulating
		if !r.simulating {
			r.stillEntities()
		}
	}
	// Frozen, only what a player rides ticks (KeepTicking); removed entities still go.
	r.tickActors()
	t.mark(PhaseEntities)
	if rt, ok := r.d.conf.Ticker.(RegionTicker); ok && r.simulating {
		rt.AfterEntities(r)
	}
	r.settleCrossings()
	t.mark(PhaseCircuits)
	r.flushLight()
	t.mark(PhaseLight)
	r.sendChunkPackets()
	r.startEncodes()
	t.mark(PhaseChunks)
	r.updateVisibility()
	r.sendMovement()
	t.mark(PhaseMovement)
	for _, v := range r.viewers {
		if v.unflushed {
			v.unflushed = false
			v.flush()
		}
	}
	t.mark(PhaseFlush)
	r.holdTouched()
	r.saveRound()
	r.coolRound()
	t.mark(PhaseSave)
	r.flushLight()
	r.publishSeen()
	r.handOff()
	t.mark(PhaseHandOff)
	if r.phaseRec != nil {
		r.recordPhases()
	}
}

// drain runs the work queued for this tick. It reuses its buffers.
func (r *Region) drain() {
	r.inMu.Lock()
	r.run, r.in = r.in, r.run[:0]
	r.addsWait.Store(false)
	r.inMu.Unlock()
	start := time.Now()
	late := r.late[:0]
	for i := range r.run {
		e := r.run[i]
		r.run[i] = entry{}
		if e.fn == nil && e.add == nil {
			continue // its chunk unloaded meanwhile (joinAdds)
		}
		// Once joining chunks has used the tick's share, the chunks left join next tick, and so
		// does any later work at their positions, so it still finds them joined.
		if (e.arrival || e.at && r.lateAt(late, e.pos)) && time.Since(start) > arriveBudget {
			late = append(late, e)
			continue
		}
		switch {
		case e.add != nil && r.chunks[e.pos] != nil:
			r.addNew(e.add, true)
			r.arrived(e.pos, e.pass)
		case e.add != nil:
			r.runAt(e.pos, func(o *Region) {
				o.addNew(e.add, true)
				o.arrived(e.pos, e.pass)
			})
		case e.load:
			r.runAt(e.pos, e.fn)
		default:
			e.fn(r)
		}
	}
	r.run, r.late = r.run[:0], late[:0]
	if len(late) == 0 {
		return
	}
	r.inMu.Lock()
	r.in = append(append(r.run[:0:0], late...), r.in...)
	r.addsWait.Store(true)
	r.inMu.Unlock()
	clear(late)
}

// lateAt reports a chunk arrival at pos among the work left for the next tick.
func (r *Region) lateAt(late []entry, pos mcdb.ChunkPos) bool {
	for _, e := range late {
		if e.arrival && e.pos == pos {
			return true
		}
	}
	return false
}

// arriveBudget is how long one tick spends joining loaded chunks before leaving the rest for
// the next: a burst of loads, such as a player joining, otherwise stalls one tick for all.
const arriveBudget = 10 * time.Millisecond

// owns reports whether the chunk at pos is in one of the region's sections.
func (r *Region) owns(pos mcdb.ChunkPos) bool {
	_, ok := r.sections[r.d.sectionOf(pos)]
	return ok
}

// hold keeps the chunk at pos loaded, claiming its section.
func (r *Region) hold(pos mcdb.ChunkPos) { r.holdAs(pos, prioNeeded) }

// holdAs is hold with its load at least prio urgent.
func (r *Region) holdAs(pos mcdb.ChunkPos, prio priority) {
	r.holds[pos]++
	if r.holds[pos] > 1 {
		if r.loading[pos] != nil {
			r.d.pool.raise(pos, prio)
		}
		return
	}
	s := r.d.sectionOf(pos)
	r.sectionHolds[s]++
	if r.sectionHolds[s] == 1 {
		r.d.mu.Lock()
		r.d.claim(r, s)
		r.d.mu.Unlock()
	}
	r.request(pos, prio)
}

// release drops a hold; the last one unloads the chunk, saving it first if
// it changed, and gives up the section once nothing in it is held.
func (r *Region) release(pos mcdb.ChunkPos) {
	n, ok := r.holds[pos]
	if !ok {
		return
	}
	if n > 1 {
		r.holds[pos] = n - 1
		return
	}
	if _, ok := r.chunks[pos]; ok && r.nearGlobal(pos) && r.d.areas.keep(r, pos) {
		// A declared area (a map's, a spawn point's) takes the chunk over: BDS loads those, so
		// a player's thrown pearl keeps flying there and reads the blocks around it.
		r.holds[pos]--
		return
	}
	if _, ok := r.chunks[pos]; ok {
		r.joinAdds(pos)
		// Heard before it is saved, so what the hook changes is saved with it.
		r.chunkUnloading(pos)
	}
	delete(r.holds, pos)
	if l := r.loading[pos]; l != nil {
		r.cancelLoad(pos, l)
	}
	if c, ok := r.chunks[pos]; ok {
		resting := r.restEntities(pos)
		r.unloading = c
		r.save(c, true, true)
		r.unloading = nil
		r.d.keepUnstored(c)
		r.unloadChunkEntities(pos)
		if resting {
			r.restDone(pos)
		}
		delete(r.chunks, pos)
		c.r = nil
		c.ticks.release()
		c.randomTicks.release()
		r.chunkDrops++
		if c.col.Finalisation == chunk.FinalisationNeedsPopulation {
			// Never ticked: its first tick works its structure mobs out again, so the
			// generator does not keep them meanwhile.
			r.d.GeneratedMobs(pos)
		}
	}
	s := r.d.sectionOf(pos)
	if r.sectionHolds[s] > 1 {
		r.sectionHolds[s]--
		return
	}
	delete(r.sectionHolds, s)
	if _, ok := r.sections[s]; ok {
		// Those still queued were cancelled when their chunks were let go.
		maps.DeleteFunc(r.loading, func(pos mcdb.ChunkPos, _ *chunkLoad) bool { return r.d.sectionOf(pos) == s })
		r.d.mu.Lock()
		delete(r.d.sections, s)
		delete(r.sections, s)
		r.reshaped = true
		r.d.mu.Unlock()
	}
}

// request loads a held chunk of an owned section, prio urgent, if it is not loaded or
// loading. A chunk in a section another region owns waits for the merge.
func (r *Region) request(pos mcdb.ChunkPos, prio priority) {
	if _, ok := r.chunks[pos]; ok || !r.owns(pos) {
		return
	}
	if r.loading[pos] != nil {
		r.d.pool.raise(pos, prio)
		return
	}
	r.startLoad(pos, prio)
}

// startLoad has a worker load the chunk at pos for the region.
func (r *Region) startLoad(pos mcdb.ChunkPos, prio priority) {
	l := &chunkLoad{whole: true}
	r.loading[pos] = l
	r.d.poolLoad(pos, prio, l)
}

// requestMissing requests every held chunk not loaded, after the region
// took over sections.
func (r *Region) requestMissing() {
	for pos := range r.holds {
		r.request(pos, prioNeeded)
	}
}

// chunkArrival is how a chunk a worker loaded came: discard keeps it out of the store, and
// generated is a chunk made, not read from the store. unsaved is the copy it was loaded from
// when the store did not take it as it unloaded (unsaved.go).
type chunkArrival struct {
	load               *chunkLoad // the load it came with (Region.loading)
	discard, generated bool
	unsaved            *unsavedChunk
	// ticks are its tick queues, the region's from here on.
	ticks *chunkTicks
	// net are its block entities as the client gets them (Chunk.loadedNet).
	net []netEntity
}

// arrive takes a chunk a worker loaded. nc is its network form, nil if no player waits for it.
func (r *Region) arrive(pos mcdb.ChunkPos, col *chunk.Column, nc *NetChunk, how chunkArrival, light *chunkLight, settle []chunk.ScheduledBlockUpdate, live []loadedBlockEntity) {
	if r.loading[pos] != how.load {
		// Asked for before the section was given up: it may be older than what was saved since,
		// and another load is under way if the chunk is held again.
		return
	}
	delete(r.loading, pos)
	if _, ok := r.chunks[pos]; ok || r.holds[pos] == 0 || !r.owns(pos) {
		return
	}
	c := &Chunk{d: r.d, r: r, pos: pos, col: col, net: weak.Make(nc), loadedNet: how.net, discard: how.discard, tickedAt: neverTicked, plannedAt: -1, light: light, settle: settle}
	if how.unsaved != nil {
		c.dirty = true
		r.d.forgetUnsaved(pos, how.unsaved)
	}
	c.border = borderBits(col.Extra[borderTag])
	c.ticks, c.randomTicks = how.ticks.pending, how.ticks.random
	c.ticks.rebase(r.CurrentTick())
	if _, ok := r.d.conf.Generator.(MobRestorer); ok && !how.generated && col.Finalisation == chunk.FinalisationNeedsPopulation {
		c.mobs = mobsLost
	}
	r.chunks[pos] = c
	r.joinLight(c)
	resting := r.restWaking(pos)
	if c.asleep = r.arrivesAsleep(pos); c.asleep {
		// It may never tick to be saved for that: kept as made, as one only seen is (loadView).
		c.dirty = c.dirty || how.generated
	} else {
		c.savedLive = r.loadEntities(c)
	}
	if resting != nil {
		r.restWoke(pos, resting)
	}
	r.loadBlockEntities(c, live)
	fns := r.awaiting[pos]
	delete(r.awaiting, pos)
	for _, fn := range fns {
		fn(r)
	}
	if rt, ok := r.d.conf.Ticker.(RegionTicker); ok {
		rt.ChunkArrived(r, pos)
	}
	r.chunkLoaded(pos, how.generated)
	// The holds the waiting work took go last, so the chunk is set up and heard before
	// they can unload it.
	for range fns {
		r.release(pos)
	}
}

// runAt runs fn once the chunk at pos is loaded here. The saved entities of a chunk beside a
// simulation zone may still wait to come into the world (edge.go).
func (r *Region) runAt(pos mcdb.ChunkPos, fn func(*Region)) {
	if _, ok := r.chunks[pos]; ok {
		fn(r)
		return
	}
	r.awaiting[pos] = append(r.awaiting[pos], fn)
	r.hold(pos)
}

// produce makes the encoded chunk at pos for players waiting for it, prio
// urgent. A chunk the region holds is loaded whole; one only shown is read as
// far as its network form needs (loadView).
func (r *Region) produce(pos mcdb.ChunkPos, prio priority) {
	if c, ok := r.chunks[pos]; ok {
		if nc := c.net.Value(); nc != nil {
			r.publishNet(pos, nc)
		} else {
			r.encode(c)
		}
		return
	}
	if r.loading[pos] != nil {
		r.d.pool.raise(pos, prio)
		return
	}
	if r.holds[pos] > 0 && r.owns(pos) {
		r.startLoad(pos, prioNeeded)
		return
	}
	r.d.poolLoad(pos, prio, nil)
}

// DefaultAutoSaveTicks is Config.AutoSaveTicks when it is 0: 30 seconds.
const DefaultAutoSaveTicks = 600

// saveRound is the tick's save: every chunk whose blocks changed, and the chunks whose
// turn of the auto-save interval this is with their entities and tick queues too.
func (r *Region) saveRound() {
	every := r.d.conf.AutoSaveTicks
	if every == 0 {
		every = DefaultAutoSaveTicks
	}
	for _, c := range r.chunks {
		full := every > 0 && (r.ticks+autoSavePhase(c.pos))%uint64(every) == 0
		r.save(c, full, false)
	}
}

// autoSavePhase spreads chunks over the auto-save interval by their position.
func autoSavePhase(pos mcdb.ChunkPos) uint64 {
	return uint64(uint32(pos[0])*autoSaveSpreadX + uint32(pos[1])) //nolint:gosec // a hash, wrapping is fine
}

// autoSaveSpreadX keeps neighbouring rows of chunks apart in the interval.
const autoSaveSpreadX = 31

const (
	// DefaultSaveDelayTicks is Config.SaveDelayTicks when it is 0: 5 seconds.
	DefaultSaveDelayTicks = 100
	// saveCostShare is how many times its last save's time a chunk waits before the
	// next, so saving one chunk takes at most about 1/saveCostShare of a worker: a
	// chunk of chests stuffed with books, moved by pistons, is hundreds of megabytes
	// each save, and saving it every few seconds would keep the disk and a core busy.
	saveCostShare = 100
	// maxSaveDelayTicks caps how long the slowest chunk waits: 10 minutes.
	maxSaveDelayTicks = 12000
	// tickNanos is one tick at 20 TPS.
	tickNanos = int64(time.Second / 20)
)

// save saves c if its blocks changed, or with ticks set, if its tick queues
// changed or it has or had live entities: they are saved with the blocks but
// do not make a save of their own every tick. A chunk saved less than its delay
// ago waits, the auto-save too (which then happens once it may), unless force:
// unloading and Close.
func (r *Region) save(c *Chunk, ticks, force bool) {
	if c.saveFailed.Load() {
		c.saveAgain()
	}
	ticks = ticks || c.fullPending
	if c.saveWait > 0 {
		c.saveWait--
		if !force {
			c.fullPending = ticks
			return
		}
	}
	if c.discard || !c.dirty && (!ticks || !c.ticksDirty && c.tied == nil && !c.savedLive && !r.holdsSaved(c.pos)) {
		return
	}
	if c.tied != nil && !force {
		// All of them may be saved, or none.
		if w := c.tied.tiedWait(); w > 0 {
			c.saveWait, c.fullPending = w, ticks
			return
		}
	}
	if !force && c.tied == nil && c.saving.Load() > 0 {
		// Its last copy still waits for a worker, as when they are busy making chunks for players
		// who fly: another would only take memory beside it. The chunk stays to be saved.
		c.fullPending = ticks
		return
	}
	if c.tied != nil {
		r.saveTied(c.tied)
		return
	}
	r.saveSnapshot(c)
}

// saveSnapshot stores a copy of the chunk as it is now on the chunk's worker.
func (r *Region) saveSnapshot(c *Chunk) {
	// Block entities change only with a change that marks the chunk dirty; a save for
	// entities or tick queues alone keeps the stored ones instead of encoding them again.
	r.storeSave(r.snapshot(c, !c.dirty))
}

// storeSave has s stored by the chunk's worker.
func (r *Region) storeSave(s *chunkSave) {
	s.c.saving.Add(1)
	r.d.pool.do(s.c.pos, prioSave, func() {
		defer s.c.saving.Add(-1)
		r.d.storeChunk(s)
	})
}

// snapshot takes a copy of the chunk as it is now, to be stored: from here on it counts as
// saved.
func (r *Region) snapshot(c *Chunk, keepBlockEntities bool) *chunkSave {
	c.dirty, c.ticksDirty, c.fullPending = false, false, false
	c.saveWait = r.saveDelay(c)
	s := &chunkSave{c: c, col: *c.col, seq: saveSeq.Add(1)}
	s.whole, c.itemsMoved = c.itemsMoved, false
	s.col.Chunk = c.col.Chunk.Snapshot()
	s.col.Entities, c.savedLive = r.entitiesToSave(c)
	s.col.KeepBlockEntities = keepBlockEntities
	if !keepBlockEntities {
		s.col.BlockEntities, s.col.KeepBlockEntitiesAt = c.savedBlockEntities()
	}
	// Long queues take milliseconds to list: the worker does that, from a copy.
	s.ticks, s.randomTicks = c.ticks.snapshot(), c.randomTicks.snapshot()
	s.col.Tick, s.col.RandomTick = c.ticks.clock, c.randomTicks.clock
	return s
}

// saveDelay is how many ticks c, just saved, waits before the next save: the set
// delay, or longer for a chunk whose last save was slow.
func (r *Region) saveDelay(c *Chunk) int32 {
	base := r.d.conf.SaveDelayTicks
	switch {
	case base == 0:
		base = DefaultSaveDelayTicks
	case base < 0:
		return 0
	}
	byCost := c.saveCost.Load() * saveCostShare / tickNanos
	return int32(min(max(int64(base), byCost), maxSaveDelayTicks)) //nolint:gosec // capped
}

// idle reports whether the region has nothing left to do. Under d.mu.
func (r *Region) idle() bool {
	r.inMu.Lock()
	queued := len(r.in)
	r.inMu.Unlock()
	return len(r.sections) == 0 && len(r.sectionHolds) == 0 && len(r.viewers) == 0 && len(r.entities) == 0 && len(r.tickets) == 0 &&
		len(r.awaiting) == 0 && queued == 0
}
