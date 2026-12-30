package world

import (
	"github.com/helix-bedrock/world/mcdb"
)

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
)

// save saves c if its blocks changed, or with ticks set, if its tick queues
// changed or it has or had live entities: they are saved with the blocks but
// do not make a save of their own every tick. A chunk saved less than its delay
// ago waits, the auto-save too (which then happens once it may), unless force:
// unloading and Close. While the store gets nothing (PlayerSaves.Pause) only one that unloads is saved, to be kept.
func (r *Region) save(c *Chunk, ticks, force bool) {
	if r.d.saves.paused.Load() && c != r.unloading {
		return // still to be saved once the store takes it
	}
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
	s.ticks, s.randomTicks, s.operatorTicks = c.ticks.snapshot(), c.randomTicks.snapshot(), c.operatorTicks.snapshot()
	s.col.Tick, s.col.RandomTick = c.ticks.clock, c.randomTicks.clock
	return s
}
