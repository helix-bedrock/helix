package world

import (
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Block returns the block at pos on layer, and false if its chunk is not
// loaded in this region or the call is made outside the region's tick. Above
// and below the dimension's range it is air, as BDS's BlockSource answers
// there, so entities fall through the bottom into the void instead of
// stopping as at an unloaded chunk. Runs: owner.
func (r *Region) Block(pos cube.Pos, layer uint8) (uint32, bool) {
	if pos[1] < r.d.r[0] || pos[1] > r.d.r[1] {
		if !r.ticking.Load() {
			return 0, false
		}
		if _, ok := r.chunks[mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)}]; !ok { //nolint:gosec // block X and Z fit int32 chunks
			return 0, false
		}
		return r.d.conf.Blocks.Air(), true
	}
	c, ok := r.chunkAt(pos)
	if !ok {
		return 0, false
	}
	return c.col.Chunk.Block(uint8(pos[0]&15), int16(pos[1]), uint8(pos[2]&15), layer), true //nolint:gosec // masked and range-checked
}

// ChunkCache remembers the chunk a reader last found in a region, so reads close together
// skip the region's chunk map. The zero value is empty. A cache belongs to one reader (one
// goroutine at a time); it holds the chunk until its next read, which drops it if the
// chunk left the region.
type ChunkCache struct {
	r     *Region
	drops uint64
	c     *Chunk
}

// cachedChunk is the chunk holding block column x, z, as Block finds it.
func (r *Region) cachedChunk(cc *ChunkCache, x, z int) (*Chunk, bool) {
	if !r.ticking.Load() {
		return nil, false
	}
	pos := mcdb.ChunkPos{int32(x >> 4), int32(z >> 4)} //nolint:gosec // block X and Z fit int32 chunks
	if cc.c != nil && cc.r == r && cc.drops == r.chunkDrops && cc.c.pos == pos {
		return cc.c, true
	}
	// A new cache (wire, an observer, one per call) starts from the region's own, which the
	// owner keeps warm, before the map. In parallel work the region's is not ours to read.
	if rc := &r.blocks; cc != rc && !r.parallel.Load() && rc.c != nil && rc.r == r && rc.drops == r.chunkDrops && rc.c.pos == pos {
		*cc = *rc
		return cc.c, true
	}
	c, ok := r.chunks[pos]
	if ok {
		*cc = ChunkCache{r: r, drops: r.chunkDrops, c: c}
	}
	return c, ok
}

// CachedBlock is Block, finding the chunk through cc first. Runs: owner.
func (r *Region) CachedBlock(cc *ChunkCache, pos cube.Pos, layer uint8) (uint32, bool) {
	if pos[1] < r.d.r[0] || pos[1] > r.d.r[1] {
		return r.Block(pos, layer)
	}
	c, ok := r.cachedChunk(cc, pos[0], pos[2])
	if !ok {
		return 0, false
	}
	return c.col.Chunk.Block(uint8(pos[0]&15), int16(pos[1]), uint8(pos[2]&15), layer), true //nolint:gosec // masked and range-checked
}

// CachedLayer returns the storage of the given layer of the sub chunk holding pos, finding the
// chunk through cc as CachedBlock does: nil with ok when the sub chunk has no such layer (all
// air there), false when Block would find no chunk or pos is outside the dimension's height.
// A reader can check the layer's palette once instead of reading each of its blocks: a block
// not in the palette is nowhere in the layer. The storage must not be changed and is valid
// only until the region's blocks next change. Runs: owner.
func (r *Region) CachedLayer(cc *ChunkCache, pos cube.Pos, layer uint8) (*chunk.PalettedStorage, bool) {
	if pos[1] < r.d.r[0] || pos[1] > r.d.r[1] {
		return nil, false
	}
	c, ok := r.cachedChunk(cc, pos[0], pos[2])
	if !ok {
		return nil, false
	}
	sub := c.col.Chunk.SubChunk(int16(pos[1])) //nolint:gosec // range-checked
	if sub.Empty() || len(sub.Layers()) <= int(layer) {
		return nil, true
	}
	return sub.Layers()[layer], true
}

// ChunkLoaded reports whether Block finds the chunk at pos in this region: it is loaded here
// and the region is ticking. Runs: owner.
func (r *Region) ChunkLoaded(pos mcdb.ChunkPos) bool {
	if !r.ticking.Load() {
		return false
	}
	_, ok := r.chunks[pos]
	return ok
}

// Owns reports whether the chunk at pos belongs to this region, loaded or not; another region or
// none has the others. Runs: owner.
func (r *Region) Owns(pos mcdb.ChunkPos) bool { return r.owns(pos) }

