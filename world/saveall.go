package world

import (
	"sync"

	"github.com/helix-bedrock/world/mcdb"
)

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
