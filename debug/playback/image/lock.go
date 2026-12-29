package image

import (
	"errors"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

// Goroutines that are on no region, such as those of connections, the console, the listener and plugins, read the
// world while its regions stand still. What they read is behind a mutex, atomic, or never changed after it was made. So
// an image takes every mutex it comes by, reads and writes atomics as atomics, and writes nothing that is as it was.

// ErrBusy is returned when a mutex of the world stayed taken for longer than busyWait: whoever has it waits for the
// world, which waits for the image.
var ErrBusy = errors.New("image: something keeps a part of the world locked")

const (
	// busyWait is how long an image tries to get every mutex at once, and tryWait how long for one before it gives the
	// others back, as their owners may be waiting for each other.
	busyWait, tryWait = time.Second, 2 * time.Millisecond
)

// locker is a mutex that can be tried.
type locker interface {
	TryLock() bool
	Unlock()
}

// lockSet are the mutexes an image has.
type lockSet []locker

// take takes l too, false if it is not free in time.
func (s *lockSet) take(l locker) bool {
	for start := time.Now(); !l.TryLock(); runtime.Gosched() {
		if time.Since(start) > tryWait {
			return false
		}
	}
	*s = append(*s, l)
	return true
}

// release gives all of them back.
func (s *lockSet) release() {
	for i := len(*s) - 1; i >= 0; i-- {
		(*s)[i].Unlock()
	}
	*s = (*s)[:0]
}

// takeAll takes every one of locks at once, or none.
func takeAll(locks []locker) (lockSet, error) {
	held := make(lockSet, 0, len(locks))
	err := retry(func() bool {
		for _, l := range locks {
			if !held.take(l) {
				held.release()
				return false
			}
		}
		return true
	})
	return held, err
}

// retry runs fn until it reports true, ErrBusy when it never does.
func retry(fn func() bool) error {
	for start := time.Now(); !fn(); time.Sleep(tryWait) {
		if time.Since(start) > busyWait {
			return ErrBusy
		}
	}
	return nil
}

// lockIn takes the mutexes in n values at ptr, false if one is not free.
func (w *walker) lockIn(ptr unsafe.Pointer, p *plan, n int) bool {
	for i := range n {
		for _, l := range p.locks {
			if !w.lock(unsafe.Add(ptr, uintptr(i)*p.size+l.off), l.plan) { //nolint:gosec // an index
				return false
			}
		}
	}
	return true
}

// lock takes the mutex at ptr, unless the image has it: a mutex is come by again through a pointer into what holds it.
func (w *walker) lock(ptr unsafe.Pointer, p *plan) bool {
	at := w.blocks.find(ptr, p, 1)
	b := *at
	if b != nil && b.seen == w.round {
		return true
	}
	var l locker = (*sync.Mutex)(ptr)
	if p.typ == rwMutexType {
		l = (*sync.RWMutex)(ptr)
	}
	if !w.locks.take(l) {
		return false
	}
	if b == nil {
		b = &block{ptr: ptr, plan: p, n: 1}
		w.blocks.put(at, b)
	}
	b.seen = w.round
	return true
}
