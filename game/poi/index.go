package poi

import (
	"cmp"
	"slices"
	"sync"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Index is the points of one dimension, by region of 512 by 512 blocks as BDS saves them. Every
// method is safe from any goroutine: the dimension's regions change it side by side.
type Index struct {
	// types are the types of points.
	types *Types
	// kinds is the type of every block state (Types.ByState).
	kinds []Kind
	// minY is the dimension's lowest Y, which saved heights count from.
	minY int

	// mu guards what follows.
	mu sync.RWMutex
	// regions are the regions that hold points, or held some before.
	regions map[regionPos]*region
	// listDirty is set while the world's list of regions, or its table of types, is not saved.
	listDirty bool
}

// regionPos is a region's X and Z: block coordinates shifted by mcdb.POIRegionShift.
type regionPos struct{ X, Z int32 }

// region is the points of one region, in the order BDS would hold them: new ones last, and the
// last one in the place of one that goes.
type region struct {
	// points are the points as they are saved.
	points []mcdb.POI
	// dirty is set while they are not saved.
	dirty bool
}

// Point is a point of interest found by Nearest.
type Point struct {
	// Pos is the block's position.
	Pos cube.Pos
	// Kind is its type.
	Kind Kind
}

// Found is a block of a chunk that is a point, as SetChunk takes them.
type Found struct {
	// Pos is the block's position.
	Pos cube.Pos
	// Block is its state.
	Block uint32
}

// NewIndex makes the index of a dimension without points. kinds is Types.ByState of the world's
// blocks, minY the dimension's lowest Y.
func NewIndex(types *Types, kinds []Kind, minY int) *Index {
	return &Index{types: types, kinds: kinds, minY: minY, regions: map[regionPos]*region{}, listDirty: true}
}

// kind is a block state's type.
func (x *Index) kind(block uint32) Kind {
	if int(block) >= len(x.kinds) {
		return None
	}
	return x.kinds[block]
}

// Is reports whether a block state is a point.
func (x *Index) Is(block uint32) bool { return x.kind(block) != None }

// regionOf is the region of a block.
func regionOf(pos cube.Pos) regionPos {
	return regionPos{int32(pos[0] >> mcdb.POIRegionShift), int32(pos[2] >> mcdb.POIRegionShift)} //nolint:gosec // block coordinates fit
}

// Changed is told that the block at pos became block in place of old. One type of block in the
// place of another of the same point changes nothing. It is two table reads for blocks that are
// no points.
func (x *Index) Changed(pos cube.Pos, old, block uint32) {
	was, is := x.kind(old), x.kind(block)
	if was == is {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if is != None {
		x.region(regionOf(pos)).put(x.point(pos, is))
	} else if r := x.regions[regionOf(pos)]; r != nil {
		r.remove(x.point(pos, was).Packed)
	}
}

// region is the region at p, made when there is none. Call with the lock held.
func (x *Index) region(p regionPos) *region {
	r := x.regions[p]
	if r == nil {
		r = &region{}
		x.regions[p] = r
		x.listDirty = true
	}
	return r
}

// point is a new point of the kind at pos, with the tickets its type starts with.
func (x *Index) point(pos cube.Pos, k Kind) mcdb.POI {
	row, _ := x.types.Row(k)
	return mcdb.NewPOI(pos[0], pos[1], pos[2], x.minY, uint16(k), row.Tickets)
}

// find is the index of the point at the packed position, -1 for none.
func (r *region) find(packed uint32) int {
	return slices.IndexFunc(r.points, func(p mcdb.POI) bool { return p.Packed == packed })
}

// put adds a point, or puts it in the place of the one at its position.
func (r *region) put(p mcdb.POI) {
	if i := r.find(p.Packed); i >= 0 {
		r.points[i] = p
	} else {
		r.points = append(r.points, p)
	}
	r.dirty = true
}

// remove takes the point at the packed position away; the last one takes its place.
func (r *region) remove(packed uint32) {
	if i := r.find(packed); i >= 0 {
		last := len(r.points) - 1
		r.points[i] = r.points[last]
		r.points = r.points[:last]
		r.dirty = true
	}
}

// SetChunk makes found, the blocks of the chunk at pos that are points, the chunk's only points:
// the blocks decide, whatever was saved. So a world saved before it kept points gets them as its
// chunks load. Nothing changes, and nothing is saved again, when they are the ones known.
func (x *Index) SetChunk(pos mcdb.ChunkPos, found []Found) {
	at := regionOf(cube.Pos{int(pos[0]) << 4, 0, int(pos[1]) << 4})
	x.mu.RLock()
	same := x.sameChunk(at, pos, found)
	x.mu.RUnlock()
	if same {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	r := x.region(at)
	r.points = slices.DeleteFunc(r.points, func(p mcdb.POI) bool { return inChunk(p, pos) })
	r.dirty = true
	// BDS reads a chunk from the lowest sub chunk up, each by X, then Y, then Z.
	slices.SortFunc(found, func(a, b Found) int {
		return cmp.Or(cmp.Compare(a.Pos[1]>>4, b.Pos[1]>>4), cmp.Compare(a.Pos[0], b.Pos[0]), cmp.Compare(a.Pos[1], b.Pos[1]), cmp.Compare(a.Pos[2], b.Pos[2]))
	})
	for _, f := range found {
		if k := x.kind(f.Block); k != None {
			r.points = append(r.points, x.point(f.Pos, k))
		}
	}
}

// sameChunk reports whether the points known in a chunk are the found ones. Call with the lock
// held.
func (x *Index) sameChunk(at regionPos, pos mcdb.ChunkPos, found []Found) bool {
	r := x.regions[at]
	if r == nil {
		return len(found) == 0
	}
	known := 0
	for _, p := range r.points {
		if inChunk(p, pos) {
			known++
		}
	}
	if known != len(found) {
		return false
	}
	for _, f := range found {
		i := r.find(x.point(f.Pos, None).Packed)
		if i < 0 || Kind(r.points[i].Type) != x.kind(f.Block) {
			return false
		}
	}
	return true
}

// inChunk reports whether a point of the chunk's region is in the chunk.
func inChunk(p mcdb.POI, pos mcdb.ChunkPos) bool {
	const inRegion = 1<<(mcdb.POIRegionShift-4) - 1 // a chunk's X or Z within its region
	x, _, z := p.Local()
	return int32(x>>4) == pos[0]&inRegion && int32(z>>4) == pos[1]&inRegion //nolint:gosec // 0 to 31
}

// Nearest is the point of one of the kinds nearest to from, at most reach blocks away; of several as near, the one BDS finds first: the chunk with the lower X, then the lower
// Z, then the older point.
func (x *Index) Nearest(from cube.Pos, reach int, kinds []Kind) (Point, bool) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	lo, hi := regionOf(cube.Pos{from[0] - reach, 0, from[2] - reach}), regionOf(cube.Pos{from[0] + reach, 0, from[2] + reach})
	var best Point
	near, found := 0, false
	for rx := lo.X; rx <= hi.X; rx++ {
		for rz := lo.Z; rz <= hi.Z; rz++ {
			r := x.regions[regionPos{rx, rz}]
			if r == nil {
				continue
			}
			for _, p := range r.points {
				if !slices.Contains(kinds, Kind(p.Type)) {
					continue
				}
				bx, by, bz := p.BlockPos(rx, rz, x.minY)
				off := cube.Pos{bx - from[0], by - from[1], bz - from[2]}
				d := off[0]*off[0] + off[1]*off[1] + off[2]*off[2]
				if d > reach*reach {
					continue
				}
				at := Point{Pos: cube.Pos{bx, by, bz}, Kind: Kind(p.Type)}
				if !found || d < near || d == near && chunkBefore(at.Pos, best.Pos) {
					best, near, found = at, d, true
				}
			}
		}
	}
	return best, found
}

// chunkBefore reports whether BDS's search comes to a's chunk before b's.
func chunkBefore(a, b cube.Pos) bool {
	return cmp.Or(cmp.Compare(a[0]>>4, b[0]>>4), cmp.Compare(a[2]>>4, b[2]>>4)) < 0
}

// Len is how many points the index holds.
func (x *Index) Len() int {
	x.mu.RLock()
	defer x.mu.RUnlock()
	n := 0
	for _, r := range x.regions {
		n += len(r.points)
	}
	return n
}
