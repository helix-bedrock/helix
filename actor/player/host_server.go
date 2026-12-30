package player

import (
	"slices"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/banlist"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/protocol/packet"
)

// maxConnections is the most players BDS lets /setmaxplayers allow.
const maxConnections = 40

// Server is what a Host has of the whole server instead of its own world: who is online anywhere, and
// the settings and lists that change while it runs. State of one world never goes in here.
type Server struct {
	counters
	// roll is who is on the server, in every world.
	roll roll
	// worlds are the open worlds, the first one opened first. A copy made after every change; roll.mu orders the changes.
	worlds atomic.Pointer[[]*Host]
	// maxPlayers is how many players may be online at once; maxPlayersCap is the most
	// SetMaxPlayers allows.
	maxPlayers    atomic.Int32
	maxPlayersCap int
	// onMaxPlayers and stop are ServerConfig's OnMaxPlayers and Stop.
	onMaxPlayers func()
	stop         func()
	// operators is ServerConfig.Operators: the operator list; nil for none.
	operators *ops.List
	// allowlist and reloadPacketLimits are ServerConfig's; nil for none.
	allowlist          *allowlist.List
	bans               *banlist.Lists
	reloadPacketLimits func() error
	// defaultLevel is the permission level of players joining for the first time.
	defaultLevel atomic.Uint32
	// onPanic and onPlayerPanic are ServerConfig's; nil for none.
	onPanic       func(v any, stack []byte)
	onPlayerPanic func(p *Player, v any, stack []byte) bool
	// trace is the packet types logged whole (ServerConfig.TracePackets).
	trace packetTrace
	// shared are the tables of blocks and items, for one registry; tablesMu guards it.
	shared   *hostTables
	tablesMu sync.Mutex
	// commandLists fills the commands' lists of names, once for all worlds.
	commandLists sync.Once
	// viewDistance is the largest view radius in chunks a player gets.
	viewDistance int32
}

// counters number what a client or an item knows by a number of its own. There is one of each for the whole server,
// so that nothing in one world has the number of something in another.
type counters struct {
	// runtimeIDs numbers players' entities; stackIDs numbers item stacks
	// for the network, as BDS does with one counter for the whole server.
	runtimeIDs atomic.Uint64
	stackIDs   item.NetIDs
	// storageIDs numbers storage items (bundles) for the network, BDS's dynamic
	// container IDs: one counter for the level, the first being 0.
	storageIDs atomic.Int32
	// tradeIDs numbers trade offers for the network (container_trade.go).
	tradeIDs item.NetIDs
	// enchantIDs numbers enchanting tables' options.
	enchantIDs atomic.Uint32
	// soundHandles numbers the sounds that are stopped later.
	soundHandles atomic.Uint64
	// lodestoneIDs numbers the tracking records lodestone compasses keep (item_lodestone.go).
	lodestoneIDs trackCounter
	// sharedRaw caches the encoding of the packets every joiner gets alike.
	sharedRaw sharedRaw
}

// ServerConfig says how a Server is made.
type ServerConfig struct {
	// ViewDistance is the largest view radius in chunks a player gets.
	ViewDistance int32
	// MaxPlayers is how many players may be online at once. SetMaxPlayers changes it.
	MaxPlayers int
	// OnMaxPlayers runs after each change of the player limit, for the server list. Nil: none.
	OnMaxPlayers func()
	// Stop asks the server to shut down as it does normally, without waiting for it. Nil: it
	// cannot be stopped from here.
	Stop func()
	// OnPanic is told of a panic in a player's or a world's global goroutine, recovered so the
	// server can tell everyone and stop. Nil only logs it.
	OnPanic func(v any, stack []byte)
	// OnPlayerPanic, if not nil, is told of a panic in one player's own work; true stops the server
	// as OnPanic does, instead of only disconnecting the player.
	OnPlayerPanic func(p *Player, v any, stack []byte) (stop bool)
	// TracePackets names packet types logged whole, both ways, at info level, such as
	// "Interact" (actor/player/debug_mob.go). Empty logs none.
	TracePackets []string
	// Operators is the operator list (permissions.json), which gives each joining
	// player its permission level; online players get a new level when it changes. Nil leaves
	// players at the level they were saved with.
	Operators *ops.List
	// Allowlist is for /allowlist and who may join a full server. Nil: none.
	Allowlist *allowlist.List
	// Bans are the ban lists, for /ban and the rest. Nil: none.
	Bans *banlist.Lists
	// ReloadPacketLimits reads the packet limits' file again. Nil: there is none.
	ReloadPacketLimits func() error
	// DefaultPermission is the permission level of players joining for the first time: visitor,
	// member or operator. Nil means member.
	DefaultPermission *ops.Level
}

