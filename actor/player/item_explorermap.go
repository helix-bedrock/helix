package player

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Explorer maps: the maps loot tables and cartographers give (exploration_map), which lead to
// a structure. As in BDS 1.26.70 the item is marked map_regenerate, and the map is made around
// the player who first carries it. BDS makes one when the loot is rolled too and throws it
// away then; Helix does not, as nobody can look at it. The search and the drawing run in the
// background, where BDS stops the server for the search. Checked against the maps of a BDS
// world: target, centre, marker and every pixel.

const (
	// explorerMapScale is an explorer map's scale: 4 blocks a pixel.
	explorerMapScale = 2
	// explorerTargetY is the height BDS gives the target of a structure that is not a
	// jigsaw one.
	explorerTargetY = 64
	// explorerPreviewY is the height the biomes are drawn at: some rivers end above caves.
	explorerPreviewY = 0
	// mapMarkFacing is the rotation of a target's marker: upright.
	mapMarkFacing = 8
	// mapTile is the side of the squares of pixels the biome preview is drawn in.
	mapTile = 16
	// chunkKnownWait is how long the search waits for a region to say whether it has a chunk.
	chunkKnownWait = time.Second
)

// explorerMap finds the first kind of explorer map that fits.
func (s *Host) explorerMap(fits func(e data.ExplorerMap) bool) (data.ExplorerMap, bool) {
	i := slices.IndexFunc(s.game.explorers, fits)
	if i < 0 {
		return data.ExplorerMap{}, false
	}
	return s.game.explorers[i], true
}

// explorerMapByMeta finds the destination of a map item's aux value.
func (s *Host) explorerMapByMeta(meta int16) (data.ExplorerMap, bool) {
	return s.explorerMap(func(e data.ExplorerMap) bool { return e.Meta == meta })
}

// explorerMapItem turns a map item into the explorer map to a destination, to be made when a
// player carries it. An unknown destination leaves the item as it is.
func (s *Host) explorerMapItem(st ItemStack, destination string) ItemStack {
	name := identifier.Short(destination)
	e, ok := s.explorerMap(func(e data.ExplorerMap) bool { return name == e.Name || name != "" && name == e.OldName })
	if !ok || !st.isMap() || s.maps == nil {
		return st
	}
	st.Meta = e.Meta
	st = withTag(st, mapTagPlayers, uint8(1))
	// An ID of its own keeps two maps from stacking before they are made.
	st = withTag(st, mapTagUUID, s.newMapID())
	return withTag(st, mapTagRegenerate, uint8(1))
}

// makeExplorerMap gives an explorer map item its map, around block at in the overworld. The
// map is empty until the search for its target, in the background, ends.
func (s *Host) makeExplorerMap(st ItemStack, at cube.Pos) ItemStack {
	st = withTag(st, mapTagRegenerate, nil)
	e, ok := s.explorerMapByMeta(st.Meta)
	if !ok || s.overworld == nil {
		return st
	}
	all := s.createMapScales(s.mapDimension(s.overworld), at)
	d := all[explorerMapScale]
	d.mu.Lock()
	d.unlimited = true
	d.mu.Unlock()
	st = withTag(st, mapTagPlayers, uint8(1))
	st = withTag(st, mapTagUUID, d.id)
	if g, ok := s.overworld.ExplorerMapper(); ok {
		s.wg.Go(func() { s.exploreMap(g, all, e, at) })
	}
	return st
}

