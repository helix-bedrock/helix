package helix

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/task"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Info says who a plugin is.
type Info struct {
	// Name is the plugin's name, unique on the server: one word of letters, digits, _, - and .,
	// as it is typed in commands. Required.
	Name string
	// Description says in a sentence what the plugin does. Required.
	Description string
	// Version is shown in the log and the plugin list.
	Version string
	// Dependencies are the names of plugins this one needs. They are set up and enabled
	// first; without one of them the server does not start, and says which is missing.
	Dependencies []string
}

// AnyPlugin is a plugin: a struct that embeds [Plugin] and has an Info method. The other
// methods come with Plugin and do nothing, so a plugin writes only the ones it needs. Plugins
// are given to the server in Config.Plugins.
type AnyPlugin interface {
	// Info says who the plugin is. It is called once, before anything else.
	Info() Info
	// Setup registers what the plugin adds: listeners, handlers, commands, blocks, items and
	// the rest. It runs once, while the server is made and before anything is frozen. An
	// error stops the server from starting.
	Setup(s *Setup) error
	// Enable runs each time the plugin was turned on: when the server starts, with the world
	// open and no player on yet, and when it is enabled again later. An error leaves the
	// plugin off.
	Enable() error
	// Disable runs each time the plugin is about to be turned off, also when the server
	// stops, with the world still open. It does not run if Enable failed.
	Disable()

	plugin() *Plugin
}

// Plugin is embedded in every plugin's struct (AnyPlugin). Its methods may be used from any
// goroutine once Setup was called.
type Plugin struct {
	info   Info
	server *Server
	log    *slog.Logger
	tasks  *task.Tasks
	owner  *plugin.Owner
}

// Setup registers nothing.
func (*Plugin) Setup(*Setup) error { return nil }

// Enable does nothing.
func (*Plugin) Enable() error { return nil }

// Disable does nothing.
func (*Plugin) Disable() {}

// Server is the server the plugin is on.
func (p *Plugin) Server() *Server { return p.server }

// Owner is the plugin as the engine knows it. Whatever it gives to a change made while the
// server runs (an item's view, an edited enchantment) is undone when the plugin is disabled.
func (p *Plugin) Owner() *plugin.Owner { return p.owner }

// Log is the server's log, with the plugin's name on each line.
func (p *Plugin) Log() *slog.Logger { return p.log }

// Tasks runs the plugin's work later or again and again: on the server's tick, or with
// Async in the background. ForPlayer and ForRegion run it where a player or a place is. Every
// task ends when the plugin is turned off, so a plugin adds them in Enable or later.
func (p *Plugin) Tasks() *task.Tasks { return p.tasks }

// ForPlayer are tasks that run on a player's region tick, where fn may read and change
// everything about the player. They end when the player leaves.
//
//	s.ForPlayer(p).After(5*time.Second, func(p *player.Player) { ... })
func (p *Plugin) ForPlayer(pl *player.Player) task.On[*player.Player] {
	gone := func() bool { return pl == nil || pl.Left() }
	return task.To(p.tasks, func(call func(*player.Player)) task.Sent {
		if !pl.Run(call) {
			return task.Full
		}
		return task.Accepted
	}).Until(gone)
}

// ForRegion are tasks that run on the tick of the region with a block position, where fn may
// read and change the world around it. The chunk is loaded if it is not.
func (p *Plugin) ForRegion(d *world.Dimension, pos cube.Pos) task.On[*world.Region] {
	const chunkBits = 4
	at := mcdb.ChunkPos{int32(pos[0] >> chunkBits), int32(pos[2] >> chunkBits)} //nolint:gosec // block positions are 32 bits
	return task.To(p.tasks, func(call func(*world.Region)) task.Sent {
		if d == nil {
			return task.Gone
		}
		d.RunAt(at, call)
		return task.Accepted
	})
}

// Name is the plugin's name.
func (p *Plugin) Name() string { return p.info.Name }

