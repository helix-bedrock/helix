package image

import (
	"errors"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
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
	// wordSize and longSize are the bytes of the atomic numbers.
	wordSize, longSize = unsafe.Sizeof(uint32(0)), unsafe.Sizeof(uint64(0))
)

var (
	// mutexType and rwMutexType are the locks an image takes.
	mutexType   = reflect.TypeFor[sync.Mutex]()
	rwMutexType = reflect.TypeFor[sync.RWMutex]()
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

// lockIn takes the mutexes held by value in v, false if one is not free.
func (w *walker) lockIn(v reflect.Value) bool {
	t := v.Type()
	l := w.layout(t)
	switch {
	case t == mutexType || t == rwMutexType:
		return w.lock(v.Addr().UnsafePointer(), t)
	case !l.locks:
	case t.Kind() == reflect.Array:
		for i := range v.Len() {
			if !w.lockIn(v.Index(i)) {
				return false
			}
		}
	case t.Kind() == reflect.Struct:
		for i := range t.NumField() {
			if t.Field(i).Tag.Get(fieldTag) != tagSkip && !w.lockIn(v.Field(i)) {
				return false
			}
		}
	}
	return true
}

// lock takes the mutex of type t at ptr, unless the image has it: a mutex is come by again through a pointer into what
// holds it.
func (w *walker) lock(ptr unsafe.Pointer, t reflect.Type) bool {
	if _, ok := w.locked[ptr]; ok {
		return true
	}
	var l locker = (*sync.Mutex)(ptr)
	if t == rwMutexType {
		l = (*sync.RWMutex)(ptr)
	}
	if !w.locks.take(l) {
		return false
	}
	w.locked[ptr] = struct{}{}
	return true
}

// isAtomic reports a type of package sync/atomic.
func isAtomic(t reflect.Type) bool { return t.PkgPath() == atomicPackage && t.Kind() == reflect.Struct }

// writeAtomic copies the atomic from to to when they differ. One of a kind it does not know is copied as it is.
func writeAtomic(to, from reflect.Value) {
	t := to.Type()
	a, b := to.Addr().UnsafePointer(), from.Addr().UnsafePointer()
	switch {
	case isAtomicPointer(t):
		if v := atomic.LoadPointer((*unsafe.Pointer)(b)); atomic.LoadPointer((*unsafe.Pointer)(a)) != v {
			atomic.StorePointer((*unsafe.Pointer)(a), v)
		}
	case t.Size() == wordSize:
		if v := atomic.LoadUint32((*uint32)(b)); atomic.LoadUint32((*uint32)(a)) != v {
			atomic.StoreUint32((*uint32)(a), v)
		}
	case t.Size() == longSize:
		if v := atomic.LoadUint64((*uint64)(b)); atomic.LoadUint64((*uint64)(a)) != v {
			atomic.StoreUint64((*uint64)(a), v)
		}
	default:
		to.Set(from)
	}
}
