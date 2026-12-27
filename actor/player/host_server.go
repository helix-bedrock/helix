package player

import (
	"sync/atomic"

	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/ops"
)

// maxConnections is the most players BDS lets /setmaxplayers allow.
const maxConnections = 40

// server is what a Host has of the whole server instead of its own world: its settings and lists
// that change while it runs. State of one world never goes in here.
type server struct {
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
}

// newServer returns the server's part of conf.
func newServer(conf HostConfig) *server {
	s := &server{
		maxPlayersCap: max(conf.MaxPlayers, maxConnections), onMaxPlayers: conf.OnMaxPlayers, stop: conf.Stop,
		operators: conf.Operators, allowlist: conf.Allowlist, reloadPacketLimits: conf.ReloadPacketLimits,
	}
	s.maxPlayers.Store(int32(conf.MaxPlayers)) //nolint:gosec // a player count
	s.defaultLevel.Store(uint32(PermissionMember))
	if conf.DefaultPermission != nil {
		s.defaultLevel.Store(uint32(*conf.DefaultPermission))
	}
	return s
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
	online := len(h.Online())
	switch {
	case n < online || n < 0:
		n, bound = online, -1
	case n > h.server.maxPlayersCap:
		n, bound = h.server.maxPlayersCap, 1
	}
	h.server.maxPlayers.Store(int32(n)) //nolint:gosec // at most maxPlayersCap
	if h.server.onMaxPlayers != nil {
		h.server.onMaxPlayers()
	}
	return n, bound
}

// Operators is the server's operator list (permissions.json), nil when the Host was made
// without one. Runs: anywhere.
func (h *Host) Operators() *ops.List { return h.server.operators }

// Allowlist is the server's allowlist, nil when the Host was made without one. Runs: anywhere.
func (h *Host) Allowlist() *allowlist.List { return h.server.allowlist }

// joinsFull reports whether the allowlist lets p in even when the server is full. Runs: anywhere.
func (h *Host) joinsFull(p *Player) bool {
	if h.server.allowlist == nil {
		return false
	}
	_, pastLimit := h.server.allowlist.Admits(p)
	return pastLimit
}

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
