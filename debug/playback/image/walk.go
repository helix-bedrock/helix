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

const (
	// fieldTag is the struct tag that says how a field is treated, tagSkip its value for a field that is neither
	// read nor written back. On a field named _ it leaves out every value of the struct (blankField).
	fieldTag = "image"
	tagSkip  = "-"
	// blankField is the name of a field that is only there for its tag.
	blankField = "_"
	// atomicPointer is how the name of every atomic.Pointer type starts.
	atomicPointer = "Pointer["
)

var (
	// syncMapType is sync.Map, which is copied through its methods: its nodes hide their type.
	syncMapType = reflect.TypeFor[sync.Map]()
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

// layout is what a type needs, worked out once.
type layout struct {
	// pointers is set when a value of the type can lead to more memory.
	pointers bool
	// skip is set when the type is never entered.
	skip bool
	// whole is set when the type can be written back in one go: no part of it is left out.
	whole bool
	// locks is set when a value of the type holds a mutex itself.
	locks bool
}

// walker follows the pointers of one image.
type walker struct {
	rules   Rules
	layouts map[reflect.Type]layout
	// img is the image being taken, prev the one before and prevIndex where its blocks are.
	img, prev *Image
	prevIndex map[key]int
	// seen and seenMaps are what the image already has.
	seen     map[key]struct{}
	seenMaps map[unsafe.Pointer]struct{}
	// todo are the blocks whose pointers were not followed yet.
	todo []key
	// locks are the mutexes come by, held while the image is taken, and busy is set when one was not free.
	locks lockSet
	// locked are where those are.
	locked map[unsafe.Pointer]struct{}
	busy   bool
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

// skipped reports a type that is never entered.
func (w *walker) skipped(t reflect.Type) bool { return w.layout(t).skip }

// skips works out skipped by the rules.
func (w *walker) skips(t reflect.Type) bool {
	if locked(t) || leftOut(t) {
		return true
	}
	for _, list := range [...][]reflect.Type{runtimeTypes, w.rules.Skip} {
		for _, s := range list {
			if t == s || s.Kind() == reflect.Interface && t.Kind() != reflect.Interface && (t.Implements(s) || reflect.PointerTo(t).Implements(s)) {
				return true
			}
		}
	}
	return false
}

// layout returns what t needs.
func (w *walker) layout(t reflect.Type) layout {
	if l, ok := w.layouts[t]; ok {
		return l
	}
	l := layout{whole: true}
	switch t.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice:
		l.pointers = true
	case reflect.Array:
		l = w.layout(t.Elem())
	case reflect.Struct:
		switch {
		case t == syncMapType:
			l = layout{pointers: true}
		case locked(t):
			l = layout{locks: t == mutexType || t == rwMutexType}
		case isAtomic(t):
			l = layout{pointers: isAtomicPointer(t)}
		default:
			for i := range t.NumField() {
				f := t.Field(i)
				if f.Tag.Get(fieldTag) == tagSkip {
					l.whole = false
					continue
				}
				fl := w.layout(f.Type)
				l.pointers = l.pointers || fl.pointers
				l.whole = l.whole && fl.whole
				l.locks = l.locks || fl.locks
			}
		}
	}
	if l.skip = w.skips(t); l.skip {
		l.whole = l.whole && t.Kind() != reflect.Struct
		l.locks = l.locks && locked(t)
	}
	w.layouts[t] = l
	return l
}

// isAtomicPointer reports an atomic.Pointer, whose pointer has no type of its own.
func isAtomicPointer(t reflect.Type) bool {
	return t.PkgPath() == atomicPackage && strings.HasPrefix(t.Name(), atomicPointer)
}

// atomicTarget returns what the atomic.Pointer v points at and its type, which its first field names.
func atomicTarget(v reflect.Value) (unsafe.Pointer, reflect.Type) {
	elem := v.Type().Field(0).Type.Elem().Elem()
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.UnsafePointer {
			return atomic.LoadPointer((*unsafe.Pointer)(f.Addr().UnsafePointer())), elem
		}
	}
	return nil, elem
}

// add copies the n elements of typ at ptr, unless the image has them, and has their pointers followed.
func (w *walker) add(ptr unsafe.Pointer, typ reflect.Type, n int) {
	if ptr == nil || n == 0 || typ.Size() == 0 || w.skipped(typ) {
		return
	}
	k := key{ptr: ptr, typ: typ, n: n}
	if _, ok := w.seen[k]; ok {
		return
	}
	w.seen[k] = struct{}{}
	if live := reflect.SliceAt(typ, ptr, n); w.layout(typ).locks {
		for i := range n {
			if !w.lockIn(live.Index(i)) {
				w.busy = true
				return
			}
		}
	}
	size := int64(typ.Size()) * int64(n) //nolint:gosec // the size of memory that exists
	b := block{key: k}
	whole := w.layout(typ).whole
	if i, ok := w.prevIndex[k]; ok && whole && bytes.Equal(raw(ptr, typ, n), raw(w.prev.blocks[i].saved.UnsafePointer(), typ, n)) {
		b.saved = w.prev.blocks[i].saved
	} else {
		b.saved = reflect.MakeSlice(reflect.SliceOf(typ), n, n)
		if live := reflect.SliceAt(typ, ptr, n); whole {
			reflect.Copy(b.saved, live)
		} else {
			for i := range n {
				w.write(b.saved.Index(i), live.Index(i))
			}
		}
		w.img.own += size
	}
	w.img.size += size
	w.img.index[k] = len(w.img.blocks)
	w.img.blocks = append(w.img.blocks, b)
	if w.layout(typ).pointers {
		w.todo = append(w.todo, k)
	}
}

