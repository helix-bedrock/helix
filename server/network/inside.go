package network

import (
	"net/http"
	"sync/atomic"

	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/nethernet/discovery"
)

// NetherNetInside is the private state of a NetherNet transport that the tests in test/ look at.
type NetherNetInside struct {
	// Signaling answers the requests of the server list and of joining players.
	Signaling http.Handler
	// Nonce is the nonce the server's own signaling gives out, which the LAN answer repeats.
	Nonce func() string
	// LAN answers players on this network, nil if that is off.
	LAN *discovery.Listener
	// SetSignedIn says whether the server is signed in, which the server list shows.
	SetSignedIn func(in bool)
}

// InsideNetherNet gives the engine's own tests the private state of a transport NetherNet made. A
// Key that is not valid, or another kind of transport, gets an empty NetherNetInside.
func InsideNetherNet(k inside.Key, tr Transport) NetherNetInside {
	t, ok := tr.(*netherNetTransport)
	if !k.Valid() || !ok {
		return NetherNetInside{}
	}
	return NetherNetInside{Signaling: t.handler, Nonce: t.handler.Nonce, LAN: t.lan, SetSignedIn: t.setSignedIn}
}

// InsideLimits gives the engine's own tests the count of one player's packets under conf. The
// result counts a packet with the given ID at now, milliseconds since the start, and reports
// whether it is over a limit and whether the player floods the server. A Key that is not valid, or
// a conf that limits nothing, gets nil.
func InsideLimits(k inside.Key, conf PacketLimits) func(id uint32, now int64) (over, flood bool) {
	var limits atomic.Pointer[limitTable]
	limits.Store(newLimitTable(conf))
	if !k.Valid() || limits.Load() == nil {
		return nil
	}
	l := newPacketLimiter(&limits)
	return func(id uint32, now int64) (over, flood bool) {
		v := l.count(id, now)
		return v.over, v.flood
	}
}
