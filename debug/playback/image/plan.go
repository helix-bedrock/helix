package image

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// An image is taken while the world stands still, so what is known of a type is worked out once (plan) and its memory is
// read by offsets: package reflect would look every field up again for each of the many objects.

const (
	// fieldTag is the struct tag that says how a field is treated, tagSkip its value for a field that is neither
	// read nor written back. On a field named _ it leaves out every value of the struct (blankField).
	fieldTag = "image"
	tagSkip  = "-"
	// blankField is the name of a field that is only there for its tag.
	blankField = "_"
	// atomicPointer is how the name of every atomic.Pointer type starts.
	atomicPointer = "Pointer["
	// wordSize and longSize are the bytes of the atomic numbers.
	wordSize, longSize = unsafe.Sizeof(uint32(0)), unsafe.Sizeof(uint64(0))
)

var (
	// syncMapType is sync.Map, which is copied through its methods: its nodes hide their type.
	syncMapType = reflect.TypeFor[sync.Map]()
	// mutexType and rwMutexType are the locks an image takes.
	mutexType   = reflect.TypeFor[sync.Mutex]()
	rwMutexType = reflect.TypeFor[sync.RWMutex]()
	// atomicPackage and syncPackage are the import paths of the packages whose types are treated apart.
	atomicPackage = reflect.TypeFor[atomic.Bool]().PkgPath()
	syncPackage   = syncMapType.PkgPath()
	// runtimeTypes belong to the runtime, a goroutine or an open file or connection, not to any world.
	runtimeTypes = []reflect.Type{
		reflect.TypeFor[time.Location](), reflect.TypeFor[time.Timer](), reflect.TypeFor[time.Ticker](),
		reflect.TypeFor[reflect.Type](), reflect.TypeFor[context.Context](), reflect.TypeFor[slog.Logger](),
		reflect.TypeFor[slog.Handler](), reflect.TypeFor[os.File](), reflect.TypeFor[net.Conn](), reflect.TypeFor[net.Listener](),
	}
)

// refKind is how a value leads to more memory.
type refKind uint8

// The kinds: a pointer, an atomic.Pointer, a slice, an interface without and with methods, a map, a sync.Map, and an
// array whose elements lead to more.
const (
	refPointer refKind = iota
	refAtomic
	refSlice
	refAny
	refMethods
	refMap
	refSyncMap
	refArray
)

// ref is a place in a value that leads to more memory.
type ref struct {
	kind refKind
	// off is where in the value it is.
	off uintptr
	// elem is what is there: of a pointer or slice what it points at, of a map the map, of an array its element.
	elem *plan
	// n is the length of an array.
	n int
}

// cellKind is how a part of a value is read and written.
type cellKind uint8

// The kinds: plain memory, an atomic pointer, an atomic number of four and of eight bytes, and an array written element
// by element.
const (
	cellPlain cellKind = iota
	cellPointer
	cellWord
	cellLong
	cellArray
)

// cell is a part of a value that is written in one go when it changed, so what did not change beside it is left alone.
type cell struct {
	kind      cellKind
	off, size uintptr
	// typ is its type, elem and n the element and length of a cellArray.
	typ  reflect.Type
	elem *plan
	n    int
}

// plan is all an image needs to know of a type, worked out once.
type plan struct {
	// typ is the type and slice the type of a slice of it.
	typ, slice reflect.Type
	size       uintptr
	// known is set when the rest is worked out (plans.fill).
	known bool
	// skip is set when the type is never entered.
	skip bool
	// whole is set when no part of it is left out or read atomically: its memory is compared and copied as it is.
	whole bool
	// direct is set when an interface holds the value itself instead of a pointer to it.
	direct bool
	// refs lead to more memory, cells are what is written back, and spans the same cells with neighbours joined, to compare.
	refs         []ref
	cells, spans []cell
	// locks are where the mutexes in it are.
	locks []lockAt
	// key and value are those of a map type; keyRoom and valueRoom hold one of each while a map is read.
	key, value         *plan
	keyRoom, valueRoom reflect.Value
}

// lockAt is a mutex in a value.
type lockAt struct {
	off  uintptr
	plan *plan
}

// plans are the plans of the types met so far.
type plans struct {
	rules  Rules
	byType map[reflect.Type]*plan
	// byWord finds them by the first word of an interface that holds a value of the type.
	byWord map[unsafe.Pointer]*plan
}

// of returns the plan of t, which may not be worked out yet: a type can lead to itself.
func (s *plans) of(t reflect.Type) *plan {
	p := s.byType[t]
	if p == nil {
		p = &plan{typ: t, slice: reflect.SliceOf(t), size: t.Size()}
		s.byType[t] = p
	}
	return p
}

// inside returns the plan of the type of the value in e, which is not nil.
func (s *plans) inside(e any) *plan {
	word := words(&e)[0]
	p := s.byWord[word]
	if p == nil {
		p = s.of(reflect.TypeOf(e))
		s.fill(p)
		zero := reflect.New(p.typ).Elem().Interface()
		p.direct = words(&zero)[1] == nil
		s.byWord[word] = p
	}
	return p
}

