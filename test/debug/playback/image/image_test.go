package image_test

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/helix-bedrock/helix/debug/playback/image"
)

// part is a piece of a made-up world that points back at it.
type part struct {
	owner *thing
	n     int
}

// thing holds one of everything a world's memory is made of.
type thing struct {
	mu     sync.Mutex
	rng    *rand.PCG
	parts  []*part
	flat   []int32
	byName map[string]*part
	count  atomic.Int64
	next   atomic.Pointer[part]
	shared sync.Map
	any    any
	array  [2]*part
	log    *outside `image:"-"`
	step   func()
}

// outside stands for what is not the world's.
type outside struct{ lines int }

func build() *thing {
	th := &thing{rng: rand.NewPCG(1, 2), flat: []int32{1, 2, 3}, byName: map[string]*part{}, log: &outside{}}
	p := &part{owner: th, n: 1}
	th.parts = append(make([]*part, 0, 8), p)
	th.byName["a"], th.any, th.array[1] = p, p, p
	th.next.Store(p)
	th.shared.Store("k", p)
	// It captures the part, not a copy: it must still work on the same one after a restore.
	th.step = func() { p.n++ }
	return th
}

// change changes every part of th.
func change(th *thing) {
	th.step()
	q := &part{owner: th, n: 50}
	th.parts = append(th.parts, q)
	th.flat[1] = 9
	th.byName["b"] = q
	delete(th.byName, "a")
	th.count.Add(5)
	th.next.Store(q)
	th.shared.Store("k", q)
	th.shared.Store("l", q)
	th.any, th.array[0] = 3, q
	th.log.lines++
}

func TestRestoreInPlace(t *testing.T) {
	th := build()
	p := th.parts[0]
	img, err := image.Take(image.Rules{}, nil, th)
	if err != nil {
		t.Fatal(err)
	}
	first := th.rng.Uint64()
	for round := range 2 {
		change(th)
		if err := img.Restore(); err != nil {
			t.Fatal(err)
		}
		// The restore takes the mutex and gives it back; one that is taken is TestGoesOnBesideReaders.
		if !th.mu.TryLock() {
			t.Fatal("the mutex stayed taken")
		}
		th.mu.Unlock()
		l, _ := th.shared.Load("k")
		_, extra := th.shared.Load("l")
		switch {
		case p.n != 1, len(th.parts) != 1 || th.parts[0] != p, th.flat[1] != 2:
			t.Fatalf("round %d: part %d, parts %v, flat %v", round, p.n, th.parts, th.flat)
		case len(th.byName) != 1 || th.byName["a"] != p, th.count.Load() != 0, th.next.Load() != p:
			t.Fatalf("round %d: map %v, count %d", round, th.byName, th.count.Load())
		case l != any(p) || extra, th.any != any(p), th.array != [2]*part{nil, p}:
			t.Fatalf("round %d: sync.Map, interface or array not restored", round)
		case th.log.lines != round+1:
			t.Fatalf("round %d: what is left out was restored", round)
		}
		if got := th.rng.Uint64(); got != first {
			t.Fatalf("round %d: the generator went on with %d, want %d", round, got, first)
		}
	}
	th.step()
	if p.n != 2 {
		t.Fatal("the function no longer works on the part")
	}
}

func TestSharedWithBefore(t *testing.T) {
	th := build()
	th.flat = make([]int32, 1<<16)
	a, err := image.Take(image.Rules{}, nil, th)
	if err != nil {
		t.Fatal(err)
	}
	th.parts[0].n = 7
	b, err := image.Take(image.Rules{}, a, th)
	if err != nil {
		t.Fatal(err)
	}
	if b.Own() > b.Size()/100 {
		t.Errorf("the second image keeps %d of %d bytes for itself", b.Own(), b.Size())
	}
	th.flat[0] = 1
	if err := a.Restore(); err != nil {
		t.Fatal(err)
	}
	if th.parts[0].n != 1 || th.flat[0] != 0 {
		t.Error("the first image was not restored")
	}
	if err := b.Restore(); err != nil {
		t.Fatal(err)
	}
	if th.parts[0].n != 7 {
		t.Error("the second image was not restored")
	}
}

