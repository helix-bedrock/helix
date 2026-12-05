package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// PortalKind is the kind of portal a player goes through.
type PortalKind int

// The portal kinds.
const (
	PortalNether PortalKind = iota
	PortalEnd
)

// PortalEvent fires when a player is about to go through a portal, before it leaves its
// dimension. Cancelled, it stays, and tries again once the portal's cooldown is over if it
// still stands in it. Runs: the player's region.
type PortalEvent struct {
	Cancellable
	Player *Player
	Portal PortalKind
	// To is the dimension it goes to.
	To *world.Dimension
}

// OnPortal listens to players going through portals.
func OnPortal(s *Setup, fn func(e *PortalEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.portalEv, fn, p, opts...)
}

// portalAllowed fires the PortalEvent of a trip through portal to the dimension to; false if a
// listener cancelled it or moved the player itself.
func (p *Player) portalAllowed(portal PortalKind, to *world.Dimension) bool {
	ev := &p.s.game.portalEv
	if !ev.Has() {
		return true
	}
	e := PortalEvent{Player: p, Portal: portal, To: to}
	ev.fire(&e)
	return !e.Cancelled() && p.entity != nil && p.moving == nil
}

// DimensionChangeEvent fires when a player arrived in another dimension, by a portal, a
// teleport or a respawn, once it is placed there. Runs: the player's region.
type DimensionChangeEvent struct {
	Player *Player
	// From is the dimension it left, To the one it is in.
	From, To *world.Dimension
}

// OnDimensionChange listens to players arriving in other dimensions.
func OnDimensionChange(s *Setup, fn func(e *DimensionChangeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.dimensionEv, fn, p, opts...)
}

// Dimension is the open dimension with BDS's number id, nil if it is not open: the overworld,
// the Nether or the End. Runs: anywhere.
func (s *Host) Dimension(id mcdb.Dimension) *world.Dimension { return s.dimension(id) }
