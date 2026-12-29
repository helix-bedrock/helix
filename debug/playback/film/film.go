// Package film is the file of a saved recording (/playback save): the blocks of an area at the start, what changed in
// every tick, and what every entity looked like. It is shown, not run again, so it stays right when the engine
// changes; block states are kept by name for the same reason.
//
// A film may come from anywhere, so Read takes nothing on trust: what it returns names only blocks it has, places in
// its area and numbers that are numbers, and never took more memory than the limits allow.
//
// API: internal (a tool for test servers).
package film

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"

	"github.com/helix-bedrock/protocol/nbt"
)

// Version is the format this package writes.
const Version int32 = 1

// MaxSide is the most chunks the area of a film may be wide.
const MaxSide = 16

// maxPart is the most bytes one chunk or one tick of a film may have: they are unpacked one at a time.
const maxPart = 8 << 20

// What is wrong with a film that cannot be read: made by a newer Helix, damaged, over a limit, or of a dimension that is not open.
var (
	ErrVersion   = errors.New("film: made by a newer Helix")
	ErrBroken    = errors.New("film: the file is damaged")
	ErrTooLarge  = errors.New("film: larger than the limits allow")
	ErrDimension = errors.New("film: its dimension is not open here")
)

// Film is a saved recording.
type Film struct {
	Version int32 `nbt:"version"`
	Area    Area  `nbt:"area"`
	// Palette are the block states the film has, as a save writes them; blocks are named by their place in it.
	Palette []map[string]any `nbt:"palette"`
	// Chunks are the area at the start and Frames the start and then one per tick, each packed (AddChunk, AddFrame):
	// the first frame brings the entities there are at the start.
	Chunks [][]byte `nbt:"chunks"`
	Frames [][]byte `nbt:"frames"`
	// Last is the area after the last tick, packed (SetEnd): its block entities and entities as they are saved, for a
	// world that is to go on from there.
	Last []byte `nbt:"end"`
}

// Limits are what a film may have at most.
type Limits struct {
	// Bytes is its size unpacked, Side how many chunks its area is wide.
	Bytes int64
	Side  int
	// Heights gives the lowest block of a dimension and how many it is high, false for one that is not open.
	Heights func(dimension int32) (low, height int32, ok bool)
}

// Ticks is how many ticks the film has.
func (f *Film) Ticks() int { return max(0, len(f.Frames)-1) }

// Chunk is a chunk at the start of a film.
type Chunk struct {
	X int32 `nbt:"x"`
	Z int32 `nbt:"z"`
	// Runs are its cells in the order of Area.Cell, as pairs: how many in a row, and which of the palette.
	Runs []int32 `nbt:"runs"`
	// BlockEntities are saved block entities, their places in them.
	BlockEntities []map[string]any `nbt:"block_entities"`
}

// AddCell adds one cell to runs.
func AddCell(runs []int32, block int32) []int32 {
	if n := len(runs); n > 0 && runs[n-1] == block {
		runs[n-2]++
		return runs
	}
	return append(runs, 1, block)
}

// Cells calls fn for each cell of runs in their order. The runs of a film that was read are as many as its area has.
func Cells(runs []int32, fn func(i int, block int32)) {
	at := 0
	for i := 0; i+1 < len(runs); i += 2 {
		for range runs[i] {
			fn(at, runs[i+1])
			at++
		}
	}
}

// Frame is what changed in a tick.
type Frame struct {
	// Sets are the blocks set, setSize numbers each (AddSet, EachSet).
	Sets []int32 `nbt:"sets"`
	// BlockEntities are the block entities a client sees changed, as they are saved, their places in them.
	BlockEntities []map[string]any `nbt:"block_entities"`
	Entities      []Entity         `nbt:"entities"`
	// Gone are the entities no longer there, by Entity.ID.
	Gone []int64 `nbt:"gone"`
}

// Set is a block set: Block is its place in the palette.
type Set struct {
	X, Y, Z, Layer, Block int32
}

// setSize is how many numbers a Set is in Frame.Sets.
const setSize = 5

