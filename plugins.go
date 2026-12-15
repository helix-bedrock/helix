package helix

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/task"
)

// The errors of turning plugins on and off.
var (
	// ErrNoPlugin is returned for a name no plugin has.
	ErrNoPlugin = errors.New("helix: no such plugin")
	// ErrPluginBusy is returned while the plugin, or one it depends on or that depends on
	// it, is being turned on or off.
	ErrPluginBusy = errors.New("helix: plugin is being enabled or disabled")
	// ErrPluginNeeds is returned for enabling a plugin while one it depends on is off.
	ErrPluginNeeds = errors.New("helix: a plugin it depends on is off")
)

// PluginState is whether a plugin is on.
type PluginState uint8

// The plugin states.
const (
	PluginOff PluginState = iota
	PluginStarting
	PluginOn
	PluginStopping
)

// String is the state in words.
func (s PluginState) String() string {
	return [...]string{"off", "starting", "on", "stopping"}[s&3]
}

// PluginStatus is what is known of a plugin now.
type PluginStatus struct {
	Info
	State PluginState
	// Stats are the plugin's calls, time and panics since the server started.
	plugin.Stats
}

// Plugins are the plugins of a server (Server.Plugins). Safe from any goroutine.
type Plugins struct {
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
}

// entry is one plugin. State is guarded by Plugins.mu.
type entry struct {
	plugin   AnyPlugin
	info     Info
	owner    *plugin.Owner
	needs    []*entry
	neededBy []*entry
	state    PluginState
	// panics are the last panics' times, one per panic the limit allows.
	panics []time.Time
	// stopped waits for the background tasks of the plugin, once it was turned off.
	stopped func()
}

// newPlugins checks conf's plugins and gives them the server.
func newPlugins(s *Server, owners *plugin.Owners) (*Plugins, error) {
	entries, err := orderPlugins(s.conf.Plugins, builtins()...)
	if err != nil {
		return nil, err
	}
	ps := &Plugins{log: s.log, owners: owners, entries: entries, scheduler: task.New(), started: make(chan struct{}), limit: s.conf.PluginPanics}
	owners.OnPanic(ps.panicked)
	for _, e := range entries {
		e.owner = owners.Get(e.info.Name)
		base := e.plugin.plugin()
		base.info, base.server, base.log = e.info, s, s.log.With("plugin", e.info.Name)
		base.owner = e.owner
		base.tasks = ps.scheduler.For(e.owner)
	}
	return ps, nil
}

// setup runs every plugin's Setup, each acting as itself.
func (ps *Plugins) setup(s *Setup) error {
	for _, e := range ps.entries {
		// Off until its Enable: nothing of it is called before.
		ps.owners.SetEnabled(e.info.Name, false)
		if err := e.call("Setup", func() error { return e.plugin.Setup(s.As(e.info.Name)) }); err != nil {
			return fmt.Errorf("helix: plugin %q: setup: %w", e.info.Name, err)
		}
	}
	return nil
}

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

// start enables every plugin. One that fails is logged and stays off, as do those that
// depend on it.
func (ps *Plugins) start() {
	ps.mu.Lock()
	ps.open, ps.since = true, time.Now()
	ps.mu.Unlock()
	for _, e := range ps.entries {
		if err := ps.enable(e); err != nil {
			ps.log.Error("Plugin not enabled", "plugin", e.info.Name, "err", err)
		}
	}
	ps.startOnce.Do(func() { close(ps.started) })
}

// stop disables every plugin for good, the last enabled first.
func (ps *Plugins) stop() {
	ps.mu.Lock()
	ps.open = false
	ps.mu.Unlock()
	for _, e := range slices.Backward(ps.entries) {
		if err := ps.disable(e); err != nil {
			ps.log.Error("Plugin not disabled", "plugin", e.info.Name, "err", err)
		}
		ps.waitTasks(e)
	}
}

// stopWait is how long the server waits, as it stops, for plugins' background tasks.
const stopWait = 5 * time.Second

// waitTasks waits for a stopped plugin's background tasks, so they end before the world closes.
func (ps *Plugins) waitTasks(e *entry) {
	ps.mu.Lock()
	stopped := e.stopped
	ps.mu.Unlock()
	if stopped == nil {
		return
	}
	done := make(chan struct{})
	go func() { defer close(done); stopped() }()
	select {
	case <-done:
	case <-time.After(stopWait):
		ps.log.Warn("Plugin has background tasks still running", "plugin", e.info.Name)
	}
}

// List is every plugin, in the order they were enabled at the start.
func (ps *Plugins) List() []PluginStatus {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	out := make([]PluginStatus, 0, len(ps.entries))
	for _, e := range ps.entries {
		out = append(out, e.status())
	}
	return out
}

func (e *entry) status() PluginStatus {
	info := e.info
	info.Dependencies = slices.Clone(info.Dependencies)
	return PluginStatus{Info: info, State: e.state, Stats: e.owner.Stats()}
}

