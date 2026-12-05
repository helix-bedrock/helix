package world

import (
	"testing"
	"time"

	"github.com/helix-bedrock/world/mcdb"
)

// A region waiting for a chunk whose section another region claimed first, as one RunAt
// made while that section had no owner yet, merges with the region that loaded the chunk
// meanwhile: the waiting work still runs, though no arrival is left to run it.
func TestMergeRunsWorkForLoadedChunk(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	held := d.KeepLoaded(Box(0, 0, 15, 15), false)
	defer held.Release()
	waitFor(t, "the ticket's chunk", func() bool { return loadedChunks(d) == 1 })

	// What RunAt does for a section nobody owns, as it was before the ticket's region
	// claimed it.
	ran := make(chan struct{})
	d.mu.Lock()
	o := d.newRegion(time.Now())
	o.post(entry{fn: func(*Region) { close(ran) }, pos: mcdb.ChunkPos{0, 0}, at: true, load: true})
	d.schedule(o)
	d.mu.Unlock()
	select {
	case <-ran:
	case <-time.After(time.Minute):
		t.Fatal("the work waiting for a chunk the merge brought in loaded never ran")
	}
	// A region's count is published at the end of its tick, so the merged region shows the
	// ticket's chunk once it has ticked.
	waitFor(t, "one region with the ticket's chunk", func() bool { return len(d.Regions()) == 1 && loadedChunks(d) == 1 })
	held.Release()
	waitFor(t, "the chunk to unload once the ticket goes", func() bool { return loadedChunks(d) == 0 })
}

// A region holding a chunk in a section another region owns waits to merge with that region.
// When the owner lets the section go first, the waiting region claims it, and the chunk it
// holds there still loads, though no merge is left to load it.
func TestClaimedSectionLoadsHeldChunk(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	held := d.KeepLoaded(Box(0, 0, 15, 15), false)
	defer held.Release()
	waitFor(t, "the ticket's chunk", func() bool { return loadedChunks(d) == 1 })

	// A chunk far away, in a section an idle region owns, held by the ticket's region; the
	// owner then lets the section go before the holder's tick ends.
	far := mcdb.ChunkPos{40, 40}
	s := d.sectionOf(far)
	runAt(t, d, mcdb.ChunkPos{0, 0}, func(r *Region) {
		d.mu.Lock()
		o := d.newRegion(time.Now())
		d.claim(o, s)
		d.mu.Unlock()
		r.hold(far)
		d.mu.Lock()
		delete(d.sections, s)
		delete(o.sections, s)
		d.kill(o)
		d.mu.Unlock()
	})
	waitFor(t, "the held chunk to load", func() bool { return loadedChunks(d) == 2 })
}
