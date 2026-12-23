package manager

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/task"
)

// The errors of turning plugins on and off.
var (
	// ErrNone is returned for a name no plugin has.
	ErrNone = errors.New("helix: no such plugin")
	// ErrBusy is returned while the plugin, or one it depends on or that depends on
	// it, is being turned on or off.
	ErrBusy = errors.New("helix: plugin is being enabled or disabled")
	// ErrNeeds is returned for enabling a plugin while one it depends on is off.
	ErrNeeds = errors.New("helix: a plugin it depends on is off")
)

// State is whether a plugin is on.
type State uint8

// The plugin states.
const (
	// Off is a plugin that is turned off.
	Off State = iota
	// Starting is one being turned on.
	Starting
	// On is one that is turned on.
	On
	// Stopping is one being turned off.
	Stopping
)

// String is the state in words.
func (s State) String() string {
	return [...]string{"off", "starting", "on", "stopping"}[s&3]
}

// Status is what is known of a plugin now.
type Status struct {
	Info
	State State
	// Stats are the plugin's calls, time and panics since the server started.
	plugin.Stats
}

// Manager has the plugins of a server. Safe from any goroutine, except where a method says
// otherwise.
type Manager struct {
	log       *slog.Logger
	owners    *plugin.Owners
	scheduler *task.Scheduler

	mu      sync.Mutex
	entries []*entry // each after those it depends on
	// open is true from the server's start to its stop: only then are plugins on.
	open bool
	// since is when the server started them.
	since time.Time
	// started is closed once every plugin was enabled at the start.
	started   chan struct{}
	startOnce sync.Once

	// limit is when a plugin that panics is turned off.
	limit PanicLimit
	// stopWait is Config.StopWait.
	stopWait time.Duration
}

// entry is one plugin. State is guarded by Manager.mu.
type entry struct {
	code     Code
	info     Info
	owner    *plugin.Owner
	tasks    *task.Tasks
	needs    []*entry
	neededBy []*entry
	state    State
	// panics are the last panics' times, one per panic the limit allows.
	panics []time.Time
	// stopped waits for the background tasks of the plugin, once it was turned off.
	stopped func()
}

// Config is what a Manager starts with.
type Config struct {
	// Log takes what plugins do and what goes wrong with them.
	Log *slog.Logger
	// Owners are the plugins as the engine knows them.
	Owners *plugin.Owners
	// Limit is how often a plugin may panic before it is turned off.
	Limit PanicLimit
	// StopWait is how long Stop waits for the background tasks of each plugin; 0 does not wait.
	StopWait time.Duration
	// Own are the engine's own plugins, which come first; Plugins are the server's. One of the
	// server's takes the place of an own one with the same name.
	Own, Plugins []Code
	// Check says what else is wrong with a plugin, nil for nothing. Its Info is right by then.
	Check func(Code) error
}

// New checks the plugins and orders them. The error names everything that is wrong.
func New(c Config) (*Manager, error) {
	entries, err := order(c.Plugins, c.Own, c.Check)
	if err != nil {
		return nil, err
	}
	m := &Manager{log: c.Log, owners: c.Owners, entries: entries, scheduler: task.New(), started: make(chan struct{}), limit: c.Limit, stopWait: c.StopWait}
	m.owners.OnPanic(m.panicked)
	for _, e := range entries {
		e.owner = m.owners.Get(e.info.Name)
		e.tasks = m.scheduler.For(e.owner)
	}
	return m, nil
}

// Each calls fn with every plugin in order, what the engine knows it as and its tasks: how the
// server gives a plugin what is its own.
func (m *Manager) Each(fn func(c Code, info Info, owner *plugin.Owner, tasks *task.Tasks)) {
	for _, e := range m.entries {
		fn(e.code, e.info, e.owner, e.tasks)
	}
}

// Setup runs setup for every plugin in order, once, before the server starts. The first error
// ends it.
func (m *Manager) Setup(setup func(c Code, name string) error) error {
	for _, e := range m.entries {
		// Off until its Enable: nothing of it is called before.
		m.owners.SetEnabled(e.info.Name, false)
		if err := e.call(plugin.WhatSetup, func() error { return setup(e.code, e.info.Name) }); err != nil {
			return fmt.Errorf("helix: plugin %q: setup: %w", e.info.Name, err)
		}
	}
	return nil
}

// Tick runs the plugins' tasks that are due. Runs: the server's global loop.
func (m *Manager) Tick() { m.scheduler.Tick() }

// call runs a plugin's own method, turning a panic into an error.
func (e *entry) call(what string, fn func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			e.owner.Panicked(what, v)
			err = fmt.Errorf("%s panicked: %v", what, v)
		}
	}()
	return fn()
}

