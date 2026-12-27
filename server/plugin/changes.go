package plugin

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
)

// Changes is a value plugins change, such as the enchantments or the recipes, that knows who
// changed what: turning a plugin off takes its changes out, and turning it on again puts back
// those of its Setup. What a plugin changed while it was on is forgotten as it goes off, since
// its Enable makes it again.
//
// The value is never changed in place: each change makes a new one, so readers need no lock
// and keep the one they got. Safe from any goroutine.
type Changes[T any] struct {
	clone   func(*T) *T
	changed func(old, next *T)
	cur     atomic.Pointer[T]

	mu      sync.Mutex
	base    *T
	edits   []recorded[T]
	running bool
}

// Edit is one change. Apply runs again, on another value, whenever what is under it changed,
// so it must only change the value it is given. An edit replaces its owner's last one with
// the same Key; a nil Key replaces none.
type Edit[T any] struct {
	Key   any
	Apply func(v *T)
}

type recorded[T any] struct {
	Edit[T]
	by *Owner
	// boot is an edit from Setup, on whether it is in the value now.
	boot, on bool
}

// NewChanges returns Changes over a value. clone copies what an Edit may change in place.
func NewChanges[T any](base *T, clone func(*T) *T) *Changes[T] {
	c := &Changes[T]{clone: clone, base: base}
	c.cur.Store(base)
	return c
}

// Fork returns a value of its own that starts with the edits c has: a change of one is not seen in the other. What
// OnSwap set stays with c. Call it before Run.
func (c *Changes[T]) Fork() *Changes[T] {
	c.mu.Lock()
	defer c.mu.Unlock()
	f := &Changes[T]{clone: c.clone, base: c.base, edits: slices.Clone(c.edits)}
	f.cur.Store(c.cur.Load())
	return f
}

// OnSwap sets what runs after the value was replaced, on the goroutine that did it. Set it
// before Run.
func (c *Changes[T]) OnSwap(fn func(old, next *T)) { c.changed = fn }

// Load is the value now. Do not change it.
func (c *Changes[T]) Load() *T { return c.cur.Load() }

// Set adds a change. by is the plugin that makes it, nil for the server itself, whose changes
// are never taken out.
func (c *Changes[T]) Set(by *Owner, key any, apply func(v *T)) {
	c.Change(by, func(*T) []Edit[T] { return []Edit[T]{{Key: key, Apply: apply}} })
}

// Change adds the changes make works out from the value. make runs again if the value was
// changed meanwhile. It reports whether the plugin is on, or the server still sets up.
func (c *Changes[T]) Change(by *Owner, work func(cur *T) []Edit[T]) bool {
	for {
		cur := c.cur.Load()
		edits := work(cur)
		old, next, again, ok := c.add(by, cur, edits)
		if again {
			continue
		}
		if next != old && c.changed != nil {
			c.changed(old, next)
		}
		return ok
	}
}

// add records edits worked out from seen, and says to work them out again if that is old.
func (c *Changes[T]) add(by *Owner, seen *T, edits []Edit[T]) (old, next *T, again, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur.Load() != seen {
		return nil, nil, true, false
	}
	if c.running && by != nil && !by.Enabled() {
		return seen, seen, false, false
	}
	if len(edits) == 0 {
		return seen, seen, false, true
	}
	replaced := false
	for _, e := range edits {
		if e.Key != nil {
			n := len(c.edits)
			c.edits = slices.DeleteFunc(c.edits, func(o recorded[T]) bool {
				return o.by == by && o.boot == !c.running && o.Key == e.Key
			})
			replaced = replaced || len(c.edits) != n
		}
		c.edits = append(c.edits, recorded[T]{Edit: e, by: by, boot: !c.running, on: true})
	}
	c.fold()
	if replaced {
		c.rebuild()
		return seen, c.cur.Load(), false, true
	}
	v := c.clone(seen)
	for _, e := range edits {
		e.Apply(v)
	}
	c.cur.Store(v)
	return seen, v, false, true
}

// fold makes the server's own changes that no plugin's come before part of the base, so they
// do not add up.
func (c *Changes[T]) fold() {
	n := 0
	for n < len(c.edits) && c.edits[n].by == nil {
		n++
	}
	if n == 0 {
		return
	}
	v := c.clone(c.base)
	for _, e := range c.edits[:n] {
		e.Apply(v)
	}
	c.base = v
	c.edits = slices.Delete(c.edits, 0, n)
}

// rebuild makes the value again from the changes that are on.
func (c *Changes[T]) rebuild() {
	v := c.clone(c.base)
	for i := range c.edits {
		if c.edits[i].on {
			c.edits[i].apply(v)
		}
	}
	c.cur.Store(v)
}

// apply runs a change again. A panic is the plugin's, and the others' changes go on.
func (e *recorded[T]) apply(v *T) {
	defer func() {
		if e.by == nil {
			return
		}
		if r := recover(); r != nil {
			e.by.Panicked(WhatChange, r)
		}
	}()
	e.Apply(v)
}

// Run ends setting up: from now on only the changes of plugins that are on count.
func (c *Changes[T]) Run() {
	c.mu.Lock()
	c.running = true
	c.mu.Unlock()
	c.Refresh()
}

// Refresh makes the value what the plugins that are on make it. Call it after one was turned
// on or off.
func (c *Changes[T]) Refresh() {
	old, next := c.refresh()
	if old != next && c.changed != nil {
		c.changed(old, next)
	}
}

func (c *Changes[T]) refresh() (old, next *T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	old = c.cur.Load()
	if !c.running {
		return old, old
	}
	dirty := false
	c.edits = slices.DeleteFunc(c.edits, func(e recorded[T]) bool {
		gone := !e.boot && e.by != nil && !e.by.Enabled()
		dirty = dirty || gone
		return gone
	})
	for i := range c.edits {
		e := &c.edits[i]
		if on := e.by == nil || e.by.Enabled(); on != e.on {
			e.on, dirty = on, true
		}
	}
	if dirty {
		c.rebuild()
		c.fold()
	}
	return old, c.cur.Load()
}

// Table is the value now, nil for a nil Changes: it differs from an earlier one only if the
// value was changed. Do not change it.
func (c *Changes[T]) Table() *T {
	if c == nil {
		return nil
	}
	return c.cur.Load()
}

// Get is the value now, the zero value of a nil Changes. Do not change what it holds.
func (c *Changes[T]) Get() T {
	if c == nil {
		var zero T
		return zero
	}
	return *c.cur.Load()
}

// Value returns Changes over a value that holds nothing an Edit changes in place.
func Value[T any](v T) *Changes[T] {
	return NewChanges(&v, func(old *T) *T { out := *old; return &out })
}

// Map returns Changes over a map. Its values are replaced, not changed in place.
func Map[K comparable, V any](m map[K]V) *Changes[map[K]V] {
	if m == nil {
		m = map[K]V{}
	}
	return NewChanges(&m, func(old *map[K]V) *map[K]V { out := maps.Clone(*old); return &out })
}
