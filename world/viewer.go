package world

import (
	"cmp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// Viewer is a player's two zones in a dimension: the simulation zone,
// kept loaded (with the ring of chunks beside it, edge.go), and the view zone, sent
// to the client and released. Its methods are safe for use by many goroutines at once.
type Viewer struct {
	d *Dimension
	// id orders the viewers of a region, so they are updated in a fixed
	// order.
	id    uint64
	out   func(pk packet.Packet)
	flush func()
	// raw takes a packet already encoded for everyone, false if this player cannot (another
	// version, a hook that must see the packet); nil until SetRaw. Under sendMu.
	raw func(b []byte) bool

	// sendMu orders sends with Close: once Close returned, nothing more goes
	// out through this viewer. A player changing dimension closes its old
	// viewer before telling the client, and a block change of the old
	// dimension arriving after that is one the client cannot place (its Y
	// may be outside the new dimension) and disconnects over.
	sendMu sync.Mutex
	closed bool

	// region is the region the viewer stands in. Guarded by d.mu.
	region *Region

	mu      sync.Mutex
	centre  mcdb.ChunkPos
	radius  int32
	placed  bool
	removed bool
	ready   chan struct{}

	// chunkPks is packetsFor's list of block change packets for this client, reused each
	// tick; only used while the dimension's mu is held (sendChunkPackets), so one region at
	// a time.
	chunkPks []packet.Packet

	// nets are the chunks the client has been told about, for its sub
	// chunk requests; read on the player's network goroutine.
	netMu sync.Mutex
	nets  map[mcdb.ChunkPos]toldChunk `image:"-"`
	// late are the sub chunk requests for chunks that changed since the client was told of them,
	// answered once the chunk is encoded again (promise); under netMu.
	late map[mcdb.ChunkPos][]*packet.SubChunkRequest `image:"-"`
	// subAsks is how many more sub chunks the client may ask for, earned at Config.SubChunkRate up to
	// subAskBank since subAsksAt; under netMu (SubChunks).
	subAsks   float64
	subAsksAt time.Time

	// Owned by the viewer's region. lastRadius is -1 until the first Move
	// was seen.
	lastCentre mcdb.ChunkPos
	lastRadius int32
	// lastSim is the radius of the simulation zone it was last given.
	lastSim int32
	// across is how many chunks wide the view is, 0 before the first Move; set by the viewer's
	// region under d.mu.
	across  int
	known   map[mcdb.ChunkPos]bool // sent, or asked for (waiting)
	waiting map[mcdb.ChunkPos]bool
	// turn is its turn among the players whose views are made.
	turn  viewTurn
	queue []mcdb.ChunkPos
	// held are the chunks it keeps loaded: true in the simulation zone, false beside it
	// (edge.go).
	held      map[mcdb.ChunkPos]bool
	readyDone bool
	unflushed bool
	scratch   []mcdb.ChunkPos
	orders    []loadOrder // scratch of reorderLoads
	// heading is how far its last move to another chunk took it, zero for one as far as its
	// view.
	heading mcdb.ChunkPos
	// edge are the chunks held beside the zone, the ring holdEdge works out.
	edge []mcdb.ChunkPos
	// touched are the chunks of the view past the ring held because something read or wrote
	// there (holdTouched), held false until they leave the view.
	touched []mcdb.ChunkPos
	// areasSeen is the turn of the ticking areas (tickingBoxes.turn) its edge was last worked
	// out for: a new turn has it work the edge out again.
	areasSeen uint64
	// nextQueue and nextScratch are the zones planViewer worked out on an idle core for
	// planCentre, planRadius and planSim, when planned; updateViewer takes them.
	nextQueue, nextScratch []mcdb.ChunkPos
	planCentre             mcdb.ChunkPos
	planRadius, planSim    int32
	planned                bool
}

// AddViewer adds a player's zones in a region of their own, which merges
// with the regions nearby once the first Move places it. send queues a
// packet for the player (chunks, and the entities it sees) and flush sends
// what was queued; both are called on the region's tick and must not block. Nothing is loaded
// until the first Move. Runs: anywhere.
func (d *Dimension) AddViewer(send func(pk packet.Packet), flush func()) *Viewer {
	v := &Viewer{
		d: d, out: send, flush: flush, ready: make(chan struct{}), lastRadius: -1,
		nets: map[mcdb.ChunkPos]toldChunk{}, late: map[mcdb.ChunkPos][]*packet.SubChunkRequest{}, known: map[mcdb.ChunkPos]bool{},
		waiting: map[mcdb.ChunkPos]bool{}, held: map[mcdb.ChunkPos]bool{},
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.viewerSeq++
	v.id = d.viewerSeq
	r := d.newRegion(time.Now())
	r.viewers = append(r.viewers, v)
	v.region = r
	d.viewers[v] = struct{}{}
	d.countPlayers()
	d.schedule(r)
	return v
}

// viewSide is how many chunks wide a view of radius chunks is.
func viewSide(radius int32) int { return 2*int(radius) + 1 }

// Move sets the centre of the zones, a chunk position, and the view
// radius in chunks. Runs: anywhere.
func (v *Viewer) Move(centre mcdb.ChunkPos, radius int32) {
	v.mu.Lock()
	v.centre, v.radius, v.placed = centre, max(radius, 0), true
	v.mu.Unlock()
}

// Ready is closed once every chunk of the simulation zone around the first
// position was sent, when the player can be spawned. Runs: anywhere.
func (v *Viewer) Ready() <-chan struct{} { return v.ready }

// Close removes the zones; the chunks they held are released. Runs:
// anywhere.
func (v *Viewer) Close() {
	v.mu.Lock()
	v.removed = true
	v.mu.Unlock()
	v.sendMu.Lock()
	v.closed = true
	v.sendMu.Unlock()
}

// send queues pk for the client, unless the viewer was closed.
func (v *Viewer) send(pk packet.Packet) {
	v.sendMu.Lock()
	defer v.sendMu.Unlock()
	if !v.closed {
		v.out(pk)
	}
}

const (
	// DefaultSubChunkRate is Config.SubChunkRate when it is 0, and subAskBank how many sub chunks a
	// client may ask for at once: a whole view of 32 chunks is about 100,000, which a joining
	// client asks for over a few seconds.
	DefaultSubChunkRate = 16384
	subAskBank          = 1 << 17
	// maxUnknownSubAsks is how many sub chunks of chunks the client was not sent one request may
	// ask for. A vanilla client asks only for chunks it was sent; a few may have just left its
	// view.
	maxUnknownSubAsks = 64
)

// SubChunks answers the client's request for sub chunks of chunks it was sent, or returns false
// to ignore it. The answer has the blocks of now, as BDS's: a chunk that changed since its
// LevelChunk is encoded again first, and its sub chunks follow in an answer of their own a tick
// or so later. Beyond BDS (Helix's own rule against floods): a request asking for more than
// maxUnknownSubAsks sub chunks of chunks the client was not sent (another dimension included),
// or for more than the client has earned at Config.SubChunkRate, is ignored without building an answer.
// Called on the player's network goroutine.
func (v *Viewer) SubChunks(pk *packet.SubChunkRequest) bool {
	v.netMu.Lock()
	now := time.Now()
	if v.subAsksAt.IsZero() {
		v.subAsks = subAskBank
	} else {
		v.subAsks = min(v.subAsks+now.Sub(v.subAsksAt).Seconds()*float64(v.d.conf.SubChunkRate), subAskBank)
	}
	v.subAsksAt = now
	if float64(len(pk.Offsets)) > v.subAsks || v.unknownSubAsks(pk) > maxUnknownSubAsks {
		v.netMu.Unlock()
		return false
	}
	v.subAsks -= float64(len(pk.Offsets))
	resp := &packet.SubChunk{Dimension: pk.Dimension, Position: pk.Position}
	resp.SubChunkEntries = make([]protocol.SubChunkEntry, 0, len(pk.Offsets))
	var (
		// last is the chunk of the entry before, for a request has many of one chunk, and at its
		// position, if sent is set: the client was told of that chunk.
		last toldChunk
		at   mcdb.ChunkPos
		sent bool
		late *packet.SubChunkRequest // of last, when it has to be encoded again
		ask  []mcdb.ChunkPos         // the chunks to have encoded again
	)
	for _, off := range pk.Offsets {
		if pk.Dimension != int32(v.d.conf.Dim) {
			resp.SubChunkEntries = append(resp.SubChunkEntries, protocol.SubChunkEntry{Offset: off, Result: protocol.SubChunkResultInvalidDimension})
			continue
		}
		pos := mcdb.ChunkPos{pk.Position[0] + int32(off[0]), pk.Position[2] + int32(off[2])}
		if !sent || pos != at {
			if sent {
				v.asked(at, last)
			}
			last, sent = v.nets[pos]
			at, late = pos, nil
			if now := v.d.cache.get(pos); sent && last.nc == nil && now != nil {
				last.nc = now // a chunk the client had all of and asks for again
			} else if sent && (last.nc == nil || now != last.nc) {
				late = &packet.SubChunkRequest{Dimension: pk.Dimension, Position: pk.Position}
				if v.late[pos] = append(v.late[pos], late); len(v.late[pos]) == 1 {
					ask = append(ask, pos)
				}
			}
		}
		if !sent {
			resp.SubChunkEntries = append(resp.SubChunkEntries, protocol.SubChunkEntry{Offset: off, Result: protocol.SubChunkResultChunkNotFound})
			continue
		}
		if late != nil {
			late.Offsets = append(late.Offsets, off)
			continue
		}
		y := pk.Position[1] + int32(off[1])
		resp.SubChunkEntries = append(resp.SubChunkEntries, last.nc.entry(off, y))
		last.left &^= last.nc.section(y)
	}
	if sent {
		v.asked(at, last)
	}
	if len(resp.SubChunkEntries) > 0 || len(pk.Offsets) == 0 {
		v.sendAnswer(resp)
		v.flush()
	} else {
		v.netMu.Unlock()
	}
	if len(ask) > 0 {
		v.d.postViewer(v, func(*Region) { v.askLate(ask) })
	}
	return true
}

// asked notes which sub chunks of the chunk at pos the client has still to ask for. Once it has
// them all the chunk is only kept for as long as the dimension's cache does: clients rarely ask
// twice, and what every player sees would take 30 KB a chunk. Under netMu.
func (v *Viewer) asked(pos mcdb.ChunkPos, now toldChunk) {
	if now.left == 0 && now.nc != nil {
		v.d.cache.keep(now.nc)
		now.nc = nil
	}
	v.nets[pos] = now
}

// askLate has the chunks at ps, which changed since the client was told of them, encoded again
// for the requests put off (late). Runs: owner of v's region.
func (v *Viewer) askLate(ps []mcdb.ChunkPos) {
	for _, pos := range ps {
		v.netMu.Lock()
		asked := len(v.late[pos]) > 0
		v.netMu.Unlock()
		// One it waits for already (it left the view and came back) is on its way.
		if asked && !v.waiting[pos] {
			v.d.want(pos, v)
		}
	}
}

// sendAnswer queues resps for the client and unlocks netMu, which the caller holds since it
// picked the chunks they are made of: a block change after that finds its way to the client
// behind them, not before them where the client would lose it.
func (v *Viewer) sendAnswer(resps ...*packet.SubChunk) {
	v.sendMu.Lock()
	v.netMu.Unlock()
	defer v.sendMu.Unlock()
	if v.closed {
		return
	}
	for _, resp := range resps {
		v.out(resp)
	}
}

// unknownSubAsks counts the sub chunks pk asks for of chunks the client was not sent, stopping
// past maxUnknownSubAsks. Under netMu.
func (v *Viewer) unknownSubAsks(pk *packet.SubChunkRequest) int {
	if pk.Dimension != int32(v.d.conf.Dim) {
		return len(pk.Offsets)
	}
	n := 0
	for _, off := range pk.Offsets {
		if _, ok := v.nets[mcdb.ChunkPos{pk.Position[0] + int32(off[0]), pk.Position[2] + int32(off[2])}]; !ok {
			if n++; n > maxUnknownSubAsks {
				break
			}
		}
	}
	return n
}

// updateViewer runs every tick on the viewer's region; false once the
// viewer was removed.
// planViewers works out, on idle cores in a crowded region, the zones of the players who
// moved to another chunk or changed their radius: the costly part of updateViewer that only
// concerns each player.
func (r *Region) planViewers() {
	if r.viewPlanFn == nil {
		r.viewPlanFn = r.planViewer
	}
	r.Parallel(len(r.viewers), r.viewPlanFn)
}

// planViewer is planViewers for one player. It only reads the region.
func (r *Region) planViewer(i int) {
	v := r.viewers[i]
	v.planned = false
	v.mu.Lock()
	centre, radius, placed, removed := v.centre, v.radius, v.placed, v.removed
	v.mu.Unlock()
	sim := min(r.d.SimulationDistance(), radius)
	if removed || !placed || centre == v.lastCentre && radius == v.lastRadius && sim == v.lastSim && v.queue != nil {
		return
	}
	v.nextQueue = chunksInRadius(v.nextQueue, centre, radius)
	v.nextScratch = chunksSimulated(v.nextScratch, centre, sim)
	v.planCentre, v.planRadius, v.planSim, v.planned = centre, radius, sim, true
}

// updateViewer brings the viewer's zones up to date on its region's tick: a removed one
// lets go of its chunks, one moved far is handed to another region, one moved or resized
// gets new zones, and then the next chunks are sent. False if the viewer left the region.
func (r *Region) updateViewer(v *Viewer) bool {
	v.mu.Lock()
	centre, radius, placed, removed := v.centre, v.radius, v.placed, v.removed
	v.mu.Unlock()
	if removed {
		r.dropViewer(v)
		return false
	}
	if !placed {
		return true
	}
	if centre != v.lastCentre && r.far(centre) {
		r.moveViewer(v, centre)
		return false
	}
	sim := min(r.d.SimulationDistance(), radius)
	if centre != v.lastCentre || radius != v.lastRadius || sim != v.lastSim || v.queue == nil || v.areasSeen != r.d.tickingAreas.turn.Load() {
		r.rezone(v, centre, radius, sim)
	}
	v.planned = false
	r.sendQueued(v)
	if !v.readyDone && simulationSent(v) {
		v.readyDone = true
		close(v.ready)
	}
	return true
}

// dropViewer releases every chunk a removed viewer held and forgets it.
func (r *Region) dropViewer(v *Viewer) {
	for pos := range v.held {
		r.release(pos)
	}
	clear(v.held)
	v.touched = v.touched[:0]
	for pos := range v.waiting {
		r.d.unwant(pos, v)
	}
	clear(v.waiting)
	v.netMu.Lock()
	clear(v.nets)
	for pos := range v.late {
		r.d.unwant(pos, v)
	}
	clear(v.late)
	v.netMu.Unlock()
	r.d.mu.Lock()
	delete(r.d.viewers, v)
	r.d.countPlayers()
	r.d.mu.Unlock()
}

// rezone gives the viewer its zones around centre: chunks out of the view radius are
// forgotten, the send queue is rebuilt (or taken from the plan made in parallel), and the
// simulation zone of radius sim is held, with what its blocks reach (holdEdge), and the rest
// released.
func (r *Region) rezone(v *Viewer, centre mcdb.ChunkPos, radius, sim int32) {
	v.heading = mcdb.ChunkPos{}
	if v.lastRadius >= 0 && dist2(centre, v.lastCentre) <= int64(radius)*int64(radius) {
		v.heading = mcdb.ChunkPos{centre[0] - v.lastCentre[0], centre[1] - v.lastCentre[1]}
	} else {
		// In a new place it starts a new turn: with what is left of the last one it would get a part of
		// what it sees there now and the rest after everyone else, with the terrain between made twice.
		v.turn = viewTurn{}
	}
	if len(v.queue) == 0 && len(v.waiting) == 0 {
		// It has all it saw: what is new to it comes after the views of those who wait already.
		v.turn = viewTurn{}
	}
	if side := viewSide(radius); side != v.across {
		r.d.mu.Lock()
		v.across = side
		r.d.countPlayers()
		r.d.mu.Unlock()
	}
	v.lastCentre, v.lastRadius, v.lastSim = centre, radius, sim
	v.netMu.Lock()
	for pos := range v.known {
		if dist2(pos, centre) > int64(radius)*int64(radius) {
			delete(v.known, pos)
			if v.waiting[pos] {
				delete(v.waiting, pos)
				r.d.unwant(pos, v)
			}
			delete(v.nets, pos)
			if _, ok := v.late[pos]; ok {
				delete(v.late, pos)
				r.d.unwant(pos, v)
			}
		}
	}
	v.netMu.Unlock()
	if v.planned && v.planCentre == centre && v.planRadius == radius && v.planSim == sim {
		v.queue, v.nextQueue = v.nextQueue, v.queue
		v.scratch, v.nextScratch = v.nextScratch, v.scratch
	} else {
		v.queue = chunksInRadius(v.queue, centre, radius)
		v.scratch = chunksSimulated(v.scratch, centre, sim)
	}
	inSim := make(map[mcdb.ChunkPos]bool, len(v.scratch))
	for _, pos := range v.scratch {
		inSim[pos] = true
		if _, ok := v.held[pos]; !ok {
			r.holdAs(pos, v.nextPriority(pos))
		}
		v.held[pos] = true
		r.wakeEntities(pos)
	}
	for pos := range v.held {
		if !inSim[pos] {
			v.held[pos] = false
		}
	}
	r.holdEdge(v)
	r.shuffleZone(v)
	r.reorderLoads(v)
}

// loadDist is the squared distance in chunks of pos from v for the order chunks are loaded in:
// one behind a moving player counts as past its view, so it comes after all those ahead.
func (v *Viewer) loadDist(pos mcdb.ChunkPos) int64 {
	d := dist2(pos, v.lastCentre)
	if (pos[0]-v.lastCentre[0])*v.heading[0]+(pos[1]-v.lastCentre[1])*v.heading[1] < 0 {
		d += int64(v.lastRadius) * int64(v.lastRadius)
	}
	return d
}

// groundDist2 is how far, in squared chunks, the chunks go that are a player's ground (prioGround):
// the one it is in and the eight around it, any of which it can be in before those further on are made.
const groundDist2 = 2

// priority is how urgent v needs the chunk at pos. Its ground comes before the view of anyone. The
// rest of its view, ticking or only shown, comes whole in its turn: made at different times, each
// part would need the terrain they share again. A chunk made before is only read or encoded.
func (v *Viewer) priority(pos mcdb.ChunkPos) priority {
	dist := v.loadDist(pos)
	switch {
	case v.d.made.has(pos):
		return prioSend.behind(0, dist)
	case !v.readyDone && inSimulation(pos, v.lastCentre, v.d.SimulationDistance()):
		return prioJoin.behind(int64(min(v.id, maxTurn)), dist) //nolint:gosec // at most maxTurn
	case dist2(pos, v.lastCentre) <= groundDist2:
		return prioGround.behind(v.turn.at, dist)
	}
	return prioView.behind(v.turn.at, dist)
}

// nextPriority is priority for a chunk v asks for now, in a new turn if its last one is over.
// Runs: owner of v's region.
func (v *Viewer) nextPriority(pos mcdb.ChunkPos) priority {
	v.turn.begin(&v.d.viewTurns, v.lastRadius)
	return v.priority(pos)
}

// reorderLoads puts the loads under way for v in the order of their distance (loadDist) to where
// it is now. They were asked for as it came by, and a player who flies faster than chunks are made
// would otherwise get those about to leave its view first, and those ahead when it has passed
// them too.
func (r *Region) reorderLoads(v *Viewer) {
	if len(r.loading) == 0 && len(v.waiting) == 0 {
		return
	}
	v.orders = v.orders[:0]
	if len(r.loading) > 0 {
		for pos := range v.held {
			if r.loading[pos] != nil {
				v.orders = append(v.orders, loadOrder{pos: pos, prio: v.priority(pos), atLeast: r.holds[pos] > 1})
			}
		}
	}
	r.d.loadMu.Lock()
	for pos := range v.waiting {
		if r.loading[pos] == nil {
			v.orders = append(v.orders, loadOrder{pos: pos, prio: v.priority(pos), atLeast: len(r.d.waiters[pos]) > 1})
		}
	}
	r.d.loadMu.Unlock()
	r.d.pool.reorder(v.orders)
}

// ViewerChunkZone reports where the chunk at pos stands for the viewer: sent when its
// client has it, sim when it is in the viewer's simulation zone (held loaded and ticked for
// it). ok is false, and the rest too, when the viewer does not stand in r. Runs: owner of r.
func (r *Region) ViewerChunkZone(v *Viewer, pos mcdb.ChunkPos) (sent, sim, ok bool) {
	if v == nil || !slices.Contains(r.viewers, v) {
		return false, false, false
	}
	return v.known[pos] && !v.waiting[pos], v.held[pos], true
}

// sendQueued sends the viewer up to chunksPerTick chunks from its queue that it does not
// have: encoded ones at once, the rest asked for and sent when ready.
func (r *Region) sendQueued(v *Viewer) {
	sent := 0
	for n := 0; len(v.queue) > 0 && n < chunksPerTick && len(v.waiting) < maxWaiting; {
		pos := v.queue[0]
		v.queue = v.queue[1:]
		if v.known[pos] {
			continue
		}
		n++
		v.known[pos] = true
		if nc := r.netChunk(pos); nc != nil && r.deliver(v, nc) {
			sent++
			continue
		}
		v.waiting[pos] = true
		r.d.want(pos, v)
	}
	r.encodeAhead(v)
	if sent > 0 {
		v.unflushed = true
	}
}

// encodeAhead asks already for the chunks of the next tick's share of v's queue that are loaded
// here but not encoded, which nobody saw until now: they reach v no later than encoded ones.
func (r *Region) encodeAhead(v *Viewer) {
	for _, pos := range v.queue[:min(len(v.queue), chunksPerTick)] {
		if len(v.waiting) >= maxWaiting {
			return
		}
		c, ok := r.chunks[pos]
		if !ok || v.known[pos] || c.net.Value() != nil {
			continue
		}
		r.encode(c)
		v.known[pos], v.waiting[pos] = true, true
		r.d.want(pos, v)
	}
}

// viewTurn is a player's place among those whose chunks are made. The workers finish the chunks of
// one turn before those of the next, so they fill one player's view, with the zone in it that ticks,
// after another's. Filling them all at
// once would need the terrain around every one of them at the same time: more than a generator
// keeps, and with ten players joining far apart each chunk was generated twelve times over. A
// turn is two views' worth of chunks, longestTurn at most, so a player who flies on and on, or
// sees very far, lets the others through.
type viewTurn struct {
	// at is the turn, and left how many more chunks the player gets in it. Those that came count, not
	// those asked for: a player who walks about while it waits asks for the chunks at the edge of its view
	// again and again, and would lose its turn before it came.
	at, left int64
}

// begin starts a new turn of turns for a view of radius chunks if the last one is over. Runs: owner
// of the viewer's region.
func (t *viewTurn) begin(turns *atomic.Int64, radius int32) {
	if t.left <= 0 {
		side := int64(viewSide(radius))
		t.at, t.left = turns.Add(1), min(2*side*side, longestTurn)
	}
}

// far reports whether the section of pos is more than MergeDistance
// sections from every section of the region: a viewer moving there would
// make the region claim sections that only merge it with another region
// to split again. A region with no sections yet claims its first.
func (r *Region) far(pos mcdb.ChunkPos) bool {
	if len(r.sections) == 0 {
		return false
	}
	s, m := r.d.sectionOf(pos), r.d.conf.MergeDistance
	for dx := -m; dx <= m; dx++ {
		for dz := -m; dz <= m; dz++ {
			if _, ok := r.sections[sectionPos{s[0] + dx, s[1] + dz}]; ok {
				return false
			}
		}
	}
	return true
}

// moveViewer hands a viewer that moved far away, with its player's
// entity, to the region that owns its new section, or to a new region, as
// entities are handed off: its chunks here are released, the players here
// lose its entity in the next visibility pass, and the work queued for it
// goes with it. The caller drops it from the region's viewers.
func (r *Region) moveViewer(v *Viewer, centre mcdb.ChunkPos) {
	if i := slices.IndexFunc(r.players, func(o *Entity) bool { return o.conf.Viewer == v }); i >= 0 {
		// Another region's from here on, apart from the chunks it is tied to.
		r.SaveTied(r.players[i])
	}
	for pos := range v.held {
		r.release(pos)
	}
	clear(v.held)
	v.touched = v.touched[:0]
	// It holds nothing now, so the new region zones it whatever its centre is then: back where
	// it was zoned before the new region first sees it, it would otherwise look unmoved.
	v.lastRadius = -1
	var e *Entity
	if i := slices.IndexFunc(r.entities, func(o *Entity) bool { return o.conf.Viewer == v }); i >= 0 {
		e = r.entities[i]
		r.entities = slices.Delete(r.entities, i, i+1)
		r.unindex(e)
		r.syncPlayers()
	}
	d := r.d
	d.mu.Lock()
	defer d.mu.Unlock()
	dst, ok := d.sections[d.sectionOf(centre)]
	if !ok {
		dst = d.newRegion(time.Now())
		d.schedule(dst)
	}
	v.region = dst
	if e != nil {
		e.setRegion(nil)
	}
	r.inMu.Lock()
	var queued []entry
	r.in = slices.DeleteFunc(r.in, func(q entry) bool {
		if q.v == v {
			queued = append(queued, q)
			return true
		}
		return false
	})
	r.inMu.Unlock()
	dst.post(entry{fn: func(o *Region) { o.arriveViewer(v, e) }, v: v})
	for _, q := range queued {
		dst.post(q)
	}
}

// arriveViewer takes a viewer, and its player's entity, handed over by
// another region.
func (r *Region) arriveViewer(v *Viewer, e *Entity) {
	i, _ := slices.BinarySearchFunc(r.viewers, v.id, func(o *Viewer, id uint64) int { return cmp.Compare(o.id, id) })
	r.viewers = slices.Insert(r.viewers, i, v)
	if e != nil {
		r.addEntity(e)
	}
}

// simulationSent reports whether every chunk of v's simulation zone (v.scratch) that is in its
// view was sent. A view no wider than the zone leaves out the corners of its tips.
func simulationSent(v *Viewer) bool {
	for _, pos := range v.scratch {
		if inDisc(pos, v.lastCentre, v.lastRadius) && (!v.known[pos] || v.waiting[pos]) {
			return false
		}
	}
	return true
}

// promise gives the client's sub chunk requests nc, whose LevelChunk is on its way (arrived).
// From here on v gets the chunk's block changes too: they are queued behind it, so none made
// before the LevelChunk goes out is lost. Requests put off until the chunk was encoded again are
// answered here. Runs: anywhere.
func (v *Viewer) promise(nc *NetChunk) {
	v.netMu.Lock()
	v.nets[nc.pos] = told(nc)
	late := v.late[nc.pos]
	if len(late) == 0 {
		v.netMu.Unlock()
		return
	}
	delete(v.late, nc.pos)
	resps := make([]*packet.SubChunk, 0, len(late))
	for _, pk := range late {
		resp := &packet.SubChunk{Dimension: pk.Dimension, Position: pk.Position}
		resp.SubChunkEntries = make([]protocol.SubChunkEntry, 0, len(pk.Offsets))
		for _, off := range pk.Offsets {
			resp.SubChunkEntries = append(resp.SubChunkEntries, nc.entry(off, pk.Position[1]+int32(off[1])))
		}
		resps = append(resps, resp)
	}
	v.sendAnswer(resps...)
}

// arrived sends v a chunk it was promised, on its region's tick, unless the chunk left its view
// meanwhile. It is flushed at the end of the tick.
func (v *Viewer) arrived(pos mcdb.ChunkPos, nc *NetChunk) {
	v.netMu.Lock()
	has, promised := v.nets[pos]
	if (has.nc == nc || has.nc == nil) && !v.known[pos] {
		delete(v.nets, pos)
	}
	v.netMu.Unlock()
	v.unflushed = true // promise may have answered requests put off
	// One that left the view and came back was asked for again: the promise of now counts.
	if !v.waiting[pos] || !promised {
		return
	}
	delete(v.waiting, pos)
	v.turn.left--
	v.send(nc.level)
}

// sendEntity queues an entity packet for the client, flushed at the end of
// the tick.
func (v *Viewer) sendEntity(pk packet.Packet) {
	v.send(pk)
	v.unflushed = true
}

// sendEntityRaw is sendEntity of pk encoded once for everyone as raw: the bytes when the
// player takes them, else pk.
func (v *Viewer) sendEntityRaw(pk packet.Packet, raw []byte) {
	v.unflushed = true
	v.sendMu.Lock()
	defer v.sendMu.Unlock()
	if v.closed {
		return
	}
	if raw != nil && v.raw != nil && v.raw(raw) {
		return
	}
	v.out(pk)
}

// SetRaw gives the viewer a way to send packets already encoded for everyone (the latest
// version's raw bytes, which fn copies): it returns false for a packet it cannot take that
// way, which is then sent as a packet. Without it every packet goes through the send
// function. Runs: anywhere.
func (v *Viewer) SetRaw(fn func(b []byte) bool) {
	v.sendMu.Lock()
	v.raw = fn
	v.sendMu.Unlock()
}

// deliver sends v the chunk nc, false if nc went out of date meanwhile: a chunk of another
// region can change until v is known to have it.
func (r *Region) deliver(v *Viewer, nc *NetChunk) bool {
	v.promise(nc)
	if _, own := r.chunks[nc.pos]; !own && r.d.cache.get(nc.pos) != nc {
		v.netMu.Lock()
		delete(v.nets, nc.pos)
		v.netMu.Unlock()
		return false
	}
	v.send(nc.level)
	return true
}

// ChunkPos returns the chunk position of block coordinates x and z.
func ChunkPos(x, z int32) mcdb.ChunkPos { return mcdb.ChunkPos{x >> 4, z >> 4} }
