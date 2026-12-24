package world

import (
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// lightNode is a cell and the light it had, for taking light away.
type lightNode struct {
	pos   cube.Pos
	level uint8
}

// lightWork is a region's working space for relighting, kept between uses.
type lightWork struct {
	dirty   []cube.Pos
	columns []cube.Pos
	remove  []lightNode
	removed []cube.Pos
	buckets [MaxLight + 1][]cube.Pos
	// last is the chunk found last, so cells next to each other skip the map.
	lastPos   mcdb.ChunkPos
	lastChunk *Chunk
	// edits counts the block changes that changed light, for LightEdits.
	edits uint64
	// own and other are the light on both sides of a sub chunk's border, for joinLight.
	own, other [16]uint64
}

// lightChanged notes that the block at pos changed in a way that changes light.
func (r *Region) lightChanged(c *Chunk, pos cube.Pos, old, block uint32) {
	if c.light == nil || r.d.light.of(old) == r.d.light.of(block) {
		return
	}
	r.light.dirty = append(r.light.dirty, pos)
	r.light.edits++
}

// LightEdits counts the block changes in this region that changed light (a light source or
// a block that dims or stops light placed, broken or changed), since the region was made. A
// reader that saw a smaller count knows light may have changed; chunks loading in are not
// counted. Runs: owner.
func (r *Region) LightEdits() uint64 { return r.light.edits }

// flushLight relights what the block changes since the last flush touched. Runs: owner.
func (r *Region) flushLight() {
	w := r.light
	if len(w.dirty) == 0 {
		return
	}
	w.lastChunk = nil
	w.columns = w.columns[:0]
	for _, pos := range w.dirty {
		c := r.lightChunk(pos)
		if c == nil {
			continue
		}
		col := pos[0]&15 | (pos[2]&15)<<4
		old, now := c.light.height[col], r.columnHeight(c, pos[0]&15, pos[2]&15)
		if old == now {
			continue
		}
		c.light.height[col] = now
		for y := min(old, now); y < max(old, now); y++ {
			w.columns = append(w.columns, cube.Pos{pos[0], int(y), pos[2]})
		}
	}
	if r.d.light.sky {
		r.relightAll(true, w.dirty, w.columns)
	}
	r.relightAll(false, w.dirty, nil)
	w.dirty = w.dirty[:0]
}

// relight takes the light of kind away from the changed cells and everything lit
// through them, then fills it in again from what is left and from each cell's own
// light, as BDS's subtractive and additive passes do.
func (r *Region) relight(w *lightWork, sky bool, changed, more []cube.Pos) {
	w.remove, w.removed = w.remove[:0], w.removed[:0]
	for _, list := range [2][]cube.Pos{changed, more} {
		for _, pos := range list {
			c := r.lightChunk(pos)
			if c == nil {
				continue
			}
			l, _ := r.lightAt(sky, pos)
			r.setLight(c, sky, pos, 0)
			w.remove = append(w.remove, lightNode{pos, l})
			w.removed = append(w.removed, pos)
		}
	}
	for i := 0; i < len(w.remove); i++ {
		n := w.remove[i]
		for f := cube.Face(0); f < 6; f++ {
			q := n.pos.Side(f)
			lq, ok := r.lightAt(sky, q)
			if !ok || lq == 0 {
				continue
			}
			if lq < n.level {
				r.setLight(r.lightChunk(q), sky, q, 0)
				w.remove = append(w.remove, lightNode{q, lq})
				w.removed = append(w.removed, q)
				continue
			}
			w.buckets[lq] = append(w.buckets[lq], q)
		}
	}
	for _, pos := range w.removed {
		c := r.lightChunk(pos)
		if b := r.baseLight(c, sky, pos); b > 0 {
			if cur, _ := r.lightAt(sky, pos); b > cur {
				r.setLight(c, sky, pos, b)
				w.buckets[b] = append(w.buckets[b], pos)
			}
		}
	}
	r.spreadLight(w, sky)
}

// spreadLight spreads the light of kind queued in the buckets through the region's
// chunks, brightest first.
func (r *Region) spreadLight(w *lightWork, sky bool) {
	for level := MaxLight; level >= 2; level-- {
		for k := 0; k < len(w.buckets[level]); k++ {
			pos := w.buckets[level][k]
			if cur, _ := r.lightAt(sky, pos); int(cur) != level {
				continue
			}
			for f := cube.Face(0); f < 6; f++ {
				q := pos.Side(f)
				c := r.lightChunk(q)
				if c == nil {
					continue
				}
				a := int(absorption(r.cellLight(c, q)))
				if a >= level {
					continue
				}
				next := uint8(level - a) //nolint:gosec // 1 to 14
				if cur, _ := r.lightAt(sky, q); next > cur {
					r.setLight(c, sky, q, next)
					w.buckets[next] = append(w.buckets[next], q)
				}
			}
		}
		w.buckets[level] = w.buckets[level][:0]
	}
	w.buckets[1], w.buckets[0] = w.buckets[1][:0], w.buckets[0][:0]
}

// joinLight lets light across the sides between c, just loaded, and the chunks beside
// it in the region. Sub chunks with one light level on both sides are skipped: nothing
// can flow between them.
func (r *Region) joinLight(c *Chunk) {
	if c.light == nil {
		return
	}
	w := r.light
	w.lastChunk = nil
	sides := [4]struct {
		dx, dz int32
	}{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	for _, sky := range [2]bool{true, false} {
		if sky && !r.d.light.sky {
			continue
		}
		queued := false
		for _, s := range sides {
			nb := r.chunks[mcdb.ChunkPos{c.pos[0] + s.dx, c.pos[1] + s.dz}]
			if nb == nil || nb.light == nil {
				continue
			}
			for i := range c.light.subs {
				if uniformPair(&c.light.subs[i], &nb.light.subs[i], sky) {
					continue
				}
				if !borderColumns(&c.light.subs[i], &nb.light.subs[i], sky, s.dx, s.dz, &w.own, &w.other) {
					continue
				}
				baseY := i<<4 + r.d.r[0]
				for y := baseY; y < baseY+16 && y <= r.d.r[1]; y++ {
					for k := range 16 {
						var own, other cube.Pos
						ox, oz := int(c.pos[0])<<4, int(c.pos[1])<<4
						switch {
						case s.dx < 0:
							own, other = cube.Pos{ox, y, oz + k}, cube.Pos{ox - 1, y, oz + k}
						case s.dx > 0:
							own, other = cube.Pos{ox + 15, y, oz + k}, cube.Pos{ox + 16, y, oz + k}
						case s.dz < 0:
							own, other = cube.Pos{ox + k, y, oz}, cube.Pos{ox + k, y, oz - 1}
						default:
							own, other = cube.Pos{ox + k, y, oz + 15}, cube.Pos{ox + k, y, oz + 16}
						}
						shift := uint(y-baseY) << 2 //nolint:gosec // 0 to 60
						lo, lt := uint8(w.own[k]>>shift&0xf), uint8(w.other[k]>>shift&0xf)
						// Each side is already lit through: light only crosses where one
						// side is brighter than the other by more than the step it loses
						// (at least 1), so only those cells start the spread.
						switch {
						case lo > lt+1:
							w.buckets[lo] = append(w.buckets[lo], own)
							queued = true
						case lt > lo+1:
							w.buckets[lt] = append(w.buckets[lt], other)
							queued = true
						}
					}
				}
			}
		}
		if queued {
			r.spreadLight(w, sky)
		}
	}
}

// borderColumns reads the 16 columns of each of two sub chunks, a and its neighbour b at dx,
// dz, along the side they share, and reports whether the two sides differ anywhere: equal
// light crosses neither way.
func borderColumns(a, b *lightSub, sky bool, dx, dz int32, own, other *[16]uint64) bool {
	differ := false
	for k := range 16 {
		switch {
		case dx < 0:
			own[k], other[k] = a.column(sky, 0, k), b.column(sky, 15, k)
		case dx > 0:
			own[k], other[k] = a.column(sky, 15, k), b.column(sky, 0, k)
		case dz < 0:
			own[k], other[k] = a.column(sky, k, 0), b.column(sky, k, 15)
		default:
			own[k], other[k] = a.column(sky, k, 15), b.column(sky, k, 0)
		}
		differ = differ || own[k] != other[k]
	}
	return differ
}

// uniformPair reports whether both sub chunks hold one and the same light of kind.
func uniformPair(a, b *lightSub, sky bool) bool {
	if sky {
		return a.sky == nil && b.sky == nil && a.skyFill == b.skyFill
	}
	return a.block == nil && b.block == nil && a.blockFill == b.blockFill
}