// exploreMap finds an explorer map's target from block at, moves the map to it, marks it and
// draws the biomes. all is the map in every scale. Runs: its own goroutine.
func (s *Host) exploreMap(g world.ExplorerMapper, all [mapMaxScale + 1]*mapData, e data.ExplorerMap, at cube.Pos) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("explorer map", "structure", e.Structure, "panic", r)
		}
	}()
	var skip func(cx, cz int32) bool
	if e.NewChunks {
		skip = func(cx, cz int32) bool { return chunkKnown(s.overworld, mcdb.ChunkPos{cx, cz}) }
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
			d.pixels = [mapPixels]uint32{}
		}
		d.mu.Unlock()
	}
	d := all[explorerMapScale]
	preview := s.biomePreview(g, d.x, d.z)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.drawPreview(preview)
	if found {
		d.addMark(protocol.BlockPos{int32(at[0]), int32(at[1]), int32(at[2])}, e.Marker) //nolint:gosec // block coordinates fit
	}
	d.dirty = true
	for _, t := range d.tracked {
		t.changed, t.x0, t.z0, t.x1, t.z1 = true, 0, 0, mapSize-1, mapSize-1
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

// mapMark is a map marker on a block.
type mapMark struct {
	block      protocol.BlockPos
	decoration protocol.MapDecoration
}

// addMark puts a marker of a decoration type on a block, and among the saved decorations.
// Runs: under d.mu, or before the map is shared.
func (d *mapData) addMark(block protocol.BlockPos, kind byte) {
	scale := float64(int32(1) << d.scale)
	x := mapMarkerOffset(int32(math.Round(float64(block[0]-d.x) / scale)))
	y := mapMarkerOffset(int32(math.Round(float64(block[2]-d.z) / scale)))
	d.marks = append(d.marks, mapMark{block, protocol.MapDecoration{
		Type: kind, Rotation: mapMarkFacing, X: x, Y: y, Colour: mapMarkerWhite,
	}})
	d.kept = append(d.kept, map[string]any{
		nbtkey.MapDecorationData: map[string]any{
			nbtkey.MapMarkRotation: int32(mapMarkFacing), nbtkey.MapMarkType: int32(kind), nbtkey.MapMarkX: int32(int8(x)), nbtkey.MapMarkY: int32(int8(y)), //nolint:gosec // the signed byte it is
		},
		nbtkey.MapDecorationKey: map[string]any{
			nbtkey.MapMarkBlockX: block[0], nbtkey.MapMarkBlockY: block[1], nbtkey.MapMarkBlockZ: block[2], nbtkey.MapMarkType: int32(protocol.MapObjectTypeBlock),
		},
	})
}

// readMapMarks are the markers on blocks among a map's saved decorations.
func readMapMarks(kept []any) []mapMark {
	var out []mapMark
	for _, v := range kept {
		m, _ := v.(map[string]any)
		key, _ := m[nbtkey.MapDecorationKey].(map[string]any)
		look, _ := m[nbtkey.MapDecorationData].(map[string]any)
		if t, ok := key[nbtkey.MapMarkType].(int32); !ok || t != protocol.MapObjectTypeBlock || look == nil {
			continue
		}
		num := func(from map[string]any, name string) int32 {
			n, _ := from[name].(int32)
			return n
		}
		out = append(out, mapMark{
			block: protocol.BlockPos{num(key, nbtkey.MapMarkBlockX), num(key, nbtkey.MapMarkBlockY), num(key, nbtkey.MapMarkBlockZ)},
			decoration: protocol.MapDecoration{
				Type: byte(num(look, nbtkey.MapMarkType)), Rotation: byte(num(look, nbtkey.MapMarkRotation)), //nolint:gosec // bytes, saved wider
				X: byte(num(look, nbtkey.MapMarkX)), Y: byte(num(look, nbtkey.MapMarkY)), Colour: mapMarkerWhite, //nolint:gosec // bytes, saved wider
			},
		})
	}
	return out
}

// The biome preview's two colours, water's outline and land's, in the map's four shades.
var (
	previewWater = previewShades(216, 127, 51)
	previewLand  = previewShades(102, 76, 51)
)

// waveShifts move the waves of every second row of a square sideways, and waveShades are the
// shades along a wave, 8 pixels each. Both read off a BDS world's maps.
var (
	waveShifts = [mapTile / 2]int{7, -4, 0, 7, -2, -2, 7, -1}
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
func (s *Host) biomePreview(g world.ExplorerMapper, x, z int32) *[mapPixels]uint32 {
	const side = mapSize + 2
	const step = 1 << explorerMapScale
	water := make([]bool, side*side)
	sea := map[uint32]bool{}
	for j := range side {
		for i := range side {
			b := g.BiomeAt(cube.Pos{int(x) + step*(i-1-mapHalf), explorerPreviewY, int(z) + step*(j-1-mapHalf)})
			w, ok := sea[b]
			if !ok {
				biome, known := s.reg.Biomes.ByID(int16(b)) //nolint:gosec // biome IDs fit
				w = known && biome.Depth < 0
				sea[b] = w
			}
			water[j*side+i] = w
		}
	}
	out := new([mapPixels]uint32)
	for row := range mapSize {
		for col := range mapSize {
			at := (row+1)*side + col + 1
			n := 0
			for _, o := range [8]int{-side - 1, -side, -side + 1, -1, 1, side - 1, side, side + 1} {
				if water[at+o] {
					n++
				}
			}
			out[row*mapSize+col] = previewPixel(water[at], n, row, col)
		}
	}
	return out
}

// previewPixel is one pixel of the biome preview: whether it is water, and how many of the
// eight around it are.
func previewPixel(water bool, around, row, col int) uint32 {
	// Rows and columns count within the square of pixels being drawn.
	row, col = row%mapTile, col%mapTile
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
func (d *mapData) drawPreview(preview *[mapPixels]uint32) {
	for tz := 0; tz < mapSize; tz += mapTile {
		for tx := 0; tx < mapSize; tx += mapTile {
			empty := true
			for i := range mapTile * mapTile {
				empty = empty && d.pixels[(tz+i/mapTile)*mapSize+tx+i%mapTile] == 0
			}
			if !empty {
				continue
			}
			for row := tz; row < tz+mapTile; row++ {
				copy(d.pixels[row*mapSize+tx:][:mapTile], preview[row*mapSize+tx:][:mapTile])
			}
		}
	}
}
