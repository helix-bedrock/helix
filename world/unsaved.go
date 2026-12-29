package world

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// A save the store refuses (a full disk, a locked file) is never the end of the data. A
// loaded chunk turns dirty again and is saved later, less often the more it fails, and its
// block entities stay in memory. A chunk that unloaded is kept here until the store takes it
// or it loads again, from this copy instead of the older one on disk. Helix's own rule: the
// data outlives the disk trouble as long as the server runs.

const (
	// saveRetryTicks is how long a chunk waits after its first failed save, doubled with
	// each one after it.
	saveRetryTicks = 100
	// maxSaveRetryDoublings caps that wait: 80 seconds.
	maxSaveRetryDoublings = 4
	// unsavedRetry is how long unloaded chunks wait between tries, doubled while none
	// works, up to maxUnsavedRetry.
	unsavedRetry = 5 * time.Second
	// maxUnsavedRetry is the longest wait between those tries.
	maxUnsavedRetry = time.Minute
	// unsavedLoadRetry is how long the load of a chunk waits whose newest data the store
	// holds but cannot write yet (mcdb.ErrUnsaved).
	unsavedLoadRetry = time.Second
	// closeRetries and closeRetryWait are how often and how far apart Close tries again to
	// save what the store refused.
	closeRetries   = 3
	closeRetryWait = 1100 * time.Millisecond
)

// storeOrder keeps an older save of a chunk from being stored after a newer one: saves come from the
// chunk's worker, and from any other when it is tied to something (PlayerSaves).
type storeOrder struct {
	// mu is held while the store gets the chunk.
	mu sync.Mutex
	// stored is the last save the store took (chunkSave.seq). Guarded by mu.
	stored uint64
	// refused is the last save the store answered with an error. It may have it all the same, as when
	// only the work after a commit failed, with everything that save was tied to: an older one
	// must not go over it. Guarded by mu.
	refused uint64
}

// outdated reports whether the store has, or may have, a newer save than s, or s itself. A refused one
// is kept to be tried again, so nothing is lost by leaving older ones out. mu must be held.
func (o *storeOrder) outdated(s *chunkSave) bool { return s.seq <= o.stored || s.seq < o.refused }

// unsavedChunk is an unloaded chunk the store did not take.
type unsavedChunk struct {
	// save is what is to be stored. Its column is never changed.
	save *chunkSave
	// live are its block entities as they were, those with their data on disk included.
	live []loadedBlockEntity
	// network is what the client gets of them.
	network []chunk.BlockEntity
}

// column returns the chunk as a store would have loaded it, without its block entities:
// they are in live.
func (u *unsavedChunk) column() *chunk.Column {
	// Another chunk's worker may be storing it, with what it is tied to: a store writes in the data.
	u.save.c.order.mu.Lock()
	defer u.save.c.order.mu.Unlock()
	col := u.save.col
	col.Chunk = col.Chunk.Snapshot()
	// Tied to a player, the save may still be stored while the entities live on.
	col.Entities = cloneEntities(col.Entities)
	col.ScheduledBlocks, col.RandomTicks = slices.Clone(col.ScheduledBlocks), slices.Clone(col.RandomTicks)
	col.BlockEntities, col.KeepBlockEntities, col.KeepBlockEntitiesAt = nil, false, nil
	return &col
}

// storeChunk stores a copy of a chunk, with what it is tied to (PlayerSaves), and notes on the
// chunk whether the store took it. Runs: the chunk's worker.
func (d *Dimension) storeChunk(s *chunkSave) {
	start, c := time.Now(), s.c
	c.order.mu.Lock()
	if f := c.unstored; f != nil {
		// The block entities it would leave as stored never got there.
		takeBlockEntities(&s.col, &f.col)
		s.whole = s.whole || f.whole
	}
	c.order.mu.Unlock()
	if d.saves.join(s) {
		_ = d.saves.storeTied(tiedNode{at: s.at()}) // noted on the chunk
		return
	}
	if d.saves.paused.Load() {
		c.noteHeld(s)
		return
	}
	s.finish()
	c.order.mu.Lock()
	if !c.order.outdated(s) {
		c.noteStored(s, d.storeColumn(s))
	}
	c.order.mu.Unlock()
	c.saveCost.Store(int64(time.Since(start)))
}

// storeColumn gives a finished save to the store.
func (d *Dimension) storeColumn(s *chunkSave) error {
	if ls, ok := d.conf.Store.(mcdb.LinkedStore); ok && s.whole {
		return ls.StoreLinked([]mcdb.LinkedColumn{{Pos: s.c.pos, Dim: d.conf.Dim, Column: &s.col}}, nil)
	}
	return d.conf.Store.StoreColumn(s.c.pos, d.conf.Dim, &s.col)
}

