package network_test

import (
	"net/netip"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/conn"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/protocol/version"
)

// screenGuests turns away one address and bans one name; it lets everybody else in.
type screenGuests struct {
	away   netip.Addr
	banned string

	mu sync.Mutex
	// screened are the addresses Screen was asked about.
	screened []netip.Addr
}

func (g *screenGuests) IsOnline(uuid.UUID) bool                    { return false }
func (g *screenGuests) IsFull() bool                               { return false }
func (g *screenGuests) Admits(*network.Login) (allowed, past bool) { return true, false }
func (g *screenGuests) Refuses(*network.Login) (bool, string)      { return false, "" }
func (g *screenGuests) Bans(lg *network.Login) (bool, string) {
	return lg.Identity.DisplayName == g.banned, "banned"
}
func (g *screenGuests) Screen(addr netip.Addr) (refused bool, message string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.screened = append(g.screened, addr)
	return addr == g.away, "turned away"
}

// dialFrom connects a client to a memory transport from addr.
func dialFrom(t *testing.T, tr *network.Memory, addr string) *conn.Conn {
	t.Helper()
	c, err := tr.DialFrom(netip.MustParseAddr(addr))
	if err != nil {
		t.Fatal(err)
	}
	return conn.New(c, conn.Config{Pool: version.Latest.Packets(false)})
}

// TestScreenTurnsAwayBeforeLogin checks an address Screen refuses is told so in place of the network
// settings, an IPv4-mapped address is asked about as IPv4, and a banned name is refused after its
// login packet.
func TestScreenTurnsAwayBeforeLogin(t *testing.T) {
	g := &screenGuests{away: netip.MustParseAddr("203.0.113.7"), banned: "Griefer"}
	conf := network.DefaultConfig()
	conf.Steps = network.DefaultSteps().WithGuests(g)
	_, tr := listen(t, conf)

	for _, from := range []string{"203.0.113.7", "::ffff:203.0.113.7"} {
		cl := newClient(t, dialFrom(t, tr, from))
		cl.requestSettings(protocol.CurrentProtocol)
		if d := read[*packet.Disconnect](cl); d.Message != "turned away" {
			t.Fatalf("from %s: told %q", from, d.Message)
		}
	}

	cl := newClient(t, dialFrom(t, tr, "2001:db8::7"))
	cl.id.DisplayName = g.banned
	cl.requestSettings(protocol.CurrentProtocol)
	cl.login()
	if d := read[*packet.Disconnect](cl); d.Message != "banned" {
		t.Fatalf("banned name told %q", d.Message)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	want := []netip.Addr{g.away, g.away, netip.MustParseAddr("2001:db8::7")}
	if len(g.screened) != len(want) {
		t.Fatalf("screened %v, want %v", g.screened, want)
	}
	for i := range want {
		if g.screened[i] != want[i] {
			t.Fatalf("screened %v, want %v", g.screened, want)
		}
	}
}