// ChunkHasBlock reports whether the chunk at pos holds block anywhere on layer 0, and
// whether the chunk is loaded in this region (has is false when it is not). Runs: owner.
func (r *Region) ChunkHasBlock(pos mcdb.ChunkPos, block uint32) (has, loaded bool) {
	if !r.ticking.Load() {
		return false, false
	}
	c, ok := r.chunks[pos]
	if !ok {
		return false, false
	}
	for _, sub := range c.col.Chunk.Sub() {
		if sub == nil || len(sub.Layers()) == 0 {
			continue
		}
		storage := sub.Layers()[0]
		i := storage.Palette().Index(block)
		if i < 0 {
			continue
		}
		// The palette can keep a block no cell uses any more, so the cells decide.
		for x := byte(0); x < 16; x++ {
			for y := byte(0); y < 16; y++ {
				for z := byte(0); z < 16; z++ {
					if storage.PaletteIndex(x, y, z) == uint16(i) { //nolint:gosec // i >= 0
						return true, true
					}
				}
			}
		}
	}
	return false, true
}

// Biome returns the ID of the biome at pos, and false if its chunk is not loaded in this region.
// Above and below the dimension's range it is the biome at the nearest height inside it. Runs:
// owner.
func (r *Region) Biome(pos cube.Pos) (int16, bool) {
	pos[1] = min(max(pos[1], r.d.r[0]), r.d.r[1])
	c, ok := r.chunkAt(pos)
	if !ok {
		return 0, false
	}
	return int16(c.col.Chunk.Biome(uint8(pos[0]&15), int16(pos[1]), uint8(pos[2]&15))), true //nolint:gosec // masked, clamped, and biome IDs fit int16
}

// SetBlock sets the block at pos on layer, as BDS's chunk does: setting
// air on layer 0 over a block holding something in its second layer (water
// in a waterlogged block) moves that down to layer 0 instead. A block that can
// hold a liquid, set where a water source is, keeps it in its second layer, and
// keeps water already there; any other block clears the second layer. When the
// state changes, the Ticker's Placed runs for the new block. Neighbours
// are not told; call UpdateNeighbours for that. It returns false, changing
// nothing, if the chunk is not loaded in this region or the call is made
// outside the region's tick, or if it would replace a block the world keeps (Config.Kept)
// with one of another type outside Forced. Runs: owner.
func (r *Region) SetBlock(pos cube.Pos, layer uint8, block uint32) bool {
	return r.write(pos, layer, block, true, false)
}

// Overwrite is SetBlock that replaces a block the world keeps as well: for what may change
// any block, such as a command. Runs: owner.
func (r *Region) Overwrite(pos cube.Pos, layer uint8, block uint32) bool {
	return r.write(pos, layer, block, true, true)
}

// Forced runs fn with every write of the region replacing blocks the world keeps as well, as
// Overwrite: for what may change any block and writes through code shared with the rest of
// the game, such as a command loading a structure. Runs: owner.
func (r *Region) Forced(fn func()) {
	r.forced++
	defer func() { r.forced-- }()
	fn()
}

// Keeps reports whether block is one only a forced write may replace (Config.Kept). Runs: any.
func (r *Region) Keeps(block uint32) bool { return r.d.flagged(block, r.d.conf.Kept) }

// flagged reports whether block's type has any of the block flags in mask. Runs: any.
func (d *Dimension) flagged(block uint32, mask uint64) bool {
	if mask == 0 {
		return false
	}
	t := d.conf.Blocks.PropertyTable()
	return int(block) < len(t) && t[block].TypeFlags&mask != 0
}

// MayWrite reports whether SetBlock of block on layer at pos would pass the world's keep rule:
// it puts no other type of block over one the world keeps, or it runs in Forced. For what
// must know before it writes, such as what drops the block it takes. Runs: owner.
func (r *Region) MayWrite(pos cube.Pos, layer uint8, block uint32) bool {
	if r.forced > 0 {
		return true
	}
	old, _ := r.Block(pos, layer)
	if !r.Keeps(old) {
		return true
	}
	was, _ := r.d.conf.Blocks.Type(old)
	now, _ := r.d.conf.Blocks.Type(block)
	return was == now
}

// SetState is SetBlock on layer 0 for a block that changes its own state, such as ice that cracks
// one stage on: nothing new is put down, so the Ticker's Placed does not run, as BDS's onPlace.
// Runs: owner.
func (r *Region) SetState(pos cube.Pos, block uint32) bool {
	return r.write(pos, 0, block, false, false)
}

// write is SetBlock, with placed for a block put down and without for a new state of the one
// there, and with forced replacing kept blocks too (Overwrite).
func (r *Region) write(pos cube.Pos, layer uint8, block uint32, placed, forced bool) bool {
	c, ok := r.chunkAt(pos)
	if !ok {
		if pos[1] >= r.d.r[0] && pos[1] <= r.d.r[1] && r.ticking.Load() {
			r.Reach(chunkAt(pos))
		}
		return false
	}
	if !forced && !r.MayWrite(pos, layer, block) {
		return false
	}
	air := r.d.conf.Blocks.Air()
	if layer == 0 && block == air {
		if extra, _ := r.Block(pos, 1); extra != air {
			r.set(c, pos, 1, air)
			block = extra
		}
	}
	old, _ := r.Block(pos, layer)
	if layer == 0 && block != air {
		r.keepWater(c, pos, old, block)
	}
	r.set(c, pos, layer, block)
	if layer == 0 && old != block {
		r.blockTypeChanged(c, pos, old, block)
	}
	if t := r.d.conf.Ticker; t != nil && placed && old != block {
		t.Placed(r, pos, block, layer)
	}
	return true
}