// noteStored notes that the store took s, or refused it with err. c.order.mu must be held.
func (c *Chunk) noteStored(s *chunkSave, err error) {
	if err != nil {
		c.order.refused = max(c.order.refused, s.seq)
		c.unstored = s
		c.saveFailed.Store(true)
		if c.saveFails.Add(1) == 1 {
			c.d.log.Error("save chunk, trying again later", "pos", c.pos, "err", err)
		}
		return
	}
	c.order.stored = s.seq
	c.held.Store(false)
	if c.unstored != nil && c.unstored.seq <= s.seq {
		c.unstored = nil
		c.saveFailed.Store(false)
		if n := c.saveFails.Swap(0); n > 0 {
			c.d.log.Info("chunk saved after failed tries", "pos", c.pos, "failed", n)
		}
	}
}

// noteHeld notes that s waits to be stored: until then the chunk's data on disk is older.
func (c *Chunk) noteHeld(s *chunkSave) {
	c.order.mu.Lock()
	defer c.order.mu.Unlock()
	if s.seq > c.order.stored {
		c.unstored = s
		c.held.Store(true)
	}
}

// stored reports whether the store has the chunk as it was last saved. Runs: owner.
func (c *Chunk) stored() bool {
	return c.saving.Load() == 0 && !c.saveFailed.Load() && !c.held.Load()
}

// saveAgain marks a chunk whose last save failed as changed, to be saved again after a wait
// that grows with each failure. Runs: owner.
func (c *Chunk) saveAgain() {
	c.saveFailed.Store(false)
	c.dirty = true
	doublings := min(max(c.saveFails.Load()-1, 0), maxSaveRetryDoublings)
	c.saveWait = max(c.saveWait, saveRetryTicks<<doublings)
}

// keepUnstored queues a look at c, which has unloaded or is closing, once its saves are
// done: if the store did not take the last one, the chunk is kept to try again. Runs: the
// owner, after its last use of c.
func (d *Dimension) keepUnstored(c *Chunk) {
	if c.stored() {
		return
	}
	d.pool.do(c.pos, prioSave, func() {
		c.order.mu.Lock()
		defer c.order.mu.Unlock()
		if c.unstored == nil {
			return
		}
		c.unstored.finish() // it may load again from the copy
		u := &unsavedChunk{save: c.unstored, network: c.networkBlockEntities(), live: make([]loadedBlockEntity, 0, len(c.blockEntities))}
		for pos, be := range c.blockEntities {
			u.live = append(u.live, loadedBlockEntity{pos: pos, be: be})
		}
		d.unsavedMu.Lock()
		defer d.unsavedMu.Unlock()
		if d.unsaved == nil {
			d.unsaved = map[mcdb.ChunkPos]*unsavedChunk{}
		}
		d.unsaved[c.pos] = u
		if !d.unsavedWaits && !d.saves.paused.Load() {
			d.unsavedWaits, d.unsavedWait = true, unsavedRetry
			time.AfterFunc(d.unsavedWait, d.retryUnsaved)
		}
	})
}

// retryUnsaved tries to store every unloaded chunk the store refused, each on its worker, and
// comes back while there are any.
func (d *Dimension) retryUnsaved() {
	d.unsavedMu.Lock()
	defer d.unsavedMu.Unlock()
	if len(d.unsaved) == 0 || d.saves.paused.Load() {
		d.unsavedWaits = false
		return
	}
	for pos := range d.unsaved {
		d.pool.do(pos, prioSave, func() { d.unsavedAt(pos) })
	}
	d.unsavedWait = min(2*d.unsavedWait, maxUnsavedRetry)
	time.AfterFunc(d.unsavedWait, d.retryUnsaved)
}

// storeKept has the unloaded chunks kept while the store got nothing (PlayerSaves.Pause) stored now.
func (d *Dimension) storeKept() {
	d.unsavedMu.Lock()
	d.unsavedWaits, d.unsavedWait = true, unsavedRetry
	d.unsavedMu.Unlock()
	d.retryUnsaved()
}