// Status is a plugin's status, by name in any case.
func (ps *Plugins) Status(name string) (PluginStatus, bool) {
	e, ok := ps.find(name)
	if !ok {
		return PluginStatus{}, false
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return e.status(), true
}

// Find is a plugin by name in any case, so that another may use it:
//
//	economy, ok := p.Server().Plugins().Find("Economy")
//	e, ok := economy.(*economy.Plugin)
func (ps *Plugins) Find(name string) (AnyPlugin, bool) {
	e, ok := ps.find(name)
	if !ok {
		return nil, false
	}
	return e.plugin, true
}

func (ps *Plugins) find(name string) (*entry, bool) {
	// The list never changes once the server is made.
	i := slices.IndexFunc(ps.entries, func(e *entry) bool { return strings.EqualFold(e.info.Name, name) })
	if i < 0 {
		return nil, false
	}
	return ps.entries[i], true
}

// Enable turns a plugin on: what it registered works again, then its Enable runs. Setup does
// not run again. Enabling a plugin that is on does nothing.
func (ps *Plugins) Enable(name string) error {
	e, ok := ps.find(name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrNoPlugin, name)
	}
	return ps.enable(e)
}

// Disable turns a plugin off, after those that depend on it: its Disable runs, then its
// listeners, packet, movement and think handlers stop being called, its commands are gone and
// what they and its handlers replaced works again. Its blocks and items stay, so worlds with
// them keep loading. Disabling a plugin that is off does nothing.
func (ps *Plugins) Disable(name string) error {
	e, ok := ps.find(name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrNoPlugin, name)
	}
	return ps.disable(e)
}

// enable is Enable. The plugin's own code runs without the lock, so it may use Plugins.
func (ps *Plugins) enable(e *entry) error {
	switch err := ps.begin(e, PluginOff, PluginStarting); {
	case errors.Is(err, errDone):
		return nil
	case err != nil:
		return err
	}
	ps.owners.SetEnabled(e.info.Name, true)
	tasks := e.plugin.plugin().tasks
	tasks.Start()
	if err := e.call("Enable", e.plugin.Enable); err != nil {
		ps.owners.SetEnabled(e.info.Name, false)
		tasks.Stop()
		ps.end(e, PluginOff)
		return fmt.Errorf("helix: plugin %q: enable: %w", e.info.Name, err)
	}
	ps.end(e, PluginOn)
	ps.log.Info("Plugin enabled", "plugin", e.info.Name, "version", e.info.Version)
	return nil
}

func (ps *Plugins) disable(e *entry) error {
	for _, dep := range slices.Backward(e.neededBy) {
		if err := ps.disable(dep); err != nil {
			return err
		}
	}
	switch err := ps.begin(e, PluginOn, PluginStopping); {
	case errors.Is(err, errDone):
		return nil
	case err != nil:
		return err
	}
	// A panic in Disable is logged; the plugin is off either way.
	_ = e.call("Disable", func() error { e.plugin.Disable(); return nil })
	ps.owners.SetEnabled(e.info.Name, false)
	stopped := e.plugin.plugin().tasks.Stop()
	ps.mu.Lock()
	e.stopped = stopped
	ps.mu.Unlock()
	ps.end(e, PluginOff)
	ps.log.Info("Plugin disabled", "plugin", e.info.Name)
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
func (ps *Plugins) panicked(o *plugin.Owner) {
	if ps.limit.Count <= 0 {
		return
	}
	e, ok := ps.find(o.Name())
	if !ok || !ps.overLimit(e, time.Now()) {
		return
	}
	go func() {
		ps.log.Error("Plugin panicked too often; disabling it", "plugin", e.info.Name, "panics", ps.limit.Count)
		if err := ps.disable(e); err != nil {
			ps.log.Error("Plugin not disabled", "plugin", e.info.Name, "err", err)
		}
	}()
}

// overLimit adds a panic and reports whether it is one too many. The count starts again then.
func (ps *Plugins) overLimit(e *entry, now time.Time) bool {
	within := ps.limit.Within
	if within <= 0 {
		within = time.Minute
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if e.state != PluginOn {
		return false
	}
	e.panics = slices.DeleteFunc(e.panics, func(t time.Time) bool { return now.Sub(t) > within })
	e.panics = append(e.panics, now)
	if len(e.panics) < ps.limit.Count {
		return false
	}
	e.panics = e.panics[:0]
	return true
}

// begin starts a plugin's change from one state to another.
func (ps *Plugins) begin(e *entry, from, to PluginState) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	switch {
	case e.state == PluginStarting || e.state == PluginStopping:
		return fmt.Errorf("%w: %q", ErrPluginBusy, e.info.Name)
	case e.state != from:
		return errDone
	}
	if to == PluginStarting {
		if !ps.open {
			return errors.New("helix: plugins are only enabled while the server runs")
		}
		for _, dep := range e.needs {
			if dep.state != PluginOn {
				return fmt.Errorf("%w: %q needs %q", ErrPluginNeeds, e.info.Name, dep.info.Name)
			}
		}
	}
	if to == PluginStopping {
		for _, dep := range e.neededBy {
			if dep.state != PluginOff {
				return fmt.Errorf("%w: %q needs %q", ErrPluginBusy, dep.info.Name, e.info.Name)
			}
		}
	}
	e.state = to
	return nil
}

func (ps *Plugins) end(e *entry, state PluginState) {
	ps.mu.Lock()
	e.state = state
	ps.mu.Unlock()
}

// Plugins are the server's plugins.
func (s *Server) Plugins() *Plugins { return s.plugins }

// Started returns a channel that is closed once every plugin was enabled at the start of
// Run, whether or not each one came on. Whole-server tests wait on it before they act.
// Runs: anywhere.
func (ps *Plugins) Started() <-chan struct{} { return ps.started }
