package helix

import (
	"errors"
	"log/slog"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/server/chat"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/plugin/manager"
	"github.com/helix-bedrock/helix/server/task"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Info says who a plugin is.
type Info = manager.Info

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

// The errors of turning plugins on and off.
var (
	// ErrNoPlugin is returned for a name no plugin has.
	ErrNoPlugin = manager.ErrNone
	// ErrPluginBusy is returned while the plugin, or one it depends on or that depends on
	// it, is being turned on or off.
	ErrPluginBusy = manager.ErrBusy
	// ErrPluginNeeds is returned for enabling a plugin while one it depends on is off.
	ErrPluginNeeds = manager.ErrNeeds
)

// PluginState is whether a plugin is on.
type PluginState = manager.State

// The plugin states.
const (
	// PluginOff is a plugin that is turned off.
	PluginOff = manager.Off
	// PluginStarting is one being turned on.
	PluginStarting = manager.Starting
	// PluginOn is one that is turned on.
	PluginOn = manager.On
	// PluginStopping is one being turned off.
	PluginStopping = manager.Stopping
)

// PluginStatus is what is known of a plugin now.
type PluginStatus = manager.Status

// PanicLimit is how often a plugin may panic before it is turned off. The zero value never
// turns one off: each panic is recovered and logged, and the plugin goes on.
type PanicLimit = manager.PanicLimit

// Plugins are the plugins of a server (Server.Plugins). Safe from any goroutine.
type Plugins struct {
	// m does the work. Only the server may start, stop and tick it.
	m *manager.Manager
}

// newPlugins checks conf's plugins and gives them the server.
func newPlugins(s *Server, owners *plugin.Owners) (*Plugins, error) {
	m, err := manager.New(manager.Config{
		Log: s.log, Owners: owners, Limit: s.conf.PluginPanics, StopWait: s.conf.PluginStopWait,
		Own: codes(builtins()), Plugins: codes(s.conf.Plugins), Check: checkEmbedded,
	})
	if err != nil {
		return nil, err
	}
	m.Each(func(c manager.Code, info Info, owner *plugin.Owner, tasks *task.Tasks) {
		pl, ok := c.(AnyPlugin)
		if !ok {
			return
		}
		base := pl.plugin()
		base.info, base.server, base.log = info, s, s.log.With("plugin", info.Name)
		base.owner, base.tasks = owner, tasks
	})
	return &Plugins{m: m}, nil
}

// codes is a list of plugins as the manager takes them.
func codes(in []AnyPlugin) []manager.Code {
	out := make([]manager.Code, len(in))
	for i, pl := range in {
		out[i] = pl
	}
	return out
}

// checkEmbedded refuses a plugin whose embedded *Plugin was never set.
func checkEmbedded(c manager.Code) error {
	if pl, ok := c.(AnyPlugin); !ok || pl.plugin() == nil {
		return errors.New("the embedded Plugin is nil")
	}
	return nil
}

// setup runs every plugin's Setup, each acting as itself.
func (ps *Plugins) setup(s *Setup) error {
	return ps.m.Setup(func(c manager.Code, name string) error {
		pl, ok := c.(AnyPlugin)
		if !ok {
			return nil
		}
		return pl.Setup(s.As(name))
	})
}

// List is every plugin, in the order they were enabled at the start.
func (ps *Plugins) List() []PluginStatus { return ps.m.List() }

// Status is a plugin's status, by name in any case.
func (ps *Plugins) Status(name string) (PluginStatus, bool) { return ps.m.Status(name) }

// Find is a plugin by name in any case, so that another may use it:
//
//	economy, ok := p.Server().Plugins().Find("Economy")
//	e, ok := economy.(*economy.Plugin)
func (ps *Plugins) Find(name string) (AnyPlugin, bool) {
	c, _ := ps.m.Find(name)
	pl, ok := c.(AnyPlugin)
	return pl, ok
}

// Enable turns a plugin on: what it registered works again, then its Enable runs. Setup does
// not run again. Enabling a plugin that is on does nothing.
func (ps *Plugins) Enable(name string) error { return ps.m.Enable(name) }

// Disable turns a plugin off, after those that depend on it: its Disable runs, then its
// listeners, packet, movement and think handlers stop being called, its commands are gone and
// what they and its handlers replaced works again. Its blocks and items stay, so worlds with
// them keep loading. Disabling a plugin that is off does nothing.
func (ps *Plugins) Disable(name string) error { return ps.m.Disable(name) }

// Allocs is what each plugin's code allocated since the server started, by plugin name. It is
// estimated from Go's heap profile, which is always on, so asking is the only cost. Plugins
// that share a package are told apart by their struct's methods, so what other functions of
// that package allocate is nobody's.
func (ps *Plugins) Allocs() map[string]plugin.Allocs { return ps.m.Allocs() }

// Started returns a channel that is closed once every plugin was enabled at the start of
// Run, whether or not each one came on. Whole-server tests wait on it before they act.
// Runs: anywhere.
func (ps *Plugins) Started() <-chan struct{} { return ps.m.Started() }

// Plugins are the server's plugins.
func (s *Server) Plugins() *Plugins { return s.plugins }

// builtin is one of Helix's own plugins: a feature built only on the public API, as any
// plugin is, that every server has. It shows in /plugins and is turned off and on like any
// other, and a plugin of the server's with the same name takes its place.
type builtin struct {
	Plugin
	info  Info
	setup func(s *Setup, p *Plugin) error
}

func (b *builtin) Info() Info { return b.info }

func (b *builtin) Setup(s *Setup) error { return b.setup(s, &b.Plugin) }

// builtins are Helix's own plugins, made new for each server.
func builtins() []AnyPlugin {
	return []AnyPlugin{
		&builtin{
			info: Info{Name: "chat", Description: "Players' chat messages, through the chat.Chat event."},
			setup: func(s *Setup, p *Plugin) error {
				return chat.Register(s.Player, func(fn func()) { p.Tasks().Run(fn) })
			},
		},
	}
}
