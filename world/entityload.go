package world

import (
	"slices"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// EntityLoader takes a saved entity of the chunk at pos that just loaded into
// r, normally with [Region.AddLoadedEntity]. False leaves it saved in the chunk
// as it is, as for entity types the engine does not run yet.
type EntityLoader func(r *Region, pos mcdb.ChunkPos, saved chunk.Entity) bool

// SetEntityLoader sets who turns saved entities into live ones. Set it before
// any player joins: chunks loaded earlier keep their entities saved. Runs:
// anywhere.
func (d *Dimension) SetEntityLoader(fn EntityLoader) { d.entityLoader.Store(&fn) }

// AddLoadedEntity adds an entity from the saved data of the chunk at pos,
// which it stays in whatever its position says, until it moves, the chunk ticks or the
// world checks every entity's chunk (see Region.settleStrays). Runs: only in an EntityLoader.
func (r *Region) AddLoadedEntity(pos mcdb.ChunkPos, conf EntityConfig) *Entity {
	e := &Entity{d: r.d, conf: conf, pos: conf.Pos, rot: conf.Rot, chunk: pos}
	r.d.sched.checks.Add(1)
	if chunkOf(conf.Pos) != pos {
		e.stray, e.strayAt = true, r.d.sched.checks.Load()
	}
	r.addEntity(e)
	return e
}

// loadEntities offers the saved entities of a chunk that just loaded to the
// EntityLoader and leaves those it did not take. It reports whether it took
// any.
func (r *Region) loadEntities(c *Chunk) bool {
	load := r.d.entityLoader.Load()
	if load == nil {
		return false
	}
	took := false
	before := r.d.sched.entries.Load()
	kept := c.col.Entities[:0]
	for _, saved := range c.col.Entities {
		if (*load)(r, c.pos, saved) {
			took = true
			continue
		}
		kept = append(kept, saved)
	}
	c.col.Entities = kept
	if took {
		r.turnLoaded(c.pos, before)
	}
	return took
}

// turnLoaded turns round the chunk's list of the entities that came into it after the count of
// entries before: those just loaded. On BDS 1.26.70 projectiles loaded with a chunk fly the
// last saved first, however often they were saved and loaded, while their other ticks stay the
// newest first (measured, helix-bedrock/helix#63).
func (r *Region) turnLoaded(pos mcdb.ChunkPos, before uint64) {
	list := r.byChunk[pos]
	n := len(list)
	for n > 0 && list[n-1].entered > before {
		n--
	}
	loaded := slices.Clone(list[n:])
	for _, e := range loaded {
		dropFrom(r.byChunk, pos, e)
		r.dropListed(e)
	}
	for _, e := range slices.Backward(loaded) {
		e.entered = 0
		r.indexChunk(e)
	}
}

// holdsSaved reports whether a live entity in the chunk at pos is saved with
// it.
func (r *Region) holdsSaved(pos mcdb.ChunkPos) bool {
	for _, e := range r.byChunk[pos] {
		if e.conf.Save != nil {
			return true
		}
	}
	return false
}

// entitiesToSave returns the chunk's saved entities the engine does not run
// plus the live ones, the oldest first, and whether there were any live ones. All of it is the
// save's own: a store writes in the data on a worker, while the chunk's may still be loaded from.
func (r *Region) entitiesToSave(c *Chunk) ([]chunk.Entity, bool) {
	all := cloneEntities(c.col.Entities)
	live := false
	here := slices.Clone(r.byChunk[c.pos])
	if c != r.unloading {
		// Those that join at the next turn are in the world for whoever added them: what they
		// hold is gone from there. One from another region is still in what it left (eachAdd).
		r.eachAdd(c.pos, func(e *Entity) { here = append(here, e) })
	}
	slices.SortFunc(here, byRuntimeID)
	for _, e := range here {
		// One removed this tick is still in the lists: what it held is elsewhere by now.
		if e.conf.Save == nil || e.gone || e.Removed() {
			continue
		}
		if saved, ok := e.save(); ok {
			all = append(all, saved)
			live = true
		}
	}
	return all, live
}

// takeAdds puts the entities waiting to join the region in it without waiting for its next
// drain, so they tick this tick: those of the chunk at pos, or of every chunk if all is set. An
// entity whose chunk is not loaded, or has other work queued before it, waits for the drain. Work
// queued before the chunk's turn to tick does not hold up what its blocks add: that is something
// else, a command's or a plugin's, and must not make a block's entity a tick late. Runs: owner, while nothing goes through the entity lists.
func (r *Region) takeAdds(pos mcdb.ChunkPos, all bool) {
	if !r.addsWait.Load() {
		return
	}
	r.inMu.Lock()
	kept, waits := r.in[:0], false
	turn := r.chunkTurn.Load()
	for _, q := range r.in {
		if q.add != nil && (all || q.pos == pos) && r.chunks[q.pos] != nil && !queuedAt(kept, q.pos, !all && q.turn == turn, turn) {
			r.adding = append(r.adding, q.add)
			if q.pass != nil {
				// Its chunk has loaded since.
				g := r.chunks[q.pos].tieGroup()
				g.passages = append(g.passages, q.pass)
			}
			continue
		}
		waits = waits || q.add != nil
		kept = append(kept, q)
	}
	clear(r.in[len(kept):])
	r.in = kept
	r.addsWait.Store(waits)
	r.inMu.Unlock()
	for i, e := range r.adding {
		r.adding[i] = nil
		r.addNew(e, all)
	}
	r.adding = r.adding[:0]
}

// queuedAt reports whether list holds work at the chunk at pos, only what was queued in the chunk
// turn given if inTurn is set.
func queuedAt(list []entry, pos mcdb.ChunkPos, inTurn bool, turn uint64) bool {
	for i := range list {
		if list[i].at && list[i].pos == pos && (!inTurn || list[i].turn == turn) {
			return true
		}
	}
	return false
}

// unloadChunkEntities unloads the entities of a chunk that unloads, except
// players', which go with their viewers.
func (r *Region) unloadChunkEntities(pos mcdb.ChunkPos) {
	var out []*Entity
	for _, e := range r.byChunk[pos] {
		if e.conf.Viewer == nil {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return
	}
	r.entities = slices.DeleteFunc(r.entities, func(e *Entity) bool { return slices.Contains(out, e) })
	r.syncPlayers()
	for _, e := range out {
		r.removeEntity(e)
		r.d.mu.Lock()
		e.setRegion(nil)
		r.d.mu.Unlock()
		unload(e)
	}
}

// unload ends an entity that is in no region's lists any more.
func unload(e *Entity) {
	e.gone = true
	if e.pass != nil {
		e.d.saves.abandon(e.pass)
		e.pass = nil
	}
	e.d.sched.giveSlots(e)
	e.d.roll.drop(e)
	e.inMu.Lock()
	e.unloaded = true
	o := e.orders
	e.inMu.Unlock()
	if o != nil && o.waiting() {
		e.d.runOrdersAt(e.chunk, e.conf.UniqueID, o, findTries)
	}
	if e.conf.Unloaded != nil {
		e.conf.Unloaded(e)
	}
}
