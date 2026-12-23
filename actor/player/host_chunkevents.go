package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// ChunkLoadEvent is a chunk loaded into the world whole, as the players' simulation distance
// and the dimensions' tickets hold it: read from the world's save, or just generated (New).
// Its blocks, block entities and entities are there to read and change. A chunk loaded only
// because a dispenser at the border of that distance reaches it gets its saved entities when it
// first ticks. Runs: the chunk's region.
type ChunkLoadEvent struct {
	Region *world.Region
	Pos    mcdb.ChunkPos
	// New is true for a chunk generated now, never saved before.
	New bool
}

// OnChunkLoad listens to chunks loading.
func OnChunkLoad(s *Setup, fn func(e *ChunkLoadEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.chunkLoadEv, fn, p, opts...)
}

// ChunkUnloadEvent is a chunk about to unload, nothing holding it any more: what changes in it
// now is saved with it. Runs: the chunk's region.
type ChunkUnloadEvent struct {
	Region *world.Region
	Pos    mcdb.ChunkPos
}

// OnChunkUnload listens to chunks unloading.
func OnChunkUnload(s *Setup, fn func(e *ChunkUnloadEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.chunkUnloadEv, fn, p, opts...)
}

// chunkHooks hears the dimensions' chunks load and unload for the points of interest and the
// events.
func (h *Host) chunkHooks() *world.ChunkHooks {
	return &world.ChunkHooks{
		Loaded: func(r *world.Region, pos mcdb.ChunkPos, generated bool) {
			h.poiChunkLoaded(r, pos)
			if g := h.game; g != nil && g.chunkLoadEv.Has() {
				g.chunkLoadEv.fire(&ChunkLoadEvent{Region: r, Pos: pos, New: generated})
			}
		},
		Unloading: func(r *world.Region, pos mcdb.ChunkPos) {
			if g := h.game; g != nil && g.chunkUnloadEv.Has() {
				g.chunkUnloadEv.fire(&ChunkUnloadEvent{Region: r, Pos: pos})
			}
		},
	}
}

// chunkCorner is the north-west corner of the chunk at pos, at y 0.
func chunkCorner(pos mcdb.ChunkPos) cube.Pos { return cube.Pos{int(pos[0]) << 4, 0, int(pos[1]) << 4} }
