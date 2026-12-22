package world

import (
	"fmt"
	"maps"
	"slices"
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

// unsavedChunk is an unloaded chunk the store did not take.
type unsavedChunk struct {
	// snap is what is to be stored. It is never changed.
	snap *chunk.Column
	// live are its block entities as they were, those with their data on disk included.
	live []loadedBlockEntity
	// network is what the client gets of them.
	network []chunk.BlockEntity
}

// column returns the chunk as a store would have loaded it, without its block entities:
// they are in live.
func (u *unsavedChunk) column() *chunk.Column {
	col := *u.snap
	col.Chunk = u.snap.Chunk.Snapshot()
	col.Entities = slices.Clone(col.Entities)
	col.ScheduledBlocks, col.RandomTicks = slices.Clone(col.ScheduledBlocks), slices.Clone(col.RandomTicks)
	col.BlockEntities, col.KeepBlockEntities, col.KeepBlockEntitiesAt = nil, false, nil
	return &col
}

// storeChunk stores a copy of c, and players with it, and notes on c whether the store took
// it. Runs: the chunk's worker.
func (d *Dimension) storeChunk(c *Chunk, snap *chunk.Column, players []mcdb.LinkedPlayer) {
	start := time.Now()
	if f := c.unstored; f != nil && snap.KeepBlockEntities {
		// The block entities it would leave as stored never got there.
		snap.BlockEntities, snap.KeepBlockEntities, snap.KeepBlockEntitiesAt = f.BlockEntities, f.KeepBlockEntities, f.KeepBlockEntitiesAt
	}
	err := d.storeSnapshot(c.pos, snap, players)
	c.saveCost.Store(int64(time.Since(start)))
	if err != nil {
		c.unstored = snap
		c.saveFailed.Store(true)
		if c.saveFails.Add(1) == 1 {
			d.log.Error("save chunk, trying again later", "pos", c.pos, "err", err)
		}
		return
	}
	if c.unstored != nil {
		c.unstored = nil
		c.saveFailed.Store(false)
		d.log.Info("chunk saved after failed tries", "pos", c.pos, "failed", c.saveFails.Swap(0))
	}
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
	if c.saving.Load() == 0 && !c.saveFailed.Load() {
		return
	}
	d.pool.do(c.pos, prioSave, func() {
		if c.unstored == nil {
			return
		}
		u := &unsavedChunk{snap: c.unstored, network: c.networkBlockEntities(), live: make([]loadedBlockEntity, 0, len(c.blockEntities))}
		for pos, be := range c.blockEntities {
			u.live = append(u.live, loadedBlockEntity{pos: pos, be: be})
		}
		d.unsavedMu.Lock()
		defer d.unsavedMu.Unlock()
		if d.unsaved == nil {
			d.unsaved = map[mcdb.ChunkPos]*unsavedChunk{}
		}
		d.unsaved[c.pos] = u
		if !d.unsavedWaits {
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
	if len(d.unsaved) == 0 {
		d.unsavedWaits = false
		return
	}
	for pos := range d.unsaved {
		d.pool.do(pos, prioAutoSave, func() { d.unsavedAt(pos) })
	}
	d.unsavedWait = min(2*d.unsavedWait, maxUnsavedRetry)
	time.AfterFunc(d.unsavedWait, d.retryUnsaved)
}

// unsavedAt tries to store the unloaded chunk kept at pos, and returns it if the store still
// refuses it; nil when there is none to load instead of the stored one. Runs: the chunk's
// worker.
func (d *Dimension) unsavedAt(pos mcdb.ChunkPos) *unsavedChunk {
	d.unsavedMu.Lock()
	u := d.unsaved[pos]
	d.unsavedMu.Unlock()
	if u == nil || d.storeSnapshot(pos, u.snap, nil) != nil {
		return u
	}
	d.forgetUnsaved(pos, u)
	d.log.Info("chunk saved after failed tries", "pos", pos)
	return nil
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