// words are the two words of an interface: its type, and the value or where it is.
func words(e *any) *[2]unsafe.Pointer { return (*[2]unsafe.Pointer)(unsafe.Pointer(e)) } //nolint:gosec // an interface is two words

// fill works p out unless it is.
func (s *plans) fill(p *plan) {
	if p.known {
		return
	}
	p.known, p.whole = true, true
	t := p.typ
	plain := cell{size: p.size, typ: t}
	if s.skips(t) {
		p.skip = true
		if t.Kind() != reflect.Struct {
			p.cells, p.spans = []cell{plain}, []cell{plain}
			return
		}
		p.whole = false
		if t == mutexType || t == rwMutexType {
			p.locks = []lockAt{{0, p}}
		}
		return
	}
	p.cells = []cell{plain}
	switch t.Kind() {
	case reflect.Pointer:
		p.refs = []ref{{kind: refPointer, elem: s.of(t.Elem())}}
	case reflect.Slice:
		p.refs = []ref{{kind: refSlice, elem: s.of(t.Elem())}}
	case reflect.Interface:
		p.refs = []ref{{kind: refMethods}}
		if t.NumMethod() == 0 {
			p.refs[0].kind = refAny
		}
	case reflect.Map:
		p.key, p.value = s.of(t.Key()), s.of(t.Elem())
		s.fill(p.key)
		s.fill(p.value)
		p.keyRoom, p.valueRoom = reflect.New(t.Key()).Elem(), reflect.New(t.Elem()).Elem()
		p.refs = []ref{{kind: refMap, elem: p}}
	case reflect.Array:
		s.fillArray(p)
	case reflect.Struct:
		s.fillStruct(p)
	}
	p.spans = joined(p.cells)
	if p.whole {
		p.spans = []cell{plain}
	}
}

// fillArray works out an array.
func (s *plans) fillArray(p *plan) {
	elem, n := s.of(p.typ.Elem()), p.typ.Len()
	s.fill(elem)
	p.whole = elem.whole
	if len(elem.refs) > 0 {
		p.refs = []ref{{kind: refArray, elem: elem, n: n}}
	}
	if !elem.whole || !inOne(elem.typ) {
		p.cells = []cell{{kind: cellArray, size: p.size, typ: p.typ, elem: elem, n: n}}
	}
	for i := range n {
		for _, l := range elem.locks {
			p.locks = append(p.locks, lockAt{uintptr(i)*elem.size + l.off, l.plan}) //nolint:gosec // an index
		}
	}
}

// fillStruct works out a struct.
func (s *plans) fillStruct(p *plan) {
	t := p.typ
	switch {
	case t == syncMapType:
		p.whole, p.cells, p.refs = false, nil, []ref{{kind: refSyncMap}}
		return
	case isAtomic(t):
		p.whole = false
		switch {
		case isAtomicPointer(t):
			// Its first field names what the pointer points at.
			p.refs = []ref{{kind: refAtomic, elem: s.of(t.Field(0).Type.Elem().Elem())}}
			p.cells[0].kind = cellPointer
		case p.size == wordSize:
			p.cells[0].kind = cellWord
		case p.size == longSize:
			p.cells[0].kind = cellLong
		}
		return
	}
	p.cells = nil
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Tag.Get(fieldTag) == tagSkip {
			p.whole = false
			continue
		}
		fp := s.of(f.Type)
		s.fill(fp)
		p.whole = p.whole && fp.whole
		p.cells = append(p.cells, moved(fp.cells, f.Offset)...)
		for _, l := range fp.locks {
			p.locks = append(p.locks, lockAt{f.Offset + l.off, l.plan})
		}
		for _, r := range fp.refs {
			r.off += f.Offset
			p.refs = append(p.refs, r)
		}
	}
}

// moved returns cells off bytes further on.
func moved(cells []cell, off uintptr) []cell {
	out := make([]cell, 0, len(cells))
	for _, c := range cells {
		c.off += off
		if c.size > 0 {
			out = append(out, c)
		}
	}
	return out
}

// joined returns cells as they are compared: plain ones that touch are one, and arrays are their elements' cells.
func joined(cells []cell) []cell {
	var out []cell
	for _, c := range cells {
		if c.kind == cellArray && !c.elem.whole {
			for i := range c.n {
				out = append(out, moved(c.elem.spans, c.off+uintptr(i)*c.elem.size)...) //nolint:gosec // an index
			}
			continue
		}
		if c.kind == cellArray {
			c.kind = cellPlain
		}
		if last := len(out) - 1; last >= 0 && c.kind == cellPlain && out[last].kind == cellPlain && out[last].off+out[last].size == c.off {
			out[last].size += c.size
			continue
		}
		out = append(out, c)
	}
	return out
}

// skips reports a type that is never entered.
func (s *plans) skips(t reflect.Type) bool {
	if locked(t) || leftOut(t) {
		return true
	}
	for _, list := range [...][]reflect.Type{runtimeTypes, s.rules.Skip} {
		for _, o := range list {
			if t == o || o.Kind() == reflect.Interface && t.Kind() != reflect.Interface && (t.Implements(o) || reflect.PointerTo(t).Implements(o)) {
				return true
			}
		}
	}
	return false
}

