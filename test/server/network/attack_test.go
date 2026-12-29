package network_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/server/skin"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// TestSilentClients checks that clients that connect and say nothing do not keep players out, with
// and without more of them than logins may be pending.
func TestSilentClients(t *testing.T) {
	conf := network.DefaultConfig()
	conf.MaxLogins = 4
	conf.Guard.Pending = 32
	// The silent ones go once it is over, and a client on a slow machine still answers within it.
	conf.ReadTimeout = 10 * time.Second
	l, tr := listen(t, conf)
	for range 64 {
		if _, err := tr.Dial(); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(3 * conf.ReadTimeout)
	for time.Now().Before(deadline) {
		n := l.PendingLogins()
		if n > conf.Guard.Pending {
			t.Fatalf("%d logins pending", n)
		}
		if n == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cl := newClient(t, dialMemory(t, tr))
	cl.requestSettings(protocol.CurrentProtocol)
	cl.login()
	cl.encrypt()
	read[*packet.PlayStatus](cl)
	cl.packs()
	if s, refused := accept(t, l).Skin(); s.SkinID != skin.Plain().SkinID || refused == nil {
		t.Fatalf("a skin with no image was kept: %q, %v", s.SkinID, refused)
	}
}

// TestKickSkin checks that a bad skin is refused when the server says so.
func TestKickSkin(t *testing.T) {
	conf := network.DefaultConfig()
	conf.Skins.Action = skin.Kick
	_, tr := listen(t, conf)
	cl := newClient(t, dialMemory(t, tr))
	cl.requestSettings(protocol.CurrentProtocol)
	cl.login()
	cl.encrypt()
	if d := read[*packet.Disconnect](cl); d.Reason != packet.DisconnectReasonSkinIssue {
		t.Fatalf("reason %d", d.Reason)
	}
}
