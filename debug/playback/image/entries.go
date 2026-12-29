package image

import (
	"hash/maphash"
	"math/bits"
	"reflect"
	"sync"
	"unsafe"
)

// entries is the copy of the entries of one map.
type entries struct {
	// keys and values are n of each, in one order.
	keys, values unsafe.Pointer
	n            int
	// sum tells whether a map has the same entries, in whatever order it lists them.
	sum uint64
}

// mapSeed is the seed of the sums of entries.
var mapSeed = maphash.MakeSeed()

// entrySum is what an entry adds to the sum of its map.
func entrySum(k, v unsafe.Pointer, p *plan) uint64 {
	hi, lo := bits.Mul64(maphash.Bytes(mapSeed, raw(k, p.key.size)), maphash.Bytes(mapSeed, raw(v, p.value.size))^spread)
	return hi ^ lo
}

// copyEntries copies the entries of m, a map of type p.
func copyEntries(m reflect.Value, p *plan) *entries {
	e := &entries{n: m.Len()}
	keys, values := reflect.MakeSlice(p.key.slice, e.n, e.n), reflect.MakeSlice(p.value.slice, e.n, e.n)
	e.keys, e.values = keys.UnsafePointer(), values.UnsafePointer()
	i := 0
	for it := m.MapRange(); it.Next(); i++ {
		k, v := keys.Index(i), values.Index(i)
		k.SetIterKey(it)
		v.SetIterValue(it)
		e.sum += entrySum(k.Addr().UnsafePointer(), v.Addr().UnsafePointer(), p)
	}
	return e
}

// same reports whether m, a map of type p, holds just what was copied.
func (e *entries) same(m reflect.Value, p *plan) bool {
	if m.Len() != e.n {
		return false
	}
	if e.n == 0 {
		return true
	}
	k, v := p.keyRoom.Addr().UnsafePointer(), p.valueRoom.Addr().UnsafePointer()
	var sum uint64
	for it := m.MapRange(); it.Next(); {
		p.keyRoom.SetIterKey(it)
		p.valueRoom.SetIterValue(it)
		sum += entrySum(k, v, p)
	}
	p.keyRoom.SetZero()
	p.valueRoom.SetZero()
	return sum == e.sum
}

// restore makes the map at ptr, of type p, what was copied. One that is so already is left alone: other goroutines may
// be reading it.
func (e *entries) restore(ptr unsafe.Pointer, p *plan) {
	m := reflect.NewAt(p.typ, unsafe.Pointer(&ptr)).Elem() //nolint:gosec // a map value is one pointer
	if e.same(m, p) {
		return
	}
	m.Clear()
	keys, values := reflect.SliceAt(p.key.typ, e.keys, e.n), reflect.SliceAt(p.value.typ, e.values, e.n)
	for i := range e.n {
		m.SetMapIndex(keys.Index(i), values.Index(i))
	}
}

// syncMapCopy is the copy of one sync.Map.
type syncMapCopy struct {
	// m is the map itself.
	m *sync.Map
	// entries are its keys and values in turn.
	entries []any
}

// restore puts back the entries that differ: other goroutines may be reading the map.
func (c syncMapCopy) restore() {
	kept := make(map[any]bool, len(c.entries)/2)
	for i := 0; i < len(c.entries); i += 2 {
		kept[c.entries[i]] = true
		if now, ok := c.m.Load(c.entries[i]); !ok || *words(&now) != *words(&c.entries[i+1]) {
			c.m.Store(c.entries[i], c.entries[i+1])
		}
	}
	c.m.Range(func(k, _ any) bool {
		if !kept[k] {
			c.m.Delete(k)
		}
		return true
	})
}
