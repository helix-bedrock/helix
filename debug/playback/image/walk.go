package image

import (
	"reflect"
	"sync"
	"sync/atomic"
	"unsafe"
)

// mapEntries stands in block.n for the entries of a map, which is no run of values.
const mapEntries = -1

// block is a piece of memory and what it held. Images share it for as long as the memory stays the same.
type block struct {
	// ptr is where the memory starts, plan the type of one element of it and n how many there are, 1 for what a pointer
	// points at. Together they name it: the same address holds a struct and its first field. With mapEntries ptr is the map.
	ptr  unsafe.Pointer
	plan *plan
	n    int
	// saved is a copy of the memory, entries that of a map. A mutex has neither: it is only taken.
	saved   unsafe.Pointer
	entries *entries
	// seen is the last walk that came by, born the image that keeps it (walker.count).
	seen, born uint64
}

// size is how many bytes the copy takes.
func (b *block) size() int64 {
	if b.entries != nil {
		return int64(b.plan.key.size+b.plan.value.size) * int64(b.entries.n) //nolint:gosec // the size of memory that exists
	}
	return int64(b.plan.size) * int64(b.n) //nolint:gosec // the size of memory that exists
}

// walker follows the pointers of the images of one world, one image after the other, and remembers what the last one
// found: what did not change since is neither copied nor kept twice.
type walker struct {
	plans plans
	// blocks are what was found so far, the last copy of each.
	blocks table
	// img is the image being taken, before the number of the one before it and last that of the newest.
	img          *Image
	before, last uint64
	// round numbers the walks: block.seen.
	round uint64
	// todo are the pieces of memory whose pointers were not followed yet.
	todo []piece
	// locks are the mutexes come by, held while the image is taken, and busy is set when one was not free.
	locks lockSet
	busy  bool
	// mapAt is the map being read, where package reflect finds it.
	mapAt unsafe.Pointer
}

// piece is memory to be followed: n values, or the map at ptr for mapEntries.
type piece struct {
	ptr  unsafe.Pointer
	plan *plan
	n    int
}

// walk copies everything reachable from roots, up to Rules.MaxBytes. It reports false, with no mutex taken, when one was
// not free.
func (w *walker) walk(roots []any) bool {
	most := w.plans.rules.MaxBytes
	w.img, w.busy, w.todo = &Image{walker: w, number: w.last}, false, w.todo[:0]
	w.round++
	for _, root := range roots {
		w.scanAny(root)
	}
	for len(w.todo) > 0 && !w.busy && (most <= 0 || w.img.size <= most) {
		last := len(w.todo) - 1
		p := w.todo[last]
		w.todo = w.todo[:last]
		if p.n == mapEntries {
			w.addMap(p.ptr, p.plan)
			continue
		}
		w.scanAll(p.ptr, p.plan, p.n)
	}
	if w.busy {
		w.locks.release()
	}
	return !w.busy
}

// count has the image hold b.
func (w *walker) count(b *block) {
	b.seen = w.round
	size := b.size()
	w.img.size += size
	if b.born == 0 || b.born > w.before { // not kept by the image before this one
		b.born = w.img.number
		w.img.own += size
	}
	w.img.blocks = append(w.img.blocks, b)
}

// add copies the n elements at ptr, unless the image has them, and has their pointers followed.
func (w *walker) add(ptr unsafe.Pointer, p *plan, n int) {
	if ptr == nil || n == 0 || p.size == 0 {
		return
	}
	w.plans.fill(p)
	if p.skip {
		return
	}
	at := w.blocks.find(ptr, p, n)
	b := *at
	if b != nil && b.seen == w.round {
		return
	}
	if len(p.locks) > 0 {
		if !w.lockIn(ptr, p, n) {
			w.busy = true
			return
		}
		at = w.blocks.find(ptr, p, n) // the mutexes are in the table too
	}
	if b == nil || !p.same(ptr, b.saved, n) {
		b = &block{ptr: ptr, plan: p, n: n, saved: p.copy(ptr, n)}
		w.blocks.put(at, b)
	}
	w.count(b)
	if len(p.refs) > 0 {
		w.todo = append(w.todo, piece{ptr, p, n})
	}
}

// scanAll follows the pointers of n values.
func (w *walker) scanAll(ptr unsafe.Pointer, p *plan, n int) {
	if len(p.refs) == 0 {
		return
	}
	for i := range n {
		w.scan(unsafe.Add(ptr, uintptr(i)*p.size), p) //nolint:gosec // an index
	}
}