// scanAll follows the pointers of a block.
func (w *walker) scanAll(k key) {
	s := reflect.SliceAt(k.typ, k.ptr, k.n)
	for i := range k.n {
		w.scan(s.Index(i))
	}
}

// scan follows the pointers of one value.
func (w *walker) scan(v reflect.Value) {
	t := v.Type()
	if !w.layout(t).pointers || w.skipped(t) {
		return
	}
	switch t.Kind() {
	case reflect.Pointer:
		w.add(v.UnsafePointer(), t.Elem(), 1)
	case reflect.Slice:
		w.add(v.UnsafePointer(), t.Elem(), v.Len())
	case reflect.Interface:
		if !v.IsNil() {
			w.scan(v.Elem())
		}
	case reflect.Map:
		w.addMap(v)
	case reflect.Array:
		for i := range v.Len() {
			w.scan(v.Index(i))
		}
	case reflect.Struct:
		w.scanStruct(v, t)
	}
}

// scanStruct follows the pointers of a struct's fields.
func (w *walker) scanStruct(v reflect.Value, t reflect.Type) {
	switch {
	case t == syncMapType:
		if v.CanAddr() {
			w.addSyncMap((*sync.Map)(v.Addr().UnsafePointer()))
		}
	case isAtomicPointer(t):
		ptr, elem := atomicTarget(v)
		w.add(ptr, elem, 1)
	default:
		for i := range t.NumField() {
			if t.Field(i).Tag.Get(fieldTag) != tagSkip {
				w.scan(v.Field(i))
			}
		}
	}
}

// addMap copies a map and follows the pointers of its entries.
func (w *walker) addMap(v reflect.Value) {
	ptr := v.UnsafePointer()
	if ptr == nil {
		return
	}
	if _, ok := w.seenMaps[ptr]; ok {
		return
	}
	w.seenMaps[ptr] = struct{}{}
	// The same map, free of the mark that it came from an unexported field.
	m := reflect.NewAt(v.Type(), unsafe.Pointer(&ptr)).Elem() //nolint:gosec // a map value is one pointer
	n := m.Len()
	c := mapCopy{m: m, keys: reflect.MakeSlice(reflect.SliceOf(m.Type().Key()), n, n), values: reflect.MakeSlice(reflect.SliceOf(m.Type().Elem()), n, n)}
	i := 0
	for it := m.MapRange(); it.Next(); i++ {
		c.keys.Index(i).Set(it.Key())
		c.values.Index(i).Set(it.Value())
		w.scan(c.keys.Index(i))
		w.scan(c.values.Index(i))
	}
	size := int64(n) * int64(m.Type().Key().Size()+m.Type().Elem().Size()) //nolint:gosec // the size of memory that exists
	w.img.size, w.img.own = w.img.size+size, w.img.own+size
	w.img.maps = append(w.img.maps, c)
}

// addSyncMap copies a sync.Map and follows the pointers of its entries.
func (w *walker) addSyncMap(m *sync.Map) {
	c := syncMapCopy{m: m}
	m.Range(func(k, v any) bool {
		c.entries = append(c.entries, k, v)
		for _, e := range [...]any{k, v} {
			if e != nil {
				w.scan(reflect.ValueOf(e))
			}
		}
		return true
	})
	w.img.syncMaps = append(w.img.syncMaps, c)
}

// write writes from to to without reading or touching the parts that are left out, which other goroutines may be using.
// What is equal is not written: they may read it.
func (w *walker) write(to, from reflect.Value) {
	t := to.Type()
	switch l := w.layout(t); {
	case l.skip || t == syncMapType:
	case isAtomic(t):
		writeAtomic(to, from)
	case l.whole && bytes.Equal(raw(to.Addr().UnsafePointer(), t, 1), raw(from.Addr().UnsafePointer(), t, 1)):
	case l.whole && inOne(t):
		to.Set(from)
	case t.Kind() == reflect.Array:
		for i := range to.Len() {
			w.write(to.Index(i), from.Index(i))
		}
	case t.Kind() == reflect.Struct:
		for i := range t.NumField() {
			if t.Field(i).Tag.Get(fieldTag) != tagSkip {
				w.write(field(to, i), field(from, i))
			}
		}
	}
}

// inOne reports a type that is written in one go when it changed: a plain value, or an array of those. Of a struct only
// the fields that changed are written.
func inOne(t reflect.Type) bool {
	return t.Kind() != reflect.Struct && (t.Kind() != reflect.Array || inOne(t.Elem()))
}

// field returns a struct's field, free of the mark that it is unexported.
func field(v reflect.Value, i int) reflect.Value {
	f := v.Field(i)
	return reflect.NewAt(f.Type(), f.Addr().UnsafePointer()).Elem()
}