// locked reports a type of package sync that must never be written: what holds or waits on it is a goroutine.
func locked(t reflect.Type) bool { return t.PkgPath() == syncPackage && t != syncMapType }

// leftOut reports a struct whose owner keeps it out of every image: what never changes, or belongs to goroutines that
// run while the world is held.
func leftOut(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := range t.NumField() {
		if f := t.Field(i); f.Name == blankField && f.Tag.Get(fieldTag) == tagSkip {
			return true
		}
	}
	return false
}

// isAtomic reports a type of package sync/atomic.
func isAtomic(t reflect.Type) bool { return t.PkgPath() == atomicPackage && t.Kind() == reflect.Struct }

// isAtomicPointer reports an atomic.Pointer, whose pointer has no type of its own.
func isAtomicPointer(t reflect.Type) bool {
	return t.PkgPath() == atomicPackage && strings.HasPrefix(t.Name(), atomicPointer)
}

// inOne reports a type that is written in one go when it changed: a plain value, or an array of those. Of a struct only
// the fields that changed are written.
func inOne(t reflect.Type) bool {
	return t.Kind() != reflect.Struct && (t.Kind() != reflect.Array || inOne(t.Elem()))
}

// same reports whether n values at a and at b hold the same, but for what is left out.
func (p *plan) same(a, b unsafe.Pointer, n int) bool {
	if p.whole {
		return bytes.Equal(raw(a, p.size*uintptr(n)), raw(b, p.size*uintptr(n))) //nolint:gosec // the length of memory that exists
	}
	for i := range n {
		at := uintptr(i) * p.size //nolint:gosec // an index
		for j := range p.spans {
			c := &p.spans[j]
			if !c.same(unsafe.Add(a, at+c.off), unsafe.Add(b, at+c.off)) {
				return false
			}
		}
	}
	return true
}

// same reports whether the cell holds the same at a and b.
func (c *cell) same(a, b unsafe.Pointer) bool {
	switch c.kind {
	case cellPointer:
		return atomic.LoadPointer((*unsafe.Pointer)(a)) == atomic.LoadPointer((*unsafe.Pointer)(b))
	case cellWord:
		return atomic.LoadUint32((*uint32)(a)) == atomic.LoadUint32((*uint32)(b))
	case cellLong:
		return atomic.LoadUint64((*uint64)(a)) == atomic.LoadUint64((*uint64)(b))
	default:
		return bytes.Equal(raw(a, c.size), raw(b, c.size))
	}
}

// write writes n values at from to to, without reading or touching what is left out, which other goroutines may be using.
// What is equal is not written: they may read it.
func (p *plan) write(to, from unsafe.Pointer, n int) {
	if p.whole && inOne(p.typ) {
		reflect.Copy(reflect.SliceAt(p.typ, to, n), reflect.SliceAt(p.typ, from, n))
		return
	}
	for i := range n {
		at := uintptr(i) * p.size //nolint:gosec // an index
		for j := range p.cells {
			c := &p.cells[j]
			c.write(unsafe.Add(to, at+c.off), unsafe.Add(from, at+c.off))
		}
	}
}

// write copies the cell from from to to when they differ.
func (c *cell) write(to, from unsafe.Pointer) {
	switch {
	case c.kind == cellArray:
		if !c.elem.same(to, from, c.n) {
			c.elem.write(to, from, c.n)
		}
	case c.same(to, from):
	case c.kind == cellPointer:
		atomic.StorePointer((*unsafe.Pointer)(to), atomic.LoadPointer((*unsafe.Pointer)(from)))
	case c.kind == cellWord:
		atomic.StoreUint32((*uint32)(to), atomic.LoadUint32((*uint32)(from)))
	case c.kind == cellLong:
		atomic.StoreUint64((*uint64)(to), atomic.LoadUint64((*uint64)(from)))
	default:
		reflect.NewAt(c.typ, to).Elem().Set(reflect.NewAt(c.typ, from).Elem())
	}
}

// copy returns a copy of n values at ptr, without what is left out.
func (p *plan) copy(ptr unsafe.Pointer, n int) unsafe.Pointer {
	saved := p.room(n)
	switch {
	case !p.whole:
		p.write(saved, ptr, n)
	case n == 1:
		reflect.NewAt(p.typ, saved).Elem().Set(reflect.NewAt(p.typ, ptr).Elem())
	default:
		reflect.Copy(reflect.SliceAt(p.typ, saved, n), reflect.SliceAt(p.typ, ptr, n))
	}
	return saved
}

// room makes memory for n values.
func (p *plan) room(n int) unsafe.Pointer {
	if n == 1 {
		return reflect.New(p.typ).UnsafePointer()
	}
	return reflect.MakeSlice(p.slice, n, n).UnsafePointer()
}

// raw is the memory of size bytes at ptr.
func raw(ptr unsafe.Pointer, size uintptr) []byte { return unsafe.Slice((*byte)(ptr), size) } //nolint:gosec // memory that exists