// scan follows the pointers of the value at ptr.
func (w *walker) scan(ptr unsafe.Pointer, p *plan) {
	for i := range p.refs {
		r := &p.refs[i]
		at := unsafe.Add(ptr, r.off)
		switch r.kind {
		case refPointer:
			w.add(*(*unsafe.Pointer)(at), r.elem, 1)
		case refAtomic:
			w.add(atomic.LoadPointer((*unsafe.Pointer)(at)), r.elem, 1)
		case refSlice:
			s := *(*[]byte)(at)                                        // only its pointer and length are used, which every slice has in the same place
			w.add(unsafe.Pointer(unsafe.SliceData(s)), r.elem, len(s)) //nolint:gosec // the slice's memory
		case refAny:
			w.scanAny(*(*any)(at))
		case refMethods:
			w.scanAny(any(*(*interface{ methods() })(at))) // no method is called: this only takes the type out of the method table
		case refMap:
			w.scanMap(*(*unsafe.Pointer)(at), r.elem)
		case refSyncMap:
			w.addSyncMap((*sync.Map)(at))
		case refArray:
			w.scanAll(at, r.elem, r.n)
		}
	}
}

// scanAny follows the pointers of the value in e.
func (w *walker) scanAny(e any) {
	if e == nil {
		return
	}
	p := w.plans.inside(e)
	at := words(&e)[1]
	switch {
	case p.skip || len(p.refs) == 0:
	case !p.direct:
		w.scan(at, p)
	case p.refs[0].kind == refMap:
		w.scanMap(at, p.refs[0].elem)
	case p.refs[0].kind == refArray: // of one pointer
		w.add(at, p.refs[0].elem.refs[0].elem, 1)
	default: // a pointer, or a struct of nothing else
		w.add(at, p.refs[0].elem, 1)
	}
}

// scanMap has the map at ptr copied.
func (w *walker) scanMap(ptr unsafe.Pointer, p *plan) {
	if ptr != nil {
		w.todo = append(w.todo, piece{ptr, p, mapEntries})
	}
}

// addMap copies a map, unless the image has it, and follows the pointers of its entries.
func (w *walker) addMap(ptr unsafe.Pointer, p *plan) {
	at := w.blocks.find(ptr, p, mapEntries)
	b := *at
	if b != nil && b.seen == w.round {
		return
	}
	w.mapAt = ptr
	m := reflect.NewAt(p.typ, unsafe.Pointer(&w.mapAt)).Elem() //nolint:gosec // a map value is one pointer
	if b == nil || !b.entries.same(m, p) {
		b = &block{ptr: ptr, plan: p, n: mapEntries, entries: copyEntries(m, p)}
		w.blocks.put(at, b)
	}
	w.mapAt = nil
	w.count(b)
	w.scanAll(b.entries.keys, p.key, b.entries.n)
	w.scanAll(b.entries.values, p.value, b.entries.n)
}

// addSyncMap copies a sync.Map and follows the pointers of its entries.
func (w *walker) addSyncMap(m *sync.Map) {
	c := syncMapCopy{m: m}
	m.Range(func(k, v any) bool {
		c.entries = append(c.entries, k, v)
		w.scanAny(k)
		w.scanAny(v)
		return true
	})
	w.img.syncMaps = append(w.img.syncMaps, c)
}

// table finds blocks by what they are a copy of: open addressing, at most half full.
type table struct {
	// slots hold the blocks, nil where there is none; how many there are is always a power of two.
	slots []*block
	// used is how many of them hold one.
	used int
}

const (
	// tableStart is how many slots a table starts with.
	tableStart = 1 << 10
	// spread is 2^64 divided by the golden ratio, an odd number: multiplying by it spreads addresses that lie side by side.
	spread = 0x9E3779B97F4A7C15
)

// find returns the slot of the block of n elements of p at ptr, an empty one if there is none. It is good until the
// next find.
func (t *table) find(ptr unsafe.Pointer, p *plan, n int) **block {
	if t.used*2 >= len(t.slots) {
		t.move(max(tableStart, len(t.slots)*2), func(*block) bool { return true })
	}
	mask := uint64(len(t.slots) - 1)
	for i := hash(ptr, p, n); ; i++ {
		at := &t.slots[i&mask]
		if b := *at; b == nil || b.ptr == ptr && b.plan == p && b.n == n {
			return at
		}
	}
}

// put sets the slot at, which find returned.
func (t *table) put(at **block, b *block) {
	if *at == nil {
		t.used++
	}
	*at = b
}

// move makes the table one of size slots with the blocks keep reports true for.
func (t *table) move(size int, keep func(*block) bool) {
	old := t.slots
	t.slots, t.used = make([]*block, size), 0
	mask := uint64(size - 1) //nolint:gosec // a size
	for _, b := range old {
		if b == nil || !keep(b) {
			continue
		}
		i := hash(b.ptr, b.plan, b.n)
		for t.slots[i&mask] != nil {
			i++
		}
		t.slots[i&mask] = b
		t.used++
	}
}

// hash is where in a table a block is looked for first.
func hash(ptr unsafe.Pointer, p *plan, n int) uint64 {
	h := (uint64(uintptr(ptr)) ^ uint64(uintptr(unsafe.Pointer(p)))<<20 ^ uint64(n)<<48) * spread //nolint:gosec // only the bits count
	return h ^ h>>32
}