// AddSet adds a block set to the frame.
func (fr *Frame) AddSet(s Set) { fr.Sets = append(fr.Sets, s.X, s.Y, s.Z, s.Layer, s.Block) }

// EachSet calls fn for every block set, in their order.
func (fr *Frame) EachSet(fn func(s Set)) {
	for s := fr.Sets; len(s) >= setSize; s = s[setSize:] {
		fn(Set{s[0], s[1], s[2], s[3], s[4]})
	}
}

// Empty reports whether nothing changed.
func (fr *Frame) Empty() bool {
	return len(fr.Sets)+len(fr.BlockEntities)+len(fr.Entities)+len(fr.Gone) == 0
}

// AddChunk adds a chunk of the start.
func (f *Film) AddChunk(c *Chunk) error { return add(&f.Chunks, c) }

// AddFrame adds the next tick.
func (f *Film) AddFrame(fr *Frame) error { return add(&f.Frames, fr) }

// SetEnd sets what there is after the last tick: every block entity and entity saved whole, no blocks.
func (f *Film) SetEnd(fr *Frame) error {
	var parts [][]byte
	if err := add(&parts, fr); err != nil {
		return err
	}
	f.Last = parts[0]
	return nil
}

// End unpacks what SetEnd was given.
func (f *Film) End() (*Frame, error) { return unpack[Frame](f.Last) }

// Chunk unpacks chunk i of the start, Frame what changed in tick i.
func (f *Film) Chunk(i int) (*Chunk, error) { return unpack[Chunk](f.Chunks[i]) }

// Frame unpacks what changed in tick i; 0 is the start.
func (f *Film) Frame(i int) (*Frame, error) { return unpack[Frame](f.Frames[i]) }

// Size is about how many bytes the film takes.
func (f *Film) Size() (n int64) {
	for _, parts := range [...][][]byte{f.Chunks, f.Frames} {
		for _, p := range parts {
			n += int64(len(p))
		}
	}
	return n + int64(len(f.Last))
}

// add packs v and adds it to parts.
func add(parts *[][]byte, v any) (err error) {
	defer func() {
		if r := recover(); r != nil { // something in a save that NBT does not have
			err = fmt.Errorf("film: %v", r)
		}
	}()
	b, err := nbt.MarshalEncoding(v, nbt.LittleEndian)
	if err != nil {
		return fmt.Errorf("film: %w", err)
	}
	if len(b) > maxPart {
		return ErrTooLarge
	}
	*parts = append(*parts, b)
	return nil
}

// unpack is the part packed in b.
func unpack[T any](b []byte) (*T, error) {
	if len(b) > maxPart {
		return nil, ErrTooLarge
	}
	v := new(T)
	return v, decode(b, v)
}

// decode reads b into v; whatever goes wrong is ErrBroken.
func decode(b []byte, v any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%w: %v", ErrBroken, r)
		}
	}()
	// From a buffer the decoder knows how much is left, and never makes room for more.
	if err := nbt.NewDecoderWithEncoding(bytes.NewBuffer(b), nbt.LittleEndian).Decode(v); err != nil {
		return fmt.Errorf("%w: %w", ErrBroken, err)
	}
	return nil
}

// Write writes the film to w.
func (f *Film) Write(w io.Writer) error {
	f.Version = Version
	z := gzip.NewWriter(w)
	if err := nbt.NewEncoderWithEncoding(z, nbt.LittleEndian).Encode(f); err != nil {
		return fmt.Errorf("film: %w", err)
	}
	return z.Close()
}

// Read reads a film and checks all of it. A small file that unpacks to a large one is refused before it fills the memory.
func Read(r io.Reader, most Limits) (*Film, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBroken, err)
	}
	b, err := io.ReadAll(io.LimitReader(z, most.Bytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBroken, err)
	}
	if int64(len(b)) > most.Bytes {
		return nil, ErrTooLarge
	}
	f := &Film{}
	if err := decode(b, f); err != nil {
		return nil, err
	}
	if f.Version > Version {
		return nil, ErrVersion
	}
	return f, f.check(most)
}
