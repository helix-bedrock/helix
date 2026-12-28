package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/world/mcdb"
)

// DimensionInside is the private state of a Dimension that the tests in test/ look at.
type DimensionInside struct {
	// Areas is how many different declared areas there are. Runs: anywhere.
	Areas func() int
	// AreasLoaded is how many chunks the declared areas themselves hold loaded. Runs: anywhere.
	AreasLoaded func() int
	// Loading reports whether the work on the chunk at pos (load or save) has not ended yet.
	// Runs: anywhere.
	Loading func(pos mcdb.ChunkPos) bool
	// PostViewer runs fn on the region v is in, on its next tick. Runs: anywhere.
	PostViewer func(v *Viewer, fn func(*Region))
	// EntityChunks is how many chunks r keeps a list of entities for. Runs: r's region.
	EntityChunks func(r *Region) int
	// Unsaved is how many unloaded chunks the store refused and the dimension still keeps.
	// Runs: anywhere.
	Unsaved func() int
	// WriteDown writes down the entities of a chunk of r as its release does, and reports whether
	// there were any. Runs: r's region.
	WriteDown func(r *Region, pos mcdb.ChunkPos) bool
	// DropWritten forgets what WriteDown wrote down of the chunk at pos. Runs: anywhere.
	DropWritten func(pos mcdb.ChunkPos)
	// Report tells of every chunk that is loaded and not in want, or in want and not loaded, what
	// its region and the players waiting for it know of it. Runs: anywhere but on a region.
	Report func(v *Viewer, want []mcdb.ChunkPos) string
}

// Inside gives the engine's own tests the Dimension's private state. A Key that is not valid gets
// an empty DimensionInside.
func (d *Dimension) Inside(k inside.Key) DimensionInside {
	if !k.Valid() {
		return DimensionInside{}
	}
	return DimensionInside{
		Areas:        d.areas.count,
		AreasLoaded:  d.areas.loadedCount,
		Loading:      d.pool.has,
		PostViewer:   d.postViewer,
		EntityChunks: func(r *Region) int { return len(r.byChunk) },
		Unsaved:      func() int { return len(d.unsavedChunks()) },
		WriteDown: func(r *Region, pos mcdb.ChunkPos) bool {
			some := r.restEntities(pos)
			r.restDone(pos)
			return some
		},
		DropWritten: func(pos mcdb.ChunkPos) {
			d.roll.mu.Lock()
			defer d.roll.mu.Unlock()
			d.rest.drop(pos)
		},
		Report: func(v *Viewer, want []mcdb.ChunkPos) string { return chunkReport(d, v, want) },
	}
}

// EntityInside is the private state of an Entity that the tests in test/ look at.
type EntityInside struct {
	// Listed is how often r has the entity in its lists of the chunk at pos: in the one of all
	// entities, and in the one of the actors, where every actor counts. Runs: r's region.
	Listed func(r *Region, pos mcdb.ChunkPos) (all, actors int)
	// Waits reports whether the entity waits in a chunk its position has left, and how many of r do.
	// Runs: r's region.
	Waits func(r *Region) (bool, int)
}

// Inside gives the engine's own tests the Entity's private state. A Key that is not valid gets an
// empty EntityInside.
func (e *Entity) Inside(k inside.Key) EntityInside {
	if !k.Valid() {
		return EntityInside{}
	}
	return EntityInside{
		Listed: func(r *Region, pos mcdb.ChunkPos) (all, actors int) {
			for _, o := range r.byChunk[pos] {
				if o == e {
					all++
				}
			}
			if l := r.actorsByChunk.lists[pos]; l != nil {
				actors = len(l.ents)
			}
			return all, actors
		},
		Waits: func(r *Region) (bool, int) { return e.stray, len(r.strays) },
	}
}

// InsideView gives the engine's own tests the chunks of a view of radius r around centre, nil for a
// Key that is not valid. Runs: anywhere.
func InsideView(k inside.Key, centre mcdb.ChunkPos, r int32) []mcdb.ChunkPos {
	if !k.Valid() {
		return nil
	}
	return chunksInRadius(nil, centre, r)
}

// InsideZone gives the engine's own tests the chunks that tick round a player in the chunk centre at
// simulation distance r, nil for a Key that is not valid. Runs: anywhere.
func InsideZone(k inside.Key, centre mcdb.ChunkPos, r int32) []mcdb.ChunkPos {
	if !k.Valid() {
		return nil
	}
	return chunksSimulated(nil, centre, r)
}

// chunkReport tells of every chunk that is loaded and not in want, or in want and not loaded,
// what its region and the players waiting for it know of it.
func chunkReport(d *Dimension, v *Viewer, want []mcdb.ChunkPos) string {
	var b strings.Builder
	d.mu.Lock()
	regions := slices.Clone(d.regions)
	d.mu.Unlock()
	for _, r := range regions {
		d.mu.Lock()
		fmt.Fprintf(&b, "\nregion %d: state %d, %d sections, published %d chunks", r.id, r.state, len(r.sections), r.info.Chunks)
		d.mu.Unlock()
		done := make(chan struct{})
		r.post(entry{fn: func(r *Region) {
			defer close(done)
			fmt.Fprintf(&b, ", has %d", len(r.chunks))
			tell := func(pos mcdb.ChunkPos, what string) {
				c, loaded := r.chunks[pos]
				d.loadMu.Lock()
				fmt.Fprintf(&b, "\n  %v %s: owned %v, loaded %v, holds %d, loading %v, awaiting %d, waiters %d, pending %v, viewer waits %v, has it %v",
					pos, what, r.owns(pos), loaded, r.holds[pos], r.loading[pos] != nil, len(r.awaiting[pos]), len(d.waiters[pos]), d.pending[pos],
					v.waiting[pos], v.held[pos])
				d.loadMu.Unlock()
				if c != nil {
					fmt.Fprintf(&b, ", dirty %v, saving %d, discard %v", c.dirty, c.saving.Load(), c.discard)
				}
			}
			for _, pos := range want {
				if r.chunks[pos] == nil && r.owns(pos) {
					tell(pos, "not loaded")
				}
			}
			for pos := range r.chunks {
				if !slices.Contains(want, pos) {
					tell(pos, "too many")
				}
			}
		}})
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			return b.String() + ", never ticked"
		}
	}
	return b.String()
}