func (p *Plugin) plugin() *Plugin { return p }

// check says what is wrong with a plugin's Info.
func (i Info) check() error {
	switch {
	case i.Name == "":
		return errors.New("no Name")
	case strings.EqualFold(i.Name, "minecraft") || strings.EqualFold(i.Name, "server"):
		return errors.New("the name is the engine's own")
	case strings.ContainsFunc(i.Name, notInName):
		return errors.New("the name has characters other than letters, digits, dots, - and _")
	case i.Description == "":
		return errors.New("no Description")
	}
	return nil
}

// notInName reports a character a plugin's name may not have.
func notInName(r rune) bool {
	return !strings.ContainsRune("_-.", r) && (r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r))
}

// orderPlugins checks the plugins and puts each after those it depends on, otherwise in the
// order given, Helix's own (own) first. The error names everything that is wrong.
func orderPlugins(in []AnyPlugin, own ...AnyPlugin) ([]*entry, error) {
	entries := make([]*entry, 0, len(own)+len(in))
	byName := make(map[string]*entry, len(own)+len(in))
	var errs []error
	for i, pl := range in {
		e, err := newEntry(pl)
		if err != nil {
			errs = append(errs, fmt.Errorf("helix: plugin %d: %w", i, err))
			continue
		}
		key := strings.ToLower(e.info.Name)
		if _, ok := byName[key]; ok {
			errs = append(errs, fmt.Errorf("helix: two plugins are named %q", e.info.Name))
			continue
		}
		byName[key] = e
		entries = append(entries, e)
	}
	// Helix's own plugins come first, unless one of the server's has the same name and takes
	// its place.
	var first []*entry
	for _, pl := range own {
		e, err := newEntry(pl)
		if err != nil {
			errs = append(errs, fmt.Errorf("helix: own plugin: %w", err))
			continue
		}
		key := strings.ToLower(e.info.Name)
		if _, taken := byName[key]; taken {
			continue
		}
		byName[key] = e
		first = append(first, e)
	}
	entries = append(first, entries...)
	o := pluginOrder{byName: byName, state: map[*entry]visit{}}
	for _, e := range entries {
		o.visit(e)
	}
	if err := errors.Join(append(errs, o.errs...)...); err != nil {
		return nil, err
	}
	return o.out, nil
}

// newEntry reads a plugin's Info. A nil pointer's Info may panic.
func newEntry(pl AnyPlugin) (e *entry, err error) {
	if pl == nil {
		return nil, errors.New("is nil")
	}
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%T: Info panicked: %v", pl, v)
		}
	}()
	info := pl.Info()
	if err := info.check(); err != nil {
		return nil, fmt.Errorf("%T %q: %w", pl, info.Name, err)
	}
	if pl.plugin() == nil {
		return nil, fmt.Errorf("%T: the embedded Plugin is nil", pl)
	}
	return &entry{plugin: pl, info: info}, nil
}

// visit is how far pluginOrder is with a plugin.
type visit uint8

const (
	unseen visit = iota
	visiting
	ordered
)

// pluginOrder puts plugins after their dependencies.
type pluginOrder struct {
	byName map[string]*entry
	state  map[*entry]visit
	out    []*entry
	errs   []error
}

func (o *pluginOrder) visit(e *entry) {
	switch o.state[e] {
	case visiting:
		o.errs = append(o.errs, fmt.Errorf("helix: plugin %q depends on itself through its dependencies", e.info.Name))
		return
	case ordered:
		return
	}
	o.state[e] = visiting
	for _, name := range e.info.Dependencies {
		dep, ok := o.byName[strings.ToLower(name)]
		if !ok {
			o.errs = append(o.errs, fmt.Errorf("helix: plugin %q needs plugin %q, which is not there", e.info.Name, name))
			continue
		}
		e.needs = append(e.needs, dep)
		dep.neededBy = append(dep.neededBy, e)
		o.visit(dep)
	}
	o.state[e] = ordered
	o.out = append(o.out, e)
}
