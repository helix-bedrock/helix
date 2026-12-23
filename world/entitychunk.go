package world

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/mcdb"
)

// settleCrossings puts the entities that moved to another chunk since it last ran in the lists
// of that chunk, the oldest first, and lets later ones change lists at once. As on BDS, an entity other than a player's changes chunk
// lists only after the chunks and entities ticked, so each ticks once: whoever looks for entities by chunk during them (a
// projectile's flight) still finds it in the chunk it left, and not in the one it stands in.
// Runs: after the entities' ticks.
func (r *Region) settleCrossings() {
	r.listsHeld = false
	if len(r.crossing) == 0 {
		return
	}
	slices.SortFunc(r.crossing, byRuntimeID)
	for i, e := range r.crossing {
		r.crossing[i] = nil
		if !e.crossing || e.region != r || e.gone {
			continue
		}
		e.crossing = false
		if c := chunkOf(e.pos); c != e.chunk {
			r.changeChunk(e, c)
		}
	}
	r.crossing = r.crossing[:0]
}

// changeChunk puts e in the lists of the chunk at c instead of its own, or has it handed to
// the region that owns c at the end of the tick.
func (r *Region) changeChunk(e *Entity, c mcdb.ChunkPos) {
	if from, to := r.chunks[e.chunk], r.chunks[c]; e.conf.Save != nil && from != nil && to != nil {
		tieChunks(from, to)
	}
	if e.conf.Viewer == nil && !r.owns(c) && e.pass == nil {
		e.pass = r.leaveChunk(e)
	}
	r.unindex(e)
	e.chunk, e.stray, e.entered = c, false, 0
	r.indexChunk(e)
	if e.conf.Viewer == nil && !r.owns(c) {
		r.leaving = append(r.leaving, e)
	}
}

// settleStrays puts the stray entities whose wait is over in the chunk they stand in. As on
// BDS, an entity changes chunk from its own tick, so one something else moved (a piston
// pulling it, say) out of a loaded chunk that does not tick stays in that chunk: it does not
// tick, is saved there and is shown to whoever sees that chunk, wherever it stands. It goes
// to its own chunk once the old one ticks, or after the next check of every entity's chunk
// in the world (Dimension.CheckEntityChunks). Runs at the end of the tick, so it ticks and
// is shown from the next.
func (r *Region) settleStrays() {
	if len(r.strays) == 0 {
		return
	}
	checks := r.d.sched.checks.Load()
	for i := 0; i < len(r.strays); {
		e := r.strays[i]
		c := chunkOf(e.pos)
		if e.strayAt == checks && !r.entityTicks(e) || !r.canEnter(c) {
			i++
			continue
		}
		r.changeChunk(e, c) // takes e out of strays
	}
}

// CheckEntityChunks has every entity kept in a chunk its position has left go to the chunk
// it stands in at the end of this tick, in every dimension (Region.settleStrays). BDS checks
// every entity's chunk in a tick where something left a position change for that world-wide
// pass to finish. Measured on BDS 1.26.70, that is: an entity being created or loaded
// (players joining too), a /tp of any entity, and each tick of a vehicle that carries a rider
// or of a minecart on a rail. Removing or killing an entity, effects, equipment, knockback,
// falling, walking, water, block entities, a player leaving and a chunk unloading do not.
// Runs: anywhere.
func (d *Dimension) CheckEntityChunks() { d.sched.checks.Add(1) }

// EntityChunkChecks is how many world-wide checks of every entity's chunk have been asked for
// (CheckEntityChunks), entities created or loaded included. Runs: anywhere.
func (d *Dimension) EntityChunkChecks() uint64 { return d.sched.checks.Load() }

// dropStray takes e out of the region's list of stray entities. It stays marked stray, for
// the region it goes to when this one splits.
func (r *Region) dropStray(e *Entity) {
	r.strays = slices.DeleteFunc(r.strays, func(o *Entity) bool { return o == e })
}

// aheadTicks is how many ticks of its movement an entity that ticks anywhere has loaded ahead
// of it (reachAhead): more than a chunk takes to load from the store, so an arrow or a wind
// charge flying out of the simulation zone never stops at a chunk that is still loading.
const aheadTicks = 20

