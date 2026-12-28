// Package image copies the memory a running world is made of and writes it back later, in place: every
// object keeps its address, so what points at it, and every function that captured it, stays valid. It finds
// the objects by following pointers from the roots it is given, so it needs no list of what each entity,
// block entity or circuit holds. It is what /playback goes back in time with.
//
// Nothing may change the memory while Take or Restore runs: the caller holds the world still.
//
// Not copied: variables a function captured and changes itself (nothing can see them; make them fields),
// what the Rules leave out, struct fields tagged image:"-", and structs with a field _ tagged so. Goroutines that belong
// to nothing else may go on using those.
//
// API: internal (it writes the memory of a world that must stand still; /playback is its use).
package image

import (
	"bytes"
	"cmp"
	"errors"
	"reflect"
	"slices"
	"sync"
	"unsafe"

	"github.com/helix-bedrock/world/mcdb"
)

// ErrTooLarge is returned by Take when the image would be larger than Rules.MaxBytes.
var ErrTooLarge = errors.New("image: the world is larger than the limit")

// Rules say what of the memory reached is not part of the world. The zero value leaves out only what the Go
// runtime owns.
type Rules struct {
	// Skip are types that are never entered: a pointer to one is kept, what it points at is left alone. An interface
	// stands for every type that implements it.
	Skip []reflect.Type
	// MaxBytes is the most memory one image may copy, shared parts included. 0 means no limit.
	MaxBytes int64
}

// WorldRules are what an image of a world leaves out beside what its owners tagged: the stores, whose memory belongs to
// the files they have open. maxBytes is Rules.MaxBytes.
func WorldRules(maxBytes int64) Rules {
	return Rules{Skip: []reflect.Type{reflect.TypeFor[mcdb.WorldStore](), reflect.TypeFor[mcdb.PlayerStore]()}, MaxBytes: maxBytes}
}

// key names one piece of memory: the same address holds a struct and its first field.
type key struct {
	// ptr is where the memory starts.
	ptr unsafe.Pointer
	// typ is the type of one element of it.
	typ reflect.Type
	// n is how many elements it has, 1 for what a pointer points at.
	n int
}

// block is the copy of one piece of memory.
type block struct {
	key
	// saved is a slice of n elements with what the memory held.
	saved reflect.Value
}

// mapCopy is the copy of one map.
type mapCopy struct {
	// m is the map itself.
	m reflect.Value
	// keys and values are slices with its entries, in one order.
	keys, values reflect.Value
}

// syncMapCopy is the copy of one sync.Map.
type syncMapCopy struct {
	// m is the map itself.
	m *sync.Map
	// entries are its keys and values in turn.
	entries []any
}

// Image is the memory of a world at one moment.
type Image struct {
	// rules are what Take left out, and layouts how the types it met are written back.
	rules *walker
	// blocks, maps and syncMaps are the copies.
	blocks   []block
	maps     []mapCopy
	syncMaps []syncMapCopy
	// index finds a block for the image after this one, which takes it over (Take).
	index map[key]int
	// size and own are the bytes copied, with and without what is shared with the image before.
	size, own int64
}

// Take copies everything reachable from the roots, which must be pointers. Memory that is the same as in prev,
// the image taken before with the same rules, is shared with it; prev may be nil and stays usable.
func Take(rules Rules, prev *Image, roots ...any) (*Image, error) {
	w := &walker{rules: rules, layouts: map[reflect.Type]layout{}, seen: map[key]struct{}{}, seenMaps: map[unsafe.Pointer]struct{}{}}
	if prev != nil {
		w.layouts, w.prev, w.prevIndex = prev.rules.layouts, prev, prev.index
		prev.index = nil
	}
	w.img = &Image{rules: w, index: map[key]int{}}
	for _, root := range roots {
		w.scan(reflect.ValueOf(root))
	}
	for len(w.todo) > 0 {
		last := len(w.todo) - 1
		b := w.todo[last]
		w.todo = w.todo[:last]
		w.scanAll(b)
		if rules.MaxBytes > 0 && w.img.size > rules.MaxBytes {
			return nil, ErrTooLarge
		}
	}
	img := w.img
	w.img, w.prev, w.prevIndex, w.seen, w.seenMaps, w.todo = nil, nil, nil, nil, nil, nil
	return img, nil
}

// Size is how many bytes the image copied, what it shares with the image before included.
func (m *Image) Size() int64 { return m.size }

// Own is how many bytes the image keeps for itself, what it shares with the image before left out.
func (m *Image) Own() int64 { return m.own }

// Restore writes the copy back to where it came from. What was made since is no longer pointed at. The image can be
// restored any number of times.
func (m *Image) Restore() {
	for i := range m.blocks {
		b := &m.blocks[i]
		live := reflect.SliceAt(b.typ, b.ptr, b.n)
		if m.rules.layout(b.typ).whole {
			if !bytes.Equal(raw(b.ptr, b.typ, b.n), raw(b.saved.UnsafePointer(), b.typ, b.n)) {
				reflect.Copy(live, b.saved)
			}
			continue
		}
		for j := range b.n {
			m.rules.write(live.Index(j), b.saved.Index(j))
		}
	}
	for _, c := range m.maps {
		c.m.Clear()
		for i := range c.keys.Len() {
			c.m.SetMapIndex(c.keys.Index(i), c.values.Index(i))
		}
	}
	for _, c := range m.syncMaps {
		c.m.Clear()
		for i := 0; i < len(c.entries); i += 2 {
			c.m.Store(c.entries[i], c.entries[i+1])
		}
	}
}

// TypeSize is how much of an image one type takes.
type TypeSize struct {
	// Type is the type, Count how many of it the image holds and Bytes their size.
	Type  reflect.Type
	Count int
	Bytes int64
}

// Types lists what the image is made of, the largest first: to find what should be left out.
func (m *Image) Types() []TypeSize {
	byType := map[reflect.Type]*TypeSize{}
	for i := range m.blocks {
		b := &m.blocks[i]
		t := byType[b.typ]
		if t == nil {
			t = &TypeSize{Type: b.typ}
			byType[b.typ] = t
		}
		t.Count += b.n
		t.Bytes += int64(b.typ.Size()) * int64(b.n) //nolint:gosec // sizes of memory that exists
	}
	out := make([]TypeSize, 0, len(byType))
	for _, t := range byType {
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b TypeSize) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Type.String(), b.Type.String()))
	})
	return out
}

// raw is the memory of n elements of typ at ptr.
func raw(ptr unsafe.Pointer, typ reflect.Type, n int) []byte {
	return unsafe.Slice((*byte)(ptr), int(typ.Size())*n) //nolint:gosec // the size of memory that exists
}