// Start enables every plugin. One that fails is logged and stays off, as do those that
// depend on it.
func (m *Manager) Start() {
	m.mu.Lock()
	m.open, m.since = true, time.Now()
	m.mu.Unlock()
	for _, e := range m.entries {
		if err := m.enable(e); err != nil {
			m.log.Error("Plugin not enabled", "plugin", e.info.Name, "err", err)
		}
	}
	m.startOnce.Do(func() { close(m.started) })
}

// Stop disables every plugin for good, the last enabled first.
func (m *Manager) Stop() {
	m.mu.Lock()
	m.open = false
	m.mu.Unlock()
	for _, e := range slices.Backward(m.entries) {
		if err := m.disable(e); err != nil {
			m.log.Error("Plugin not disabled", "plugin", e.info.Name, "err", err)
		}
		m.waitTasks(e)
	}
}

// DefaultStopWait is the Config.StopWait servers use.
const DefaultStopWait = 5 * time.Second

// waitTasks waits for a stopped plugin's background tasks, so they end before the world closes.
func (m *Manager) waitTasks(e *entry) {
	m.mu.Lock()
	stopped := e.stopped
	m.mu.Unlock()
	if stopped == nil {
		return
	}
	done := make(chan struct{})
	go func() { defer close(done); stopped() }()
	select {
	case <-done:
	case <-time.After(m.stopWait):
		m.log.Warn("Plugin has background tasks still running", "plugin", e.info.Name)
	}
}

// List is every plugin, in the order they were enabled at the start.
func (m *Manager) List() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, e.status())
	}
	return out
}

func (e *entry) status() Status {
	info := e.info
	info.Dependencies = slices.Clone(info.Dependencies)
	return Status{Info: info, State: e.state, Stats: e.owner.Stats()}
}

// Status is a plugin's status, by name in any case.
func (m *Manager) Status(name string) (Status, bool) {
	e, ok := m.find(name)
	if !ok {
		return Status{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return e.status(), true
}

// Find is a plugin by name in any case.
func (m *Manager) Find(name string) (Code, bool) {
	e, ok := m.find(name)
	if !ok {
		return nil, false
	}
	return e.code, true
}

func (m *Manager) find(name string) (*entry, bool) {
	// The list never changes once the server is made.
	i := slices.IndexFunc(m.entries, func(e *entry) bool { return strings.EqualFold(e.info.Name, name) })
	if i < 0 {
		return nil, false
	}
	return m.entries[i], true
}

// Enable turns a plugin on: what it registered works again, then its Enable runs. Setup does
// not run again. Enabling a plugin that is on does nothing.
func (m *Manager) Enable(name string) error {
	e, ok := m.find(name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrNone, name)
	}
	return m.enable(e)
}

// Disable turns a plugin off, after those that depend on it: its Disable runs, then its
// listeners, packet, movement and think handlers stop being called, its commands are gone and
// what they and its handlers replaced works again. Its blocks and items stay, so worlds with
// them keep loading. Disabling a plugin that is off does nothing.
func (m *Manager) Disable(name string) error {
	e, ok := m.find(name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrNone, name)
	}
	return m.disable(e)
}

// enable is Enable. The plugin's own code runs without the lock, so it may use the Manager.
func (m *Manager) enable(e *entry) error {
	switch err := m.begin(e, Off, Starting); {
	case errors.Is(err, errDone):
		return nil
	case err != nil:
		return err
	}
	m.owners.SetEnabled(e.info.Name, true)
	e.tasks.Start()
	if err := e.call(plugin.WhatEnable, e.code.Enable); err != nil {
		m.owners.SetEnabled(e.info.Name, false)
		e.tasks.Stop()
		m.end(e, Off)
		return fmt.Errorf("helix: plugin %q: enable: %w", e.info.Name, err)
	}
	m.end(e, On)
	m.log.Info("Plugin enabled", "plugin", e.info.Name, "version", e.info.Version)
	return nil
}

func (m *Manager) disable(e *entry) error {
	for _, dep := range slices.Backward(e.neededBy) {
		if err := m.disable(dep); err != nil {
			return err
		}
	}
	switch err := m.begin(e, On, Stopping); {
	case errors.Is(err, errDone):
		return nil
	case err != nil:
		return err
	}
	// A panic in Disable is logged; the plugin is off either way.
	_ = e.call(plugin.WhatDisable, func() error { e.code.Disable(); return nil })
	m.owners.SetEnabled(e.info.Name, false)
	stopped := e.tasks.Stop()
	m.mu.Lock()
	e.stopped = stopped
	m.mu.Unlock()
	m.end(e, Off)
	m.log.Info("Plugin disabled", "plugin", e.info.Name)
	return nil
}

