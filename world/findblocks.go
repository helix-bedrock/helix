package world

import (
	"cmp"
	"slices"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// EachChunk calls fn for each chunk the region holds, in a repeatable order.
// Runs: owner.
func (r *Region) EachChunk(fn func(pos mcdb.ChunkPos)) {
	list := make([]mcdb.ChunkPos, 0, len(r.chunks))
	for pos := range r.chunks {
		list = append(list, pos)
	}
	slices.SortFunc(list, func(a, b mcdb.ChunkPos) int {
		if c := cmp.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return cmp.Compare(a[1], b[1])
	})
	for _, pos := range list {
		fn(pos)
	}
}

// FindBlocks calls fn for each block of the chunk at pos on layer 0 that want
// accepts. want is asked once per palette entry, so a chunk without any is cheap.
// fn may change blocks. Runs: owner.
func (r *Region) FindBlocks(pos mcdb.ChunkPos, want func(block uint32) bool, fn func(p cube.Pos, block uint32)) {
	c, ok := r.chunks[pos]
	if !ok {
		return
	}
	type found struct {
		p     cube.Pos
		block uint32
	}
	var hits []found
	baseX, baseZ := int(pos[0])<<4, int(pos[1])<<4
	for i, sub := range c.col.Chunk.Sub() {
		if sub == nil || len(sub.Layers()) == 0 {
			continue
		}
		layer := sub.Layers()[0]
		palette := layer.Palette()
		any := false
		for j := range palette.Len() {
			if want(palette.Value(uint16(j))) { //nolint:gosec // palettes are small
				any = true
				break
			}
		}
		if !any {
			continue
		}
		for x := range byte(16) {
			for z := range byte(16) {
				for y := range byte(16) {
					if b := layer.At(x, y, z); want(b) {
						hits = append(hits, found{cube.Pos{baseX + int(x), r.d.r[0] + i<<4 + int(y), baseZ + int(z)}, b})
					}
				}
			}
		}
	}
	for _, h := range hits {
		fn(h.p, h.block)
	}
}

// subEmpty reports whether every layer of sub is all air.
func subEmpty(sub *chunk.SubChunk, air uint32) bool {
	if sub == nil {
		return true
	}
	for _, l := range sub.Layers() {
		if p := l.Palette(); p.Len() != 1 || p.Value(0) != air {
			return false
		}
	}
	return true
}

// ColumnTop walks the column x, z down from the top of its highest sub chunk holding a block
// and returns the Y above the first cell for which stop, given the cell's two layers, is true;
// the bottom of the world if none is. BDS's rain height map is found this way. false if the
// chunk is not loaded in this region. Runs: owner.
func (r *Region) ColumnTop(x, z int, stop func(layer0, layer1 uint32) bool) (int, bool) {
	c, ok := r.chunks[mcdb.ChunkPos{int32(x >> 4), int32(z >> 4)}] //nolint:gosec // block X and Z fit int32 chunks
	if !ok {
		return 0, false
	}
	air := r.d.conf.Blocks.Air()
	subs := c.col.Chunk.Sub()
	bx, bz := byte(x&15), byte(z&15) //nolint:gosec // 0 to 15
	// The sub chunks above the highest one holding a block are all empty: start there when
	// it is known (only read here, as this may run in a Parallel phase).
	from := len(subs) - 1
	if top, ok := c.knownTop(); ok {
		from = top
	}
	for i := from; i >= 0; i-- {
		if subEmpty(subs[i], air) {
			continue
		}
		layers := subs[i].Layers()
		for y := 15; y >= 0; y-- {
			b0, b1 := layers[0].At(bx, byte(y), bz), air //nolint:gosec // 0 to 15
			if len(layers) > 1 {
				b1 = layers[1].At(bx, byte(y), bz) //nolint:gosec // 0 to 15
			}
			if stop(b0, b1) {
				return i<<4 + y + 1 + r.d.r[0], true
			}
		}
	}
	return r.d.r[0], true
}

// FindBlocksIn calls fn for each block on layer 0 with lo <= pos <= hi, in the chunks this
// region holds, that want accepts. want is asked once per palette entry of each sub-chunk
// the box touches, so sub-chunks holding none of the blocks are skipped without reading
// them; nothing outside the box is read. fn must not change blocks. Runs: owner.
func (r *Region) FindBlocksIn(lo, hi cube.Pos, want func(block uint32) bool, fn func(p cube.Pos, block uint32)) {
	if !r.ticking.Load() {
		return
	}
	lo[1], hi[1] = max(lo[1], r.d.r[0]), min(hi[1], r.d.r[1])
	for cx := lo[0] >> 4; cx <= hi[0]>>4; cx++ {
		for cz := lo[2] >> 4; cz <= hi[2]>>4; cz++ {
			c, ok := r.chunks[mcdb.ChunkPos{int32(cx), int32(cz)}] //nolint:gosec // block X and Z fit int32 chunks
			if !ok {
				continue
			}
			subs := c.col.Chunk.Sub()
			for si := (lo[1] - r.d.r[0]) >> 4; si <= (hi[1]-r.d.r[0])>>4 && si < len(subs); si++ {
				sub := subs[si]
				if si < 0 || sub == nil || len(sub.Layers()) == 0 {
					continue
				}
				layer := sub.Layers()[0]
				palette := layer.Palette()
				found := false
				for j := range palette.Len() {
					if want(palette.Value(uint16(j))) { //nolint:gosec // palettes are small
						found = true
						break
					}
				}
				if !found {
					continue
				}
				baseY := r.d.r[0] + si<<4
				for x := max(lo[0], cx<<4); x <= min(hi[0], cx<<4+15); x++ {
					for z := max(lo[2], cz<<4); z <= min(hi[2], cz<<4+15); z++ {
						for y := max(lo[1], baseY); y <= min(hi[1], baseY+15); y++ {
							if b := layer.At(byte(x&15), byte(y-baseY), byte(z&15)); want(b) { //nolint:gosec // masked to a sub-chunk
								fn(cube.Pos{x, y, z}, b)
							}
						}
					}
				}
			}
		}
	}
}