// reachAhead reaches the chunks an entity moving from old to pos goes through in the next
// aheadTicks ticks at that speed, a sample every half chunk, and the chunks within 4 blocks
// of pos, for a burst where it lands.
func (r *Region) reachAhead(old, pos mgl32.Vec3) {
	step := pos.Sub(old)
	n := int(step.Len()*aheadTicks/8) + 1
	n = min(n, 32)
	ahead := step.Mul(aheadTicks / float32(n))
	last := mcdb.ChunkPos{math.MaxInt32, math.MaxInt32}
	for i := 1; i <= n; i++ {
		if c := chunkOf(pos.Add(ahead.Mul(float32(i)))); c != last {
			last = c
			r.reachMissing(c)
		}
	}
	for _, d := range [4][2]float32{{-4, -4}, {-4, 4}, {4, -4}, {4, 4}} {
		r.reachMissing(chunkOf(mgl32.Vec3{pos[0] + d[0], pos[1], pos[2] + d[1]}))
	}
}

// reachMissing is Reach for a chunk not loaded here.
func (r *Region) reachMissing(pos mcdb.ChunkPos) {
	if _, ok := r.chunks[pos]; !ok {
		r.Reach(pos)
	}
}

// canEnter reports whether an entity may move into the chunk at pos: it is
// loaded here, or its section belongs to another region, which checks the
// chunk when the entity arrives.
func (r *Region) canEnter(pos mcdb.ChunkPos) bool {
	if _, ok := r.chunks[pos]; ok {
		return true
	}
	if r.owns(pos) {
		return false
	}
	r.d.mu.Lock()
	_, ok := r.d.sections[r.d.sectionOf(pos)]
	r.d.mu.Unlock()
	return ok
}

// handOff gives the entities that moved into another region's section this
// tick to that region, for its next tick. One whose chunk is this region's by now but still loads
// waits for it the same way. The players here who saw them
// lose them in the next visibility pass. Runs at the end of the tick.
func (r *Region) handOff() {
	r.settleCrossings()
	r.settleStrays()
	for i, e := range r.leaving {
		r.leaving[i] = nil
		if e.gone || e.region != r {
			continue
		}
		if r.owns(e.chunk) && r.chunks[e.chunk] != nil {
			// It came back the same tick, or the section is this region's by now.
			r.arrived(e.chunk, e.pass)
			e.pass = nil
			continue
		}
		r.unindex(e)
		r.entities = slices.DeleteFunc(r.entities, func(o *Entity) bool { return o == e })
		if e.known != nil {
			r.syncPlayers()
		}
		r.d.mu.Lock()
		e.setRegion(nil)
		r.d.mu.Unlock()
		r.d.handOver(e)
	}
	r.leaving = r.leaving[:0]
	if r.reshaped {
		r.saveAllTied()
	}
}

// handOver gives e, in no region now, to the one that owns its chunk. If none does any more, a
// saved entity has its chunk loaded, to be saved there, and another is unloaded.
func (d *Dimension) handOver(e *Entity) {
	arrive := func(o *Region) { o.arriveEntity(e) }
	switch {
	case d.postAt(e.chunk, arrive):
	case e.conf.Save == nil:
		unload(e)
	default:
		d.runAt(e.chunk, entry{fn: arrive})
	}
}

// arriveEntity takes an entity handed over by another region. The region it left cannot see
// whether the chunk is loaded here, and no chunk holds the entity meanwhile, so one that comes
// before its chunk waits for it: unloading it would lose it from the saved world.
func (r *Region) arriveEntity(e *Entity) {
	if !r.owns(e.chunk) {
		// The section went to another region on the way.
		r.d.handOver(e)
		return
	}
	r.runAt(e.chunk, func(o *Region) {
		o.addEntity(e)
		o.arrived(e.chunk, e.pass)
		e.pass = nil
	})
}

// nearGlobal reports whether the chunk at pos, or one next to it, holds one of the region's
// entities that ticks anywhere (a global one, such as a player's thrown pearl) and is no player.
// Runs: owner.
func (r *Region) nearGlobal(pos mcdb.ChunkPos) bool {
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			for _, e := range r.byChunk[mcdb.ChunkPos{pos[0] + dx, pos[1] + dz}] {
				if e.conf.TickAnywhere && e.conf.Viewer == nil && !e.gone {
					return true
				}
			}
		}
	}
	return false
}