// errDone says a plugin already is what it was to become.
var errDone = errors.New("helix: nothing to do")

// PanicLimit is how often a plugin may panic before it is turned off. The zero value never
// turns one off: each panic is recovered and logged, and the plugin goes on.
type PanicLimit struct {
	// Count is how many panics Within that time turn the plugin off. 0 means never.
	Count int
	// Within is the time they must come in. 0 means a minute.
	Within time.Duration
}

// panicked counts a plugin's panic and turns it off when there were too many. Runs: where the
// panic happened, so the turning off has its own goroutine.
func (m *Manager) panicked(o *plugin.Owner) {
	if m.limit.Count <= 0 {
		return
	}
	e, ok := m.find(o.Name())
	if !ok || !m.overLimit(e, time.Now()) {
		return
	}
	go func() {
		m.log.Error("Plugin panicked too often; disabling it", "plugin", e.info.Name, "panics", m.limit.Count)
		if err := m.disable(e); err != nil {
			m.log.Error("Plugin not disabled", "plugin", e.info.Name, "err", err)
		}
	}()
}

// overLimit adds a panic and reports whether it is one too many. The count starts again then.
func (m *Manager) overLimit(e *entry, now time.Time) bool {
	within := m.limit.Within
	if within <= 0 {
		within = time.Minute
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.state != On {
		return false
	}
	e.panics = slices.DeleteFunc(e.panics, func(t time.Time) bool { return now.Sub(t) > within })
	e.panics = append(e.panics, now)
	if len(e.panics) < m.limit.Count {
		return false
	}
	e.panics = e.panics[:0]
	return true
}

// begin starts a plugin's change from one state to another.
func (m *Manager) begin(e *entry, from, to State) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case e.state == Starting || e.state == Stopping:
		return fmt.Errorf("%w: %q", ErrBusy, e.info.Name)
	case e.state != from:
		return errDone
	}
	if to == Starting {
		if !m.open {
			return errors.New("helix: plugins are only enabled while the server runs")
		}
		for _, dep := range e.needs {
			if dep.state != On {
				return fmt.Errorf("%w: %q needs %q", ErrNeeds, e.info.Name, dep.info.Name)
			}
		}
	}
	if to == Stopping {
		for _, dep := range e.neededBy {
			if dep.state != Off {
				return fmt.Errorf("%w: %q needs %q", ErrBusy, dep.info.Name, e.info.Name)
			}
		}
	}
	e.state = to
	return nil
}

func (m *Manager) end(e *entry, state State) {
	m.mu.Lock()
	e.state = state
	m.mu.Unlock()
}

// Started returns a channel that is closed once every plugin was enabled at the start of
// Run, whether or not each one came on. Whole-server tests wait on it before they act.
// Runs: anywhere.
func (m *Manager) Started() <-chan struct{} { return m.started }

// Names are the plugins' names, in the order they were enabled at the start.
func (m *Manager) Names() []string {
	out := make([]string, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, e.info.Name)
	}
	return out
}

// Uptime is how long ago the plugins were started.
func (m *Manager) Uptime() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.since.IsZero() {
		return 0
	}
	return time.Since(m.since)
}

// enginePackage is the engine's module: a plugin inside it is told from the engine by its type.
const enginePackage = "github.com/helix-bedrock/helix"

// Allocs is what each plugin's code allocated since the server started, by plugin name. It is
// estimated from Go's heap profile, which is always on, so asking is the only cost. Plugins
// that share a package are told apart by their struct's methods, so what other functions of
// that package allocate is nobody's.
func (m *Manager) Allocs() map[string]plugin.Allocs {
	sources := make([]plugin.Source, len(m.entries))
	packages := map[string]int{}
	for i, e := range m.entries {
		sources[i] = sourceOf(e.code)
		packages[sources[i].Package]++
	}
	for i, s := range sources {
		if packages[s.Package] > 1 || s.Package == enginePackage || strings.HasPrefix(s.Package, enginePackage+"/") {
			sources[i].Package = ""
		}
	}
	out := make(map[string]plugin.Allocs, len(sources))
	for i, a := range plugin.MeasureAllocs(sources) {
		out[m.entries[i].info.Name] = a
	}
	return out
}

// sourceOf is where a plugin's code is, with names as Go's profiles have them.
func sourceOf(pl Code) plugin.Source {
	t := reflect.TypeOf(pl)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	path := t.PkgPath()
	// Profiles write the dots of a path's last part as %2e.
	dir, last := "", path
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		dir, last = path[:i+1], path[i+1:]
	}
	path = dir + strings.ReplaceAll(last, ".", "%2e")
	if t.Name() == "" {
		return plugin.Source{Package: path}
	}
	return plugin.Source{Package: path, Type: path + ".(*" + t.Name() + ")"}
}
