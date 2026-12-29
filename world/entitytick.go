package world

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// tickPlayers runs the players' ticks and the packets they queued, before the chunks tick,
// as BDS handles packets before its level tick, in runtime ID order.
func (r *Region) tickPlayers() {
	r.runTodo()
	r.sweepRemoved()
	r.thinkers = r.thinkers[:0]
	for _, e := range r.players {
		r.addThinker(e)
	}
	r.runThinkers()
	// Input may move entities, never add or remove them.
	for _, e := range r.players {
		if e.conf.Input != nil {
			r.source.e = e
			e.conf.Input(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
}

// markActors has the entities of the chunk at pos tick this tick, as its own tick does on
// BDS before its block entities: players and those with TickAnywhere are not the chunk's to
// tick. The order they are marked in is the order they fly in (actInOrder).
func (r *Region) markActors(pos mcdb.ChunkPos) {
	for _, e := range r.byChunk[pos] {
		if e.conf.Viewer == nil && !e.conf.TickAnywhere {
			r.act(e)
		}
	}
}

// act has e tick this tick, and fly after the entities it was called for before.
func (r *Region) act(e *Entity) {
	e.acts = r.ticks
	r.marks++
	e.actTurn = r.marks
	if e.conf.Flight != nil {
		r.flying = append(r.flying, e)
	}
	if e.conf.Fuse != nil {
		r.fusing = append(r.fusing, e)
	}
}

// tickActors runs every other entity's tick after the chunks' block ticks and block
// entities, as BDS ticks actors after its chunks: a piston's push this tick is seen by
// what it pushed in the same tick. While the world's ticks are frozen only the entities
// kept ticking (what a player rides) run.
func (r *Region) tickActors() {
	r.sweepRemoved()
	r.thinkers = r.thinkers[:0]
	flying := len(r.flying)
	for _, e := range r.entities {
		if e.conf.Viewer != nil {
			continue
		}
		if r.simulating && e.conf.TickAnywhere || !r.simulating && e.keepTick == r.ticks {
			r.act(e)
		}
		if e.acts == r.ticks {
			r.addThinker(e)
		}
	}
	// Those that tick anywhere fly the newest first, the other way round from a chunk's:
	// measured on BDS 1.26.70 with a pearl and a wind charge a player threw.
	slices.Reverse(r.flying[flying:])
	ticked := int64(len(r.players))
	for _, e := range r.entities {
		if e.acts == r.ticks && e.conf.Viewer == nil {
			ticked++
		}
	}
	r.countTicked(ticked)
	r.runThinkers()
	r.actInOrder()
	r.actLate()
}

// actLate runs the Late of the entities that ticked, the newest first. The players' ran before the chunks' (tick).
func (r *Region) actLate() {
	for i := len(r.entities) - 1; i >= 0; i-- {
		e := r.entities[i]
		if e.conf.Late == nil || e.gone || e.acts != r.ticks && e.conf.Viewer == nil {
			continue
		}
		r.source.e = e
		e.conf.Late(e)
		if r.addsNew.Load() {
			r.tieAdds()
		}
	}
	r.source.e = nil
}

// addThinker puts e in thinkers if it has anything to run before its Input.
func (r *Region) addThinker(e *Entity) {
	if e.conf.Physics != nil || e.conf.Publish != nil || e.conf.Serial != nil || e.conf.Think != nil {
		r.thinkers = append(r.thinkers, e)
	}
}

// actInOrder runs the Input of the entities that tick this tick, the newest in the world first
// whichever chunk they are in, then the Fuse of the primed ones (burnFuses), then the Flight of
// those that have one, in the order they were
// marked in: chunk by chunk, and in a chunk the first to come into it first. Both measured on BDS
// 1.26.70 (helix-bedrock/helix#63).
func (r *Region) actInOrder() {
	// Neither adds or removes entities, and one that moves changes chunk later
	// (settleCrossings).
	for i := len(r.entities) - 1; i >= 0; i-- {
		if e := r.entities[i]; e.acts == r.ticks && e.conf.Input != nil && e.conf.Viewer == nil {
			r.source.e = e
			e.conf.Input(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
	r.burnFuses()
	r.flightOrder()
	for _, e := range r.flying {
		if !e.gone {
			r.source.e = e
			e.conf.Flight(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
	clear(r.flying)
	r.flying = r.flying[:0]
}

// KeepTicking makes e tick in this region tick even though the world's ticks are frozen
// (Scheduler.Freeze): for what a player rides, so vehicles stay usable. It lasts for this
// tick only, and must be called before the entities tick: from a player's own tick. Runs:
// owner.
func (r *Region) KeepTicking(e *Entity) {
	if e != nil {
		e.keepTick = r.ticks
	}
}

// stillEntities tells the viewers of every entity that stopped ticking with the world's
// ticks that it has no motion, so clients do not let it drift on while it stands still.
// Runs when a region's simulation stops, after its players ticked.
func (r *Region) stillEntities() {
	for _, e := range r.entities {
		if e.conf.Viewer == nil && e.keepTick != r.ticks {
			e.Send(&packet.SetActorMotion{EntityRuntimeID: e.RuntimeID(), Tick: e.tick})
		}
	}
}

// entityTicks reports whether e ticks this tick: a player's entity always, any other while
// its chunk ticked last tick (BDS ticks actors only in ticking chunks) or with TickAnywhere.
func (r *Region) entityTicks(e *Entity) bool {
	if e.conf.Viewer != nil || e.conf.TickAnywhere {
		return true
	}
	recent, _ := r.ChunkTicked(e.chunk)
	return recent
}

// runThinkers runs the thinking entities' Physics, Publish, Serial and Think, each phase
// over all of them before the next starts.
func (r *Region) runThinkers() {
	if len(r.thinkers) == 0 {
		return
	}
	if r.thinkFn == nil {
		r.physicsFn, r.publishFn, r.thinkFn = r.physics, r.publish, r.think
	}
	n := len(r.thinkers)
	r.Parallel(n, r.physicsFn)
	r.Parallel(n, r.publishFn)
	r.runSerial()
	r.Parallel(n, r.thinkFn)
	clear(r.thinkers)
}

// runSerial runs the thinking entities' Serial one at a time, newest first: the region
// keeps entities by runtime ID, which grows with each new entity, and BDS's systems visit
// the newest actor first.
func (r *Region) runSerial() {
	for i := len(r.thinkers) - 1; i >= 0; i-- {
		if e := r.thinkers[i]; e.conf.Serial != nil {
			r.source.e = e
			e.conf.Serial(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
}

// physics runs the Physics of the i-th thinking entity.
func (r *Region) physics(i int) {
	if e := r.thinkers[i]; e.conf.Physics != nil {
		e.conf.Physics(e)
	}
}

// publish runs the Publish of the i-th thinking entity.
func (r *Region) publish(i int) {
	if e := r.thinkers[i]; e.conf.Publish != nil {
		e.conf.Publish(e)
	}
}

// think runs the Think of the i-th thinking entity.
func (r *Region) think(i int) {
	if e := r.thinkers[i]; e.conf.Think != nil {
		e.conf.Think(e)
	}
}

// PastMoves is how many earlier positions an entity keeps, one per world tick it moved in:
// enough for a second of movement, which covers what a player with a slow connection saw of it.
const PastMoves = 20

// pastMoves are an entity's earlier positions, each with the last world tick it held it. Owned
// by the entity's region; flat, so the collector never scans it.
type pastMoves struct {
	pos   [PastMoves]mgl32.Vec3
	until [PastMoves]int64
	next  int
	count int
	// lastTick is the world tick the last position was kept in, so one tick of many moves
	// keeps only where it started.
	lastTick int64
}

// keep records pos, held until world tick now.
func (p *pastMoves) keep(pos mgl32.Vec3, now int64) {
	if p.count > 0 && p.lastTick == now {
		return
	}
	p.pos[p.next], p.until[p.next] = pos, now
	p.next = (p.next + 1) % PastMoves
	p.count = min(p.count+1, PastMoves)
	p.lastTick = now
}

// AppendPast appends to dst every position the entity held from world tick since on,
// its current one last, and returns it. Runs: owner.
func (e *Entity) AppendPast(dst []mgl32.Vec3, since int64) []mgl32.Vec3 {
	p := &e.past
	for i := range p.count {
		at := (p.next - p.count + i + PastMoves) % PastMoves
		if p.until[at] >= since {
			dst = append(dst, p.pos[at])
		}
	}
	return append(dst, e.pos)
}
