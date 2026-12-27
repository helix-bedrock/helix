// Package plugin keeps what the engine knows about whoever registers something at boot: an
// Owner per plugin, "minecraft" for vanilla and "server" for the server's own Setup. It says
// whether the plugin is on, counts its panics and measures the time its code takes. The plugin
// system itself is in package helix; this package only holds what every part of the engine
// that calls plugin code shares.
//
// API: stable
package plugin

import (
	"cmp"
	"log/slog"
	"math/rand/v2"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/helix-data/identifier"
)

// The owners that are no plugins.
const (
	// OwnerVanilla owns what the game itself brings.
	OwnerVanilla = identifier.Namespace
	// OwnerServer owns what the server's own Setup adds.
	OwnerServer = "server"
)

// The kinds of code a plugin's panic is logged with (Owner.Panicked).
const (
	// WhatChange is a change to the registry.
	WhatChange = "change"
	// WhatTask is a task of the scheduler.
	WhatTask = "task"
	// WhatSetup is the plugin's Setup.
	WhatSetup = "Setup"
	// WhatEnable is the plugin's Enable.
	WhatEnable = "Enable"
	// WhatDisable is the plugin's Disable.
	WhatDisable = "Disable"
)

// Owner is one plugin as the engine sees it. Safe from any goroutine.
type Owner struct {
	name   string
	owners *Owners
	on     atomic.Bool

	panics atomic.Int64
	calls  atomic.Int64
	nanos  atomic.Int64
}

// Name is the plugin's name.
func (o *Owner) Name() string { return o.name }

// Enabled reports whether the plugin is on: nothing of a disabled plugin is called.
func (o *Owner) Enabled() bool { return o.on.Load() }

// Panicked reports a panic in the plugin's code, recovered by whatever called it. what says
// where, such as the event's name.
func (o *Owner) Panicked(what string, v any) {
	o.panics.Add(1)
	o.owners.panicked(o, what, v, debug.Stack())
}

// Spent adds measured time: one call that took d, standing for weight calls like it.
func (o *Owner) Spent(d time.Duration, weight int64) {
	o.calls.Add(weight)
	o.nanos.Add(int64(d) * weight)
}

// Stats are the Owner's numbers since the server started.
func (o *Owner) Stats() Stats {
	return Stats{Calls: o.calls.Load(), Time: time.Duration(o.nanos.Load()), Panics: o.panics.Load()}
}

// Stats are an Owner's numbers since the server started.
type Stats struct {
	// Calls is about how many times the plugin's code was called, and Time about how long
	// it took: both estimated from a sample (SampleEvery), so measuring costs next to
	// nothing.
	Calls int64
	Time  time.Duration
	// Panics is how many panics of the plugin were recovered, exactly.
	Panics int64
}

// SampleEvery is how many events, packets and movements pass for each one that is measured.
const SampleEvery = 64

// Sampled reports whether this call is one that is measured.
func Sampled() bool {
	return rand.Uint32N(SampleEvery) == 0 //nolint:gosec // picks what to measure, nothing secret.
}

// Owners are a server's Owners, by name. Safe from any goroutine.
type Owners struct {
	log *slog.Logger

	mu      sync.Mutex
	byName  map[string]*Owner
	changed []*func()
	onPanic atomic.Pointer[func(o *Owner)]
}

// NewOwners returns empty Owners that log recovered panics to log, which may be nil.
func NewOwners(log *slog.Logger) *Owners {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Owners{log: log, byName: map[string]*Owner{}}
}

// Get is the Owner with a name, made enabled if there is none yet.
func (s *Owners) Get(name string) *Owner {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.byName[name]
	if !ok {
		o = &Owner{name: name, owners: s}
		o.on.Store(true)
		s.byName[name] = o
	}
	return o
}

// All are every Owner, sorted by name.
func (s *Owners) All() []*Owner {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Owner, 0, len(s.byName))
	for _, o := range s.byName {
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b *Owner) int { return cmp.Compare(a.name, b.name) })
	return out
}

// SetEnabled turns an Owner on or off, then tells whoever asked with OnChange.
func (s *Owners) SetEnabled(name string, on bool) {
	if s.Get(name).on.Swap(on) == on {
		return
	}
	s.mu.Lock()
	fns := slices.Clone(s.changed)
	s.mu.Unlock()
	for _, fn := range fns {
		(*fn)()
	}
}

// OnChange adds fn, called after an Owner is turned on or off. It may be called by more than
// one goroutine at once. What it returns takes fn away again.
func (s *Owners) OnChange(fn func()) (remove func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := &fn
	s.changed = append(s.changed, h)
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.changed = slices.DeleteFunc(s.changed, func(o *func()) bool { return o == h })
	}
}

// OnPanic sets what is told of every recovered panic, after it was logged and counted. It is
// called where the panic happened, maybe on a region's tick, so it must not wait.
func (s *Owners) OnPanic(fn func(o *Owner)) { s.onPanic.Store(&fn) }

func (s *Owners) panicked(o *Owner, what string, v any, stack []byte) {
	s.log.Error("Plugin panicked", "plugin", o.name, "in", what, "panic", v, "stack", string(stack))
	if fn := s.onPanic.Load(); fn != nil {
		(*fn)(o)
	}
}
