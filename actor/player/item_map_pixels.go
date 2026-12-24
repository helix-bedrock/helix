package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// How a map draws the Nether.
const (
	// mapNetherNoise is BDS's nether pixel hash bit: stone where set, else dirt.
	mapNetherNoise = 0x100000
)

// mapSample is one block a pixel is drawn from: its colour, the block's height and how deep
// the water over it is.
type mapSample struct {
	colour mapColour
	block  uint32
	height int
	depth  int
}

// sampleColumn finds the block a column shows on a map: the highest that has a colour, and
// below water how deep the water goes. False where the chunk is not loaded.
func (s *Host) sampleColumn(r *world.Region, x, z int) (mapSample, bool) {
	h, ok := r.Height(x, z)
	if !ok {
		return mapSample{}, false
	}
	rng := r.Dimension().Range()
	air := s.reg.Blocks.Air()
	// The height map passes plants and the like; they still draw, so start over them.
	y := min(h, rng[1])
	for y < rng[1] {
		b, _ := r.Block(cube.Pos{x, y, z}, 0)
		if b == air {
			break
		}
		y++
	}
	for ; y > rng[0]; y-- {
		pos := cube.Pos{x, y, z}
		b, _ := r.Block(pos, 0)
		c := s.colourAt(r, pos, b)
		if c.none() {
			continue
		}
		sm := mapSample{colour: c, block: b, height: y}
		if s.mapPalette.water[b] {
			for d := y - 1; d > rng[0]; d-- {
				under, _ := r.Block(cube.Pos{x, d, z}, 0)
				if !s.mapPalette.water[under] {
					break
				}
				sm.depth++
			}
		}
		return sm, true
	}
	return mapSample{block: air, height: rng[0]}, true
}

// renderMap draws the map around a player, BDS's render: each pixel the most common colour of
// its blocks, shaded by the height against the pixel north of it (water by its depth) and a
// checkerboard, within a circle around the player; the Nether draws noise.
func (s *Host) renderMap(r *world.Region, d *mapData, px, pz int32) {
	scale := int32(1) << d.scale
	radius := int32(mapSize) / scale
	nether := r.Dimension() == s.nether
	if nether {
		radius /= 2
	}
	cx := (px-d.x)/scale + mapHalf
	cz := (pz-d.z)/scale + mapHalf
	xStart := int32(-1)
	if cx-radius >= 0 {
		xStart = cx - radius
	}
	xStart++
	if cx-radius >= mapSize-1 {
		xStart = mapSize - 1
	}
	xEnd := min(max(cx+radius, 0), mapSize)
	zStart := int32(-1)
	if cz-radius-1 >= 0 {
		zStart = cz - radius - 1
	}
	if cz-radius-1 >= mapSize {
		zStart = mapSize - 1
	}
	zEnd := min(max(cz+radius, 0), mapSize)
	samples := scale * scale
	for x := xStart; x < xEnd; x++ {
		var prev float32
		havePrev := false
		for z := zStart; z < zEnd; z++ {
			if z < -1 || z >= mapSize {
				continue
			}
			wx, wz := scale*(x-mapHalf+d.x/scale), scale*(d.z/scale+z-mapHalf)
			if _, ok := r.Height(int(wx), int(wz)); !ok {
				continue
			}
			var colour mapColour
			var height float32
			var depth int32
			water := false
			if nether {
				hash := wx + 231871*wz
				if (hash*(1926993*hash+11))&mapNetherNoise != 0 {
					colour = mapNetherStone
				} else {
					colour = mapNetherDirt
				}
				height = 100
			} else {
				colour, height, depth, water = s.pixelBlocks(r, int(wx), int(wz), int(scale))
			}
			if !havePrev {
				prev = height
			}
			checker := (z + x) & 1
			slope := (float32(checker)-0.5)*0.4 + (height-prev)*4/float32(scale+4)
			prev, havePrev = height, true
			shade := 1
			if slope > 0.6 {
				shade = 2
			}
			if slope < -0.6 {
				shade = 0
			}
			if water {
				w := float32(depth/samples)*0.1 + float32(checker)*0.2
				switch {
				case w > 0.9:
					shade = 0
				case w < 0.5:
					shade = 2
				default:
					shade = 1
				}
			}
			dist := (x-cx)*(x-cx) + (z-cz)*(z-cz)
			if z < 0 || dist >= radius*radius || (checker == 0 && dist > (radius-2)*(radius-2)) {
				continue
			}
			d.setPixel(x, z, mapPixel(colour, mapShades[shade]))
		}
	}
}

// pixelBlocks samples the blocks of one pixel: the colour most of them have, their mean
// height, their total water depth and whether the colour is water's.
func (s *Host) pixelBlocks(r *world.Region, wx, wz, scale int) (mapColour, float32, int32, bool) {
	type count struct {
		colour mapColour
		block  uint32
		n      int
	}
	var counts []count
	var height float32
	var depth int32
	for dx := range scale {
		for dz := range scale {
			sm, ok := s.sampleColumn(r, wx+dx, wz+dz)
			if !ok {
				continue
			}
			depth += int32(sm.depth) //nolint:gosec // a column's depth
			height += float32(sm.height) / float32(scale*scale)
			found := false
			for i := range counts {
				if counts[i].colour == sm.colour && counts[i].block == sm.block {
					counts[i].n++
					found = true
					break
				}
			}
			if !found {
				counts = append(counts, count{colour: sm.colour, block: sm.block, n: 1})
			}
		}
	}
	best := count{}
	for _, c := range counts {
		if c.n > best.n {
			best = c
		}
	}
	return best.colour, height, depth, s.mapPalette.water[best.block] && best.n > 0
}

// mapPixel is a colour shaded as BDS stores a pixel: red, green and blue bytes, opaque.
func mapPixel(c mapColour, shade float32) uint32 {
	part := func(v float32) uint32 { return uint32(min(max(v*shade, 0), 1) * 255) }
	return part(c[0]) | part(c[1])<<8 | part(c[2])<<16 | 0xff000000
}

// setPixel changes a pixel and marks it for every player the map follows. Runs: under mu.
func (d *mapData) setPixel(x, z int32, v uint32) {
	i := x + z*mapSize
	if d.pixels[i] == v {
		return
	}
	d.pixels[i] = v
	d.dirty = true
	for _, t := range d.tracked {
		if !t.changed {
			t.changed, t.x0, t.z0, t.x1, t.z1 = true, x, z, x, z
			continue
		}
		t.x0, t.z0, t.x1, t.z1 = min(t.x0, x), min(t.z0, z), max(t.x1, x), max(t.z1, z)
	}
}

// The shades of a pixel: darker, normal and lighter, BDS's 180, 220 and 255 out of 255.
var mapShades = [3]float32{0.7058824, 0.8627451, 1}

// BDS's nether map colours: dirt and stone.
var (
	mapNetherDirt  = mapColour{0.5921569, 0.42745098, 0.3019608, 1}
	mapNetherStone = mapColour{0.4392157, 0.4392157, 0.4392157, 1}
)
