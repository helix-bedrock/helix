package world

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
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

// A region waiting to merge with a ticking neighbour is taken in by a third region that ends
// its tick meanwhile. The merge it waited for still happens once the neighbour's tick ends:
// left apart, neither would ever find the other's chunks.
func TestMergeWaitsForAbsorbedNeighbour(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	d.mu.Lock()
	defer d.mu.Unlock()
	// Three sections in a row, each a region's, with work left so that none of them ends.
	row := [3]sectionPos{{50, 0}, {51, 0}, {52, 0}}
	var regions [3]*Region
	for i := range regions {
		regions[i] = d.newRegion(time.Now())
		regions[i].post(entry{fn: func(*Region) {}})
	}
	ticking, waiting, third := regions[0], regions[1], regions[2]
	d.claim(ticking, row[0])
	d.maintain(ticking)
	ticking.state = stateTicking
	d.claim(waiting, row[1])
	d.maintain(waiting)
	d.claim(third, row[2])
	d.maintain(third)
	ticking.state = stateReady
	d.maintain(ticking)
	d.settleParked()
	for _, s := range row[1:] {
		if d.sections[s] != d.sections[row[0]] {
			t.Errorf("section %v is not in the region of the section beside it", s)
		}
	}
}

// An entity added right after its chunk is kept loaded stays, though nobody owned the section
// yet: both go to one region, in the order asked for. Two regions may tick in any order, and an
// entity that comes first leaves with its chunk before the hold is there.
func TestEntityAfterKeepLoadedStays(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	still, ok := d.Hold() // nothing ticks between the two
	if !ok {
		t.Fatal("no hold")
	}
	hold := d.KeepLoaded(Box(0, 0, 15, 15), true)
	defer hold.Release()
	e := d.AddEntity(EntityConfig{UniqueID: 1, RuntimeID: 1, Pos: mgl32.Vec3{8, 0, 8}})
	if n := len(d.Regions()); n != 1 {
		t.Errorf("%d regions for one chunk, want 1", n)
	}
	still.Release()
	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		if e.Region() != r {
			t.Error("the entity is not in the region of its chunk")
		}
	})
}

// A ticket released before its region ever ticked leaves nothing behind: the sections claimed
// for it have no owner again.
func TestReleasedTicketLeavesNoRegion(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	still, ok := d.Hold()
	if !ok {
		t.Fatal("no hold")
	}
	d.KeepLoaded(Box(0, 0, 1000, 15), true).Release()
	still.Release()
	waitFor(t, "every region to end", func() bool { return len(d.Regions()) == 0 })
}