// keepWater is BDS's chunk setting a block over a second layer: old, the block being
// replaced, moves into the second layer if block holds it; else what is there stays
// only if block holds it.
func (r *Region) keepWater(c *Chunk, pos cube.Pos, old, block uint32) {
	air := r.d.conf.Blocks.Air()
	extra, _ := r.Block(pos, 1)
	switch {
	case r.HoldsLiquid(block, old):
		if extra != old {
			r.set(c, pos, 1, old)
			if t := r.d.conf.Ticker; t != nil {
				t.Placed(r, pos, old, 1)
			}
		}
	case extra != air && !r.HoldsLiquid(block, extra):
		r.set(c, pos, 1, air)
	}
}

// HoldsLiquid is BDS's test of block keeping liquid in its second layer: a block that
// can contain liquid, and a water source. Runs: any.
func (r *Region) HoldsLiquid(block, liquid uint32) bool {
	blocks := r.d.conf.Blocks
	if !blocks.Properties(block).CanContainLiquid || blocks.Properties(liquid).Material != registry.MaterialWater {
		return false
	}
	depth, _ := blocks.States(liquid)[statename.LiquidDepth].(int32)
	return depth == 0
}

// set changes the block at pos on layer and queues its update.
func (r *Region) set(c *Chunk, pos cube.Pos, layer uint8, block uint32) {
	old := c.col.Chunk.Block(uint8(pos[0]&15), int16(pos[1]), uint8(pos[2]&15), layer) //nolint:gosec // masked and range-checked
	r.lightChanged(c, pos, old, block)
	c.col.Chunk.SetBlock(uint8(pos[0]&15), int16(pos[1]), uint8(pos[2]&15), layer, block) //nolint:gosec // masked and range-checked
	r.updateBlock(pos, layer, block)
	c.dirty = true
	if r.source.e != nil {
		// A chunk's own ticks spread water, fire and plants over its border all the time, which
		// moves no item.
		r.touch(c)
	}
	c.netChanged()
	r.blockWrites++
	r.d.cache.drop(c.pos)
}

// BlockWrites counts every block set in the region so far: when it has not moved, every
// block read before reads the same now, so work done on them in a Parallel phase still holds
// in the apply after it. Runs: owner, or a Parallel phase.
func (r *Region) BlockWrites() uint64 { return r.blockWrites }

// UpdateNeighbours tells the six neighbours of pos that it changed, as
// BDS's updateNeighborsAt: for each, in BDS's order, the Ticker's
// NeighbourChanged runs for its block on layer 0, then for the one in its
// second layer, skipping air. Neighbours outside the region are skipped.
//
// A handler that changes a block and tells its neighbours runs UpdateNeighbours inside
// UpdateNeighbours, as BDS does. Beyond BDS: past maxUpdateDepth calls inside each other, the
// position waits on the region's list instead, and the outermost call tells its neighbours
// once the chain above has returned, so no chain can overflow the goroutine's stack, which
// would end the server with nothing to recover. No vanilla chain comes near the depth (the
// tallest is a column of the world's height), so vanilla's order is unchanged. A chain that
// never ends stops after maxDeferredUpdates waiting positions, with a warning, instead of
// holding the tick forever. Runs: owner.
func (r *Region) UpdateNeighbours(pos cube.Pos) {
	t := r.d.conf.Ticker
	if t == nil {
		return
	}
	if r.updateDepth >= maxUpdateDepth {
		r.deferred = append(r.deferred, pos)
		return
	}
	r.updateDepth++
	// Deferred, so a handler's panic, recovered further up, does not leave the depth raised.
	defer func() { r.updateDepth-- }()
	r.notifyNeighbours(t, pos)
	if r.updateDepth == 1 && len(r.deferred) > 0 {
		r.runDeferred(t)
	}
}

// notifyNeighbours runs NeighbourChanged for the six neighbours of pos, as UpdateNeighbours says.
func (r *Region) notifyNeighbours(t BlockTicker, pos cube.Pos) {
	air := r.d.conf.Blocks.Air()
	var cc ChunkCache
	for _, f := range direction.Updates() {
		n := pos.Side(f)
		for layer := range uint8(2) {
			if b, ok := r.CachedBlock(&cc, n, layer); ok && b != air {
				t.NeighbourChanged(r, n, pos, b, layer)
			}
		}
	}
}
