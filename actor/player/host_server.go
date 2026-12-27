package player

import (
	"sync/atomic"

	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/ops"
)

// maxConnections is the most players BDS lets /setmaxplayers allow.
const maxConnections = 40

// Server is what a Host has of the whole server instead of its own world: who is online anywhere, and
// the settings and lists that change while it runs. State of one world never goes in here.
type Server struct {
	counters
	// roll is who is on the server, in every world.
	roll roll
	// maxPlayers is how many players may be online at once; maxPlayersCap is the most
	// SetMaxPlayers allows.
	maxPlayers    atomic.Int32
	maxPlayersCap int
	// onMaxPlayers and stop are HostConfig's OnMaxPlayers and Stop.
	onMaxPlayers func()
	stop         func()
	// operators is HostConfig.Operators: the operator list; nil for none.
	operators *ops.List
	// allowlist and reloadPacketLimits are HostConfig's; nil for none.
	allowlist          *allowlist.List
	reloadPacketLimits func() error
	// defaultLevel is the permission level of players joining for the first time.
	defaultLevel atomic.Uint32
	// onPanic and onPlayerPanic are HostConfig's; nil for none.
	onPanic       func(v any, stack []byte)
	onPlayerPanic func(p *Player, v any, stack []byte) bool
	// trace is the packet types logged whole (HostConfig.TracePackets).
	trace packetTrace
	// viewDistance is the largest view radius in chunks a player gets.
	viewDistance int32
}

// counters number what a client or an item knows by a number of its own. There is one of each for the whole server,
// so that nothing in one world has the number of something in another.
type counters struct {
	// runtimeIDs numbers players' entities; stackIDs numbers item stacks
	// for the network, as BDS does with one counter for the whole server.
	runtimeIDs atomic.Uint64
	stackIDs   atomic.Int32
	// storageIDs numbers storage items (bundles) for the network, BDS's dynamic
	// container IDs: one counter for the level, the first being 0.
	storageIDs atomic.Int32
	// tradeIDs numbers trade offers for the network (container_trade.go).
	tradeIDs atomic.Int32
	// enchantIDs numbers enchanting tables' options.
	enchantIDs atomic.Uint32
	// soundHandles numbers the sounds that are stopped later.
	soundHandles atomic.Uint64
	// lodestoneIDs numbers the tracking records lodestone compasses keep (item_lodestone.go).
	lodestoneIDs trackCounter
	// sharedRaw caches the encoding of the packets every joiner gets alike.
	sharedRaw sharedRaw
}

// newServer returns the server's part of conf.
func newServer(conf HostConfig) *Server {
	s := &Server{
		maxPlayersCap: max(conf.MaxPlayers, maxConnections), onMaxPlayers: conf.OnMaxPlayers, stop: conf.Stop,
		operators: conf.Operators, allowlist: conf.Allowlist, reloadPacketLimits: conf.ReloadPacketLimits,
		onPanic: conf.OnPanic, onPlayerPanic: conf.OnPlayerPanic, trace: newPacketTrace(conf.TracePackets), viewDistance: conf.ViewDistance,
	}
	s.maxPlayers.Store(int32(conf.MaxPlayers)) //nolint:gosec // a player count
	s.defaultLevel.Store(uint32(PermissionMember))
	if conf.DefaultPermission != nil {
		s.defaultLevel.Store(uint32(*conf.DefaultPermission))
	}
	return s
}

// putOn makes h a world of s, and returns it.
func (h *Host) putOn(s *Server) *Host {
	h.server, h.counters = s, &s.counters
	return h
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
func (h *Host) MaxPlayers() int { return int(h.server.maxPlayers.Load()) }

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
