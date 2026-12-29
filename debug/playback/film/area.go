package film

import (
	"math"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Layers is how many layers of blocks a cell of the world has: the block and the water in it.
const Layers = 2

// Area is the part of the world a film shows: Side by Side chunks from the lowest one, over the whole height.
type Area struct {
	// Dimension is the ID of the dimension.
	Dimension int32 `nbt:"dimension"`
	ChunkX    int32 `nbt:"chunk_x"`
	ChunkZ    int32 `nbt:"chunk_z"`
	Side      int32 `nbt:"side"`
	// Low is the lowest block, Height how many blocks it is high.
	Low    int32 `nbt:"low"`
	Height int32 `nbt:"height"`
}

// AreaRound is the area of side by side chunks with middle in it.
func AreaRound(dimension int32, middle mcdb.ChunkPos, side, low, height int32) Area {
	return Area{Dimension: dimension, ChunkX: middle[0] - side/2, ChunkZ: middle[1] - side/2, Side: side, Low: low, Height: height}
}

// Chunks lists the chunks of the area.
func (a Area) Chunks() []mcdb.ChunkPos {
	out := make([]mcdb.ChunkPos, 0, int(a.Side)*int(a.Side))
	for x := range a.Side {
		for z := range a.Side {
			out = append(out, mcdb.ChunkPos{a.ChunkX + x, a.ChunkZ + z})
		}
	}
	return out
}

// HasChunk reports whether the chunk at pos is in the area.
func (a Area) HasChunk(pos mcdb.ChunkPos) bool {
	x, z := int64(pos[0])-int64(a.ChunkX), int64(pos[1])-int64(a.ChunkZ)
	return x >= 0 && z >= 0 && x < int64(a.Side) && z < int64(a.Side)
}

// Has reports whether the block at pos is in the area.
func (a Area) Has(pos cube.Pos) bool {
	y := pos[1] - int(a.Low)
	return y >= 0 && y < int(a.Height) && a.HasChunk(mcdb.ChunkPos{int32(pos[0] >> chunkBits), int32(pos[2] >> chunkBits)}) //nolint:gosec // block positions are 32 bit
}

// chunkBits is how many bits of a block position are its place in a chunk, Width how many blocks wide one is.
const (
	chunkBits = 4
	Width     = 1 << chunkBits
)

// Holds reports whether an entity at the place is in the area: at any height a number can tell, as things fly over the
// world and fall out of it.
func (a Area) Holds(x, y, z float32) bool {
	low := func(c int32) float64 { return float64(c) * Width }
	in := func(v float32, c int32) bool { return float64(v) >= low(c) && float64(v) < low(c)+low(a.Side) }
	return in(x, a.ChunkX) && in(z, a.ChunkZ) && !math.IsNaN(float64(y)) && !math.IsInf(float64(y), 0)
}

// CellCount is how many cells a chunk of the area has.
func (a Area) CellCount() int { return Layers * Width * Width * int(a.Height) }

// Cell is the place in its chunk of cell i, and its layer.
func (a Area) Cell(i int) (x, y, z, layer int32) {
	n := int32(i) //nolint:gosec // below CellCount
	layer, n = n/(Width*Width*a.Height), n%(Width*Width*a.Height)
	y, n = n/(Width*Width), n%(Width*Width)
	return n / Width, y + a.Low, n % Width, layer
}

// Index is the place of s's cell in its chunk, as Cell takes it: s is in the area.
func (a Area) Index(s Set) int {
	in := func(v int32) int { return int(v & (Width - 1)) }
	return ((int(s.Layer)*int(a.Height)+int(s.Y-a.Low))*Width+in(s.X))*Width + in(s.Z)
}

// check reports whether everything the film names is there and within most.
func (f *Film) check(most Limits) error {
	a := f.Area
	low, height, ok := most.Heights(a.Dimension)
	switch {
	case f.Version < 1, a.Side < 1, len(f.Frames) == 0:
		return ErrBroken
	case !ok:
		return ErrDimension
	case int(a.Side) > most.Side:
		return ErrTooLarge
	case a.Low != low, a.Height != height, len(f.Chunks) != int(a.Side)*int(a.Side):
		return ErrBroken
	}
	seen := map[mcdb.ChunkPos]bool{}
	for i := range f.Chunks {
		c, err := f.Chunk(i)
		if err != nil {
			return err
		}
		pos := mcdb.ChunkPos{c.X, c.Z}
		if seen[pos] || !a.HasChunk(pos) || !f.wholeRuns(c.Runs) || !a.hasAll(c.BlockEntities) {
			return ErrBroken
		}
		seen[pos] = true
	}
	for i := range f.Frames {
		if err := f.checkFrame(f.Frame(i)); err != nil {
			return err
		}
	}
	return f.checkFrame(f.End())
}

// checkFrame is err, or ErrBroken when fr names something that is not there.
func (f *Film) checkFrame(fr *Frame, err error) error {
	if err == nil && !f.right(fr) {
		return ErrBroken
	}
	return err
}

// known reports whether block is in the palette.
func (f *Film) known(block int32) bool { return block >= 0 && int(block) < len(f.Palette) }

// wholeRuns reports whether runs are the cells of a chunk, neither more nor fewer.
func (f *Film) wholeRuns(runs []int32) bool {
	left := f.Area.CellCount()
	for i := 0; i+1 < len(runs); i += 2 {
		if n := int(runs[i]); n < 1 || n > left || !f.known(runs[i+1]) {
			return false
		}
		left -= int(runs[i])
	}
	return left == 0 && len(runs)%2 == 0
}

// hasAll reports whether all these saved block entities are in the area.
func (a Area) hasAll(saved []map[string]any) bool {
	for _, data := range saved {
		if at, ok := Place(data); !ok || !a.Has(at) {
			return false
		}
	}
	return true
}

// Place is where a saved block entity is.
func Place(data map[string]any) (cube.Pos, bool) {
	x, okX := data[nbtkey.X].(int32)
	y, okY := data[nbtkey.Y].(int32)
	z, okZ := data[nbtkey.Z].(int32)
	return cube.Pos{int(x), int(y), int(z)}, okX && okY && okZ
}

// right reports whether everything fr names is there.
func (f *Film) right(fr *Frame) bool {
	ok := len(fr.Sets)%setSize == 0 && f.Area.hasAll(fr.BlockEntities)
	fr.EachSet(func(s Set) {
		ok = ok && s.Layer >= 0 && s.Layer < Layers && f.known(s.Block) && f.Area.Has(cube.Pos{int(s.X), int(s.Y), int(s.Z)})
	})
	for _, e := range fr.Entities {
		at, okAt := three[float32](e.At)
		turned, okTurned := three[float32](e.Turned)
		if !okAt || !okTurned || !f.Area.Holds(at[0], at[1], at[2]) {
			return false
		}
		if len(e.Saved) > 0 {
			at, ok := three[float32](e.Saved[nbtkey.Pos])
			if !ok || !f.Area.Holds(at[0], at[1], at[2]) {
				return false
			}
		}
		for _, v := range turned {
			ok = ok && !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
		}
		for _, m := range e.Meta {
			_, _, err := m.Get()
			ok = ok && err == nil
		}
	}
	return ok
}
