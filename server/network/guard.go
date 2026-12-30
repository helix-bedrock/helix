package network

import (
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/helix-bedrock/nethernet"
	"github.com/pion/webrtc/v4"
)

// GuardConfig limits logins in progress, so a flood of connections cannot take the places of
// real players. Helix's own rule, beyond BDS. A zero number is no limit.
type GuardConfig struct {
	// Pending is how many logins may be in progress at once, PerAddress how many from one
	// address: an IPv4 address or an IPv6 /64.
	Pending, PerAddress int
	// Burst is how many logins one address may start at once, PerSecond how many it earns back
	// each second.
	Burst     int
	PerSecond float64
	// Exempt, if not nil, reports addresses the per-address limits leave alone, such as a proxy
	// every player comes through. Loopback and relayed addresses always are. Runs: anywhere.
	Exempt func(netip.Addr) bool
}

// DefaultGuard allows many players behind one address to join at once.
func DefaultGuard() GuardConfig {
	return GuardConfig{Pending: 1024, PerAddress: 48, Burst: 96, PerSecond: 4}
}

// guardMax is how many addresses are remembered. When they are all busy, new ones share one entry.
const guardMax = 1 << 16

// Guard counts logins in progress and says when one more is too many. It is safe for use by many
// goroutines at once.
type Guard struct {
	conf GuardConfig

	mu      sync.Mutex
	pending int
	from    map[netip.Addr]*guardEntry
	swept   time.Time
}

type guardEntry struct {
	pending int
	credits float64
	at      time.Time
}

// NewGuard returns a Guard that has counted nothing yet.
func NewGuard(conf GuardConfig) *Guard {
	return &Guard{conf: conf, from: map[netip.Addr]*guardEntry{}}
}

// Enter takes a place for a login from addr, and reports whether there was one. done gives it back.
func (g *Guard) Enter(addr net.Addr, now time.Time) (done func(), ok bool) {
	key, limited := guardKey(addr)
	if limited && g.conf.Exempt != nil && g.conf.Exempt(key) {
		limited = false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.conf.Pending > 0 && g.pending >= g.conf.Pending {
		return nil, false
	}
	var e *guardEntry
	if limited {
		if e = g.entry(key, now); !g.take(e, now) {
			return nil, false
		}
		e.pending++
	}
	g.pending++
	return sync.OnceFunc(func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.pending--
		if e != nil {
			e.pending--
		}
	}), true
}

// inProgress is how many logins have a place now.
func (g *Guard) inProgress() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.pending
}

// take reports whether e may start a login now, and spends one credit if so.
func (g *Guard) take(e *guardEntry, now time.Time) bool {
	if g.conf.PerAddress > 0 && e.pending >= g.conf.PerAddress {
		return false
	}
	if g.conf.Burst <= 0 {
		return true
	}
	e.credits = min(float64(g.conf.Burst), e.credits+now.Sub(e.at).Seconds()*g.conf.PerSecond)
	e.at = now
	if e.credits < 1 {
		return false
	}
	e.credits--
	return true
}

// entry is the entry for key. Full ones with nothing pending are forgotten when there are many.
func (g *Guard) entry(key netip.Addr, now time.Time) *guardEntry {
	if e, ok := g.from[key]; ok {
		return e
	}
	if len(g.from) >= guardMax && now.Sub(g.swept) > time.Second {
		g.swept = now
		for k, e := range g.from {
			full := g.conf.Burst <= 0 || e.credits+now.Sub(e.at).Seconds()*g.conf.PerSecond >= float64(g.conf.Burst)
			if e.pending == 0 && full {
				delete(g.from, k)
			}
		}
	}
	if len(g.from) >= guardMax {
		key = netip.Addr{}
		if e, ok := g.from[key]; ok {
			return e
		}
	}
	e := &guardEntry{credits: float64(g.conf.Burst), at: now}
	g.from[key] = e
	return e
}

// guardKey is what an address's logins are counted by, and whether they are at all.
func guardKey(addr net.Addr) (netip.Addr, bool) {
	a, ok := PlayerAddr(addr)
	if !ok || a.IsLoopback() {
		return a, false
	}
	if a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			a = p.Addr()
		}
	}
	return a, true
}

// PlayerAddr is the address a player connects from: IPv4 for an IPv4-mapped address, no zone.
// ok is false when there is none of its own: a NetherNet player relayed through a TURN server
// has the relay's address, which many share.
func PlayerAddr(addr net.Addr) (a netip.Addr, ok bool) {
	switch addr := addr.(type) {
	case *net.UDPAddr:
		if addr == nil {
			return a, false
		}
		a, _ = netip.AddrFromSlice(addr.IP)
	case *nethernet.Addr:
		if addr == nil || addr.SelectedCandidate == nil || addr.SelectedCandidate.Typ == webrtc.ICECandidateTypeRelay {
			return a, false
		}
		a, _ = netip.ParseAddr(addr.SelectedCandidate.Address)
	}
	a = a.Unmap().WithZone("")
	return a, a.IsValid()
}
