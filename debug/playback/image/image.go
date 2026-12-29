// Package image copies the memory a running world is made of and writes it back later, in place: every
// object keeps its address, so what points at it, and every function that captured it, stays valid. It finds
// the objects by following pointers from the roots it is given, so it needs no list of what each entity,
// block entity or circuit holds. It is what /playback goes back in time with.
//
// The caller holds the world still while Take or Restore runs. Other goroutines may go on reading what is behind a mutex,
// atomic or never changed (lock.go).
//
// Not copied: variables a function captured and changes itself (nothing can see them; make them fields),
// what the Rules leave out, struct fields tagged image:"-", and structs with a field _ tagged so. Goroutines that belong
// to nothing else may go on using those.
//
// API: internal (it writes the memory of a world that must stand still; /playback is its use).
package image

import (
	"cmp"
	"errors"
	"reflect"
	"slices"
	"unsafe"

	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/protocol/packet"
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
// the files they have open, and what types of other modules hold that never changes once it was read: what the game's
// files say of an entity, and the recipes and creative items as the clients are sent them. maxBytes is Rules.MaxBytes.
func WorldRules(maxBytes int64) Rules {
	return Rules{Skip: []reflect.Type{
		reflect.TypeFor[mcdb.WorldStore](), reflect.TypeFor[mcdb.PlayerStore](),
		reflect.TypeFor[definition.Definition](), reflect.TypeFor[definition.Group](), reflect.TypeFor[definition.Event](),
		reflect.TypeFor[definition.Trigger](), reflect.TypeFor[definition.Filter](), reflect.TypeFor[definition.Test](),
		reflect.TypeFor[packet.CraftingData](), reflect.TypeFor[packet.CreativeContent](),
	}, MaxBytes: maxBytes}
}

// Image is the memory of a world at one moment.
type Image struct {
	// walker is what took it, which knows how its types are written back, and number its place among the images of it.
	walker *walker
	number uint64
	// blocks and syncMaps are the copies.
	blocks   []*block
	syncMaps []syncMapCopy
	// size and own are the bytes copied, with and without what is shared with the image before.
	size, own int64
	// locks are the mutexes in what was copied, taken to write it back.
	locks []locker
}

// Take copies everything reachable from the roots, which must be pointers. Memory that is the same as in prev,
// an image taken before with the same rules, is shared with it; prev may be nil and stays usable. Images that share are
// taken and restored one at a time.
func Take(rules Rules, prev *Image, roots ...any) (*Image, error) {
	w := &walker{plans: plans{rules: rules, byType: map[reflect.Type]*plan{}, byWord: map[unsafe.Pointer]*plan{}}}
	if prev != nil {
		w = prev.walker
		w.plans.rules.MaxBytes, w.before = rules.MaxBytes, prev.number
	}
	w.last++
	err := retry(func() bool { return w.walk(roots) })
	img := w.img
	img.locks = slices.Clone(w.locks)
	w.locks.release()
	w.img = nil
	if err == nil && rules.MaxBytes > 0 && img.size > rules.MaxBytes {
		err = ErrTooLarge
	}
	if err != nil {
		return nil, err
	}
	if w.blocks.used > 2*(len(img.blocks)+len(img.locks)) { // most of it is gone from the world
		w.blocks.move(len(w.blocks.slots), func(b *block) bool { return b.seen == w.round })
	}
	return img, nil
}

// Size is how many bytes the image copied, what it shares with the image before included.
func (m *Image) Size() int64 { return m.size }

// Own is how many bytes the image keeps for itself, what it shares with the image before left out.
func (m *Image) Own() int64 { return m.own }

// Restore writes the copy back to where it came from. What was made since is no longer pointed at. The image can be
// restored any number of times. With ErrBusy nothing was written.
func (m *Image) Restore() error {
	held, err := takeAll(m.locks)
	if err != nil {
		return err
	}
	defer held.release()
	for _, b := range m.blocks {
		switch {
		case b.entries != nil:
			b.entries.restore(b.ptr, b.plan)
		case !b.plan.same(b.ptr, b.saved, b.n):
			b.plan.write(b.ptr, b.saved, b.n)
		}
	}
	for _, c := range m.syncMaps {
		c.restore()
	}
	return nil
}

// TypeSize is how much of an image one type takes.
type TypeSize struct {
	// Type is the type, Count how many pieces of memory of it the image holds and Bytes their size.
	Type  reflect.Type
	Count int
	Bytes int64
}

// Types lists what the image is made of, the largest first: to find what should be left out.
func (m *Image) Types() []TypeSize {
	byType := map[reflect.Type]*TypeSize{}
	for _, b := range m.blocks {
		t := byType[b.plan.typ]
		if t == nil {
			t = &TypeSize{Type: b.plan.typ}
			byType[b.plan.typ] = t
		}
		t.Count++
		t.Bytes += b.size()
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
