package world

import "github.com/helix-bedrock/world/mcdb"

// ChunkHooks hears chunks load into and unload from a dimension's regions: the chunks the
// players' simulation distance (with the chunks a dispenser at its edge reaches) and the dimension's tickets hold,
// loaded whole, not the ones only sent to players further away. Each runs on the owner of the region.
type ChunkHooks struct {
	// Loaded runs once the chunk at pos has loaded into r and is set up: its block entities,
	// entities and redstone with it (the saved entities of a chunk beside the simulation
	// distance come once it ticks). generated is true for a chunk just made, not read from
	// the store. Nil hears nothing.
	Loaded func(r *Region, pos mcdb.ChunkPos, generated bool)
	// Unloading runs as the chunk at pos is about to unload from r, before it is saved: what
	// changes in it now is saved with it. Nil hears nothing.
	Unloading func(r *Region, pos mcdb.ChunkPos)
}

// SetChunkHooks sets what hears the dimension's chunks load and unload; nil for nothing. Runs:
// anywhere.
func (d *Dimension) SetChunkHooks(h *ChunkHooks) { d.chunkHooks.Store(h) }

// chunkLoaded tells the hooks the chunk at pos loaded into r.
func (r *Region) chunkLoaded(pos mcdb.ChunkPos, generated bool) {
	if h := r.d.chunkHooks.Load(); h != nil && h.Loaded != nil {
		h.Loaded(r, pos, generated)
	}
}

// chunkUnloading tells the hooks the chunk at pos is about to unload from r.
func (r *Region) chunkUnloading(pos mcdb.ChunkPos) {
	if h := r.d.chunkHooks.Load(); h != nil && h.Unloading != nil {
		h.Unloading(r, pos)
	}
}
