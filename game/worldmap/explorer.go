package worldmap

import (
	"errors"
	"time"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// ExplorerScale is an explorer map's scale: 4 blocks a pixel.
const ExplorerScale = 2

// explorerTargetY is the height BDS gives the target of a structure that is not a
// jigsaw one.
const explorerTargetY = 64

// explorerPreviewY is the height the biomes are drawn at: some rivers end above caves.
const explorerPreviewY = 0

// tile is the side of the squares of pixels the biome preview is drawn in.
const tile = 16

// chunkKnownWait is how long the search waits for a region to say whether it has a chunk.
const chunkKnownWait = time.Second

// Explore finds an explorer map's target in dim from block at, moves the map to it, marks it and
// draws the biomes. all is the map in every scale. Runs: its own goroutine.
func (st *Store) Explore(dim *world.Dimension, biomes *registry.Biomes, g world.ExplorerMapper, all [MaxScale + 1]*Map, e data.ExplorerMap, at cube.Pos) {
	defer func() {
		if r := recover(); r != nil {
			st.log.Error("explorer map", "structure", e.Structure, "panic", r)
		}
	}()
	var skip func(cx, cz int32) bool
	if e.NewChunks {
		skip = func(cx, cz int32) bool { return chunkKnown(dim, mcdb.ChunkPos{cx, cz}) }
	}
	target, found := g.LocateTagged(e.Structure, e.BiomeTag, e.Radius, int32(at[0]), int32(at[2]), skip) //nolint:gosec // block coordinates fit
	if found {
		at = target.Pos
		if e.Marker != protocol.MapDecorationTypeAbandonedCamp && e.Marker != protocol.MapDecorationTypeTrialChambers {
			at[1] = explorerTargetY
		}
	}
	for scale, d := range all {
		d.mu.Lock()
		x, z := d.x, d.z
		d.setOrigin(uint8(scale), int32(at[0]), int32(at[2])) //nolint:gosec // five scales; block coordinates fit
		if d.x != x || d.z != z {
			d.pixels = [Pixels]uint32{}
		}
		d.mu.Unlock()
	}
	d := all[ExplorerScale]
	preview := biomePreview(biomes, g, d.x, d.z)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.drawPreview(preview)
	if found {
		d.addMark(protocol.BlockPos{int32(at[0]), int32(at[1]), int32(at[2])}, e.Marker) //nolint:gosec // block coordinates fit
	}
	d.dirty = true
	for _, t := range d.tracked {
		t.changed, t.x0, t.z0, t.x1, t.z1 = true, 0, 0, Size-1, Size-1
	}
}

// chunkKnown reports whether the world has the chunk at pos, loaded or saved. Runs: any
// goroutine but a region's.
func chunkKnown(dim *world.Dimension, pos mcdb.ChunkPos) bool {
	got := make(chan bool, 1)
	if dim.RunIfLoaded(pos, func(r *world.Region) {
		_, ok := r.Height(int(pos[0])*16, int(pos[1])*16)
		got <- ok
	}) {
		select {
		case ok := <-got:
			if ok {
				return true
			}
		case <-time.After(chunkKnownWait):
			// The region stopped, or merged away: the saved chunks still answer.
		}
	}
	_, err := dim.Store().LoadColumn(pos, dim.ID())
	return err == nil || !errors.Is(err, mcdb.ErrNotFound)
}

// The biome preview's two colours, water's outline and land's, in the map's four shades.
var (
	previewWater = previewShades(216, 127, 51)
	previewLand  = previewShades(102, 76, 51)
)

// waveShifts move the waves of every second row of a square sideways, and waveShades are the
// shades along a wave, 8 pixels each. Both read off a BDS world's maps.
var (
	waveShifts = [tile / 2]int{7, -4, 0, 7, -2, -2, 7, -1}
	waveShades = [5]uint8{0, 1, 2, 1, 0}
)

// previewShades is a colour in the shades 180, 220, 255 and 135 out of 255, as pixels.
func previewShades(red, green, blue uint32) [4]uint32 {
	var out [4]uint32
	for i, m := range [4]uint32{180, 220, 255, 135} {
		out[i] = 0xff<<24 | blue*m/255<<16 | green*m/255<<8 | red*m/255
	}
	return out
}

// biomePreview draws the sea around an explorer map's centre x, z, as BDS does: the shore
// from both sides, and lines of waves on open water. Land and every other line of open water
// stay empty (0).
func biomePreview(biomes *registry.Biomes, g world.ExplorerMapper, x, z int32) *[Pixels]uint32 {
	const side = Size + 2
	const step = 1 << ExplorerScale
	water := make([]bool, side*side)
	sea := map[uint32]bool{}
	for j := range side {
		for i := range side {
			b := g.BiomeAt(cube.Pos{int(x) + step*(i-1-half), explorerPreviewY, int(z) + step*(j-1-half)})
			w, ok := sea[b]
			if !ok {
				biome, known := biomes.ByID(int16(b)) //nolint:gosec // biome IDs fit
				w = known && biome.Depth < 0
				sea[b] = w
			}
			water[j*side+i] = w
		}
	}
	out := new([Pixels]uint32)
	for row := range Size {
		for col := range Size {
			at := (row+1)*side + col + 1
			n := 0
			for _, o := range [8]int{-side - 1, -side, -side + 1, -1, 1, side - 1, side, side + 1} {
				if water[at+o] {
					n++
				}
			}
			out[row*Size+col] = previewPixel(water[at], n, row, col)
		}
	}
	return out
}

// previewPixel is one pixel of the biome preview: whether it is water, and how many of the
// eight around it are.
func previewPixel(water bool, around, row, col int) uint32 {
	// Rows and columns count within the square of pixels being drawn.
	row, col = row%tile, col%tile
	switch {
	case !water && around == 0:
		return 0
	case !water && around > 3:
		return previewLand[1]
	case !water:
		return previewLand[3]
	case around == 8:
		if row%2 == 0 {
			return 0
		}
		return previewWater[waveShades[uint32(col+waveShifts[row/2])/8%5]] //nolint:gosec // BDS's unsigned wrap
	case around > 5:
		return previewWater[1]
	case around > 1:
		return previewWater[0]
	}
	return previewWater[3]
}

// drawPreview copies the preview into the squares of the map nothing is drawn in yet.
// Runs: under d.mu.
func (d *Map) drawPreview(preview *[Pixels]uint32) {
	for tz := 0; tz < Size; tz += tile {
		for tx := 0; tx < Size; tx += tile {
			empty := true
			for i := range tile * tile {
				empty = empty && d.pixels[(tz+i/tile)*Size+tx+i%tile] == 0
			}
			if !empty {
				continue
			}
			for row := tz; row < tz+tile; row++ {
				copy(d.pixels[row*Size+tx:][:tile], preview[row*Size+tx:][:tile])
			}
		}
	}
}
