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
	case <-time.After(10 * time.Second):
		t.Fatal("the work waiting for a chunk the merge brought in loaded never ran")
	}
	// A region's count is published at the end of its tick, so the merged region shows the
	// ticket's chunk once it has ticked.
	waitFor(t, "one region with the ticket's chunk", func() bool { return len(d.Regions()) == 1 && loadedChunks(d) == 1 })
	held.Release()
	waitFor(t, "the chunk to unload once the ticket goes", func() bool { return loadedChunks(d) == 0 })
}