// store is an interface whose implementations are left out.
type store interface{ save() }

func (o *outside) save() { o.lines++ }

func TestSkipsImplementations(t *testing.T) {
	held := struct{ s store }{&outside{}}
	img, err := image.Take(image.Rules{Skip: []reflect.Type{reflect.TypeFor[store]()}}, nil, &held)
	if err != nil {
		t.Fatal(err)
	}
	held.s.save()
	if err := img.Restore(); err != nil {
		t.Fatal(err)
	}
	if o, _ := held.s.(*outside); o.lines != 1 {
		t.Error("the store was put back")
	}
}

func TestLimit(t *testing.T) {
	th := build()
	th.flat = make([]int32, 1<<16)
	if _, err := image.Take(image.Rules{MaxBytes: 1 << 10}, nil, th); !errors.Is(err, image.ErrTooLarge) {
		t.Errorf("got %v", err)
	}
}

// TestLeavesReadMapsAlone puts back a world while another goroutine reads a map of it that did not change, as a
// connection does with the server's tables: nothing may write to that map, not even the same entries.
func TestLeavesReadMapsAlone(t *testing.T) {
	w := struct{ read, changed map[string]int }{map[string]int{"a": 1, "b": 2}, map[string]int{"a": 1}}
	img, err := image.Take(image.Rules{}, nil, &w)
	if err != nil {
		t.Fatal(err)
	}
	read := w.read
	stop, done := make(chan struct{}), make(chan int)
	go func() {
		sum := 0
		for {
			select {
			case <-stop:
				done <- sum
				return
			default:
				sum += read["a"]
			}
		}
	}()
	for range 100 {
		w.changed["a"], w.changed["c"] = 5, 6
		if err := img.Restore(); err != nil {
			t.Fatal(err)
		}
		if w.changed["a"] != 1 || len(w.changed) != 1 {
			t.Fatalf("changed map after the restore: %v", w.changed)
		}
	}
	close(stop)
	<-done
}

// TestGoesOnBesideReaders puts a world back while other goroutines read all of it the way they may: behind its mutex, by
// its atomics, and what never changes. The race detector says whether they meet.
func TestGoesOnBesideReaders(t *testing.T) {
	type names struct {
		sync.RWMutex
		list map[string]int
	}
	w := struct {
		names  names
		count  atomic.Int64
		at     atomic.Pointer[string]
		seen   sync.Map
		fixed  []string
		pair   struct{ fixed, moved int }
		locked names
	}{names: names{list: map[string]int{"a": 1}}, fixed: []string{"x"}}
	first, later := "first", "later"
	w.at.Store(&first)
	w.seen.Store("a", 1)
	img, err := image.Take(image.Rules{}, nil, &w)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			w.names.RLock()
			_ = w.names.list["a"]
			w.names.RUnlock()
			_, _ = w.seen.Load("a")
			_ = w.fixed[0] + *w.at.Load()
			_ = int(w.count.Load()) + w.pair.fixed
		}
	})
	for range 200 {
		w.names.Lock()
		w.names.list["b"] = 2
		w.names.Unlock()
		w.count.Add(1)
		w.at.Store(&later)
		w.seen.Store("b", 2)
		w.pair.moved++
		if err := img.Restore(); err != nil {
			t.Fatal(err)
		}
		if _, ok := w.seen.Load("b"); ok || len(w.names.list) != 1 || w.count.Load() != 0 || w.at.Load() != &first || w.pair.moved != 0 {
			t.Fatal("not all was put back")
		}
	}
	close(stop)
	wg.Wait()
	w.locked.Lock()
	defer w.locked.Unlock()
	if err := img.Restore(); !errors.Is(err, image.ErrBusy) {
		t.Fatalf("with a mutex taken: %v", err)
	}
}