// unsavedAt tries to store the unloaded chunk kept at pos, and returns it if the store still
// refuses it; nil when there is none to load instead of the stored one. Runs: the chunk's
// worker.
func (d *Dimension) unsavedAt(pos mcdb.ChunkPos) *unsavedChunk {
	d.unsavedMu.Lock()
	u := d.unsaved[pos]
	d.unsavedMu.Unlock()
	if u == nil || d.saves.paused.Load() {
		return u
	}
	var err error
	if at := (tiedPos{d.conf.Dim, pos}); d.saves.tied(at) {
		err = d.saves.storeTied(tiedNode{at: at})
	} else {
		err = d.storeUnsaved(u)
	}
	if err != nil {
		return u
	}
	d.forgetUnsaved(pos, u)
	return nil
}

// storeUnsaved gives the store the copy u, unless it has a newer save by now: u's chunk may have loaded
// from the copy meanwhile, and been saved by another chunk's worker with what it is tied to.
func (d *Dimension) storeUnsaved(u *unsavedChunk) error {
	o := u.save.c.order
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.outdated(u.save) {
		return nil
	}
	if err := d.storeColumn(u.save); err != nil {
		o.refused = max(o.refused, u.save.seq)
		return err
	}
	o.stored = u.save.seq
	d.log.Info("chunk saved after failed tries", "pos", u.save.c.pos)
	return nil
}

// forgetStored drops the unloaded chunk whose save, or a newer one, the store took.
func (d *Dimension) forgetStored(s *chunkSave) {
	d.unsavedMu.Lock()
	u := d.unsaved[s.c.pos]
	d.unsavedMu.Unlock()
	if u != nil && u.save.seq <= s.seq {
		d.forgetUnsaved(s.c.pos, u)
	}
}

// forgetUnsaved drops u, stored or loaded again.
func (d *Dimension) forgetUnsaved(pos mcdb.ChunkPos, u *unsavedChunk) {
	d.unsavedMu.Lock()
	defer d.unsavedMu.Unlock()
	if d.unsaved[pos] == u {
		delete(d.unsaved, pos)
		d.unsavedWait = unsavedRetry
	}
}

// unsavedChunks returns where the unloaded chunks the store refused are.
func (d *Dimension) unsavedChunks() []mcdb.ChunkPos {
	d.unsavedMu.Lock()
	defer d.unsavedMu.Unlock()
	return slices.Collect(maps.Keys(d.unsaved))
}

// flushAll stores what is left and flushes the store, trying again a few times when it
// refuses. The workers must have stopped.
func (d *Dimension) flushAll() error {
	for try := 0; ; try++ {
		for _, pos := range d.unsavedChunks() {
			d.unsavedAt(pos)
		}
		err := d.conf.Store.Flush()
		if err != nil {
			err = fmt.Errorf("world: %v: flush: %w", d.conf.Dim, err)
		}
		if n := len(d.unsavedChunks()); n > 0 && err == nil {
			err = fmt.Errorf("world: %v: %d chunks could not be saved", d.conf.Dim, n)
		}
		if err == nil || try == closeRetries {
			return err
		}
		time.Sleep(closeRetryWait)
	}
}

// SaveAll saves every loaded chunk that changed since it was last saved, with its entities and
// tick queues, as closing the dimension would. The channel it returns closes once all of them
// are in the store; the store itself is not flushed. A dimension that closes meanwhile saves
// them too. Runs: anywhere.
func (d *Dimension) SaveAll() <-chan struct{} {
	done := make(chan struct{})
	var wg sync.WaitGroup
	d.mu.Lock()
	if !d.closing {
		size := d.SectionChunks()
		for s, r := range d.sections {
			from := mcdb.ChunkPos{s[0] * size, s[1] * size}
			wg.Add(1)
			// Queued at a position of the section, the work follows it through merges and splits.
			r.post(entry{fn: func(r *Region) { r.saveSection(from, size, &wg) }, pos: from, at: true})
		}
	}
	d.mu.Unlock()
	for _, pos := range d.unsavedChunks() {
		wg.Add(1)
		d.pool.do(pos, prioSave, func() { defer wg.Done(); d.unsavedAt(pos) })
	}
	go func() {
		wg.Wait()
		close(done)
	}()
	return done
}

// saveSection saves the changed chunks of the section whose first chunk is from, and marks wg
// done once they are in the store. Runs: owner.
func (r *Region) saveSection(from mcdb.ChunkPos, size int32, wg *sync.WaitGroup) {
	defer wg.Done()
	for x := range size {
		for z := range size {
			c := r.chunks[mcdb.ChunkPos{from[0] + x, from[1] + z}]
			if c == nil {
				continue
			}
			r.save(c, true, true)
			if c.saving.Load() > 0 {
				// A chunk's jobs run in order, so this one comes after its saves.
				wg.Add(1)
				r.d.pool.do(c.pos, prioSave, wg.Done)
			}
		}
	}
}