// NewServer returns a Server without a world; NewHost adds one, and Host.Close takes it away.
func NewServer(conf ServerConfig) *Server {
	s := &Server{
		maxPlayersCap: max(conf.MaxPlayers, maxConnections), onMaxPlayers: conf.OnMaxPlayers, stop: conf.Stop,
		operators: conf.Operators, allowlist: conf.Allowlist, bans: conf.Bans, reloadPacketLimits: conf.ReloadPacketLimits,
		onPanic: conf.OnPanic, onPlayerPanic: conf.OnPlayerPanic, trace: newPacketTrace(conf.TracePackets), viewDistance: conf.ViewDistance,
	}
	s.maxPlayers.Store(int32(conf.MaxPlayers)) //nolint:gosec // a player count
	s.defaultLevel.Store(uint32(PermissionMember))
	if conf.DefaultPermission != nil {
		s.defaultLevel.Store(uint32(*conf.DefaultPermission))
	}
	if s.operators != nil {
		s.operators.OnChange(s.operatorsChanged)
	}
	return s
}

// putOn makes h a world of s, and returns it.
func (h *Host) putOn(s *Server) *Host {
	h.server, h.counters = s, &s.counters
	return h
}

// Worlds returns the open worlds, the first one opened first. Runs: anywhere.
func (s *Server) Worlds() []*Host {
	if l := s.worlds.Load(); l != nil {
		return *l
	}
	return nil
}

// open adds h to the open worlds.
func (s *Server) open(h *Host) {
	s.roll.mu.Lock()
	defer s.roll.mu.Unlock()
	list := append(slices.Clone(s.Worlds()), h)
	s.worlds.Store(&list)
}

// Broadcast sends a packet to every player online in every world; Host.Broadcast is for one world. Runs: anywhere.
func (s *Server) Broadcast(pk packet.Packet) {
	for _, h := range s.Worlds() {
		h.Broadcast(pk)
	}
}

// SendRecipes is Host.SendRecipes for every world. Runs: anywhere.
func (s *Server) SendRecipes() {
	for _, h := range s.Worlds() {
		h.SendRecipes()
	}
}

// StopServer shuts the server down as it does normally: everyone is disconnected and the world
// saved. It does not wait for that; false when the server cannot be stopped from here. Runs:
// anywhere.
func (h *Host) StopServer() bool {
	if h.server.stop == nil {
		return false
	}
	h.server.stop()
	return true
}

// MaxPlayers is how many players may be online at once. Runs: anywhere.
func (s *Server) MaxPlayers() int { return int(s.maxPlayers.Load()) }

// MaxPlayers is Server.MaxPlayers. Runs: anywhere.
func (h *Host) MaxPlayers() int { return h.server.MaxPlayers() }

// SetMaxPlayers changes how many players may be online at once until the server stops, as BDS's
// /setmaxplayers: never below the players online now, never above BDS's 40 (or the server's own
// setting when that is higher). It returns the number set, and which bound changed it: -1 the
// players online, 1 the most allowed, 0 neither. Runs: anywhere.
func (h *Host) SetMaxPlayers(n int) (set, bound int) {
	set, bound = h.server.setMaxPlayers(n)
	if h.server.onMaxPlayers != nil {
		h.server.onMaxPlayers()
	}
	return set, bound
}

// Operators is the server's operator list (permissions.json), nil when the Host was made
// without one. Runs: anywhere.
func (h *Host) Operators() *ops.List { return h.server.operators }

// Bans are the server's ban lists, nil when the Host was made without them. Runs: anywhere.
func (h *Host) Bans() *banlist.Lists { return h.server.bans }

// Allowlist is the server's allowlist, nil when the Host was made without one. Runs: anywhere.
func (h *Host) Allowlist() *allowlist.List { return h.server.allowlist }

// ReloadPacketLimits reads the file of the packet limits again; on an error the last good ones
// stay. Runs: anywhere.
func (h *Host) ReloadPacketLimits() error {
	if h.server.reloadPacketLimits == nil {
		return nil
	}
	return h.server.reloadPacketLimits()
}

// DefaultPermission is the permission level of players joining for the first time:
// PermissionVisitor, PermissionMember or PermissionOperator. Runs: anywhere.
func (h *Host) DefaultPermission() uint8 { return uint8(h.server.defaultLevel.Load()) } //nolint:gosec // a permission level

// SetDefaultPermission sets the permission level of players joining for the first time until
// the server stops; the server's settings decide it again at the next start. False says it is not
// PermissionVisitor, PermissionMember or PermissionOperator. Players who joined before keep
// their level. Runs: anywhere.
func (h *Host) SetDefaultPermission(level uint8) bool {
	if level > PermissionOperator {
		return false
	}
	h.server.defaultLevel.Store(uint32(level))
	return true
}
