package network_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/nethernet/endpoint"
	"golang.org/x/net/websocket"
)

// setStatus gives a transport the status the way a Listener does.
func setStatus(t *testing.T, tr network.Transport, s network.Status) {
	t.Helper()
	full, ok := tr.(interface{ SetStatus(network.Status) })
	if !ok {
		t.Error("the transport takes no status")
		return
	}
	full.SetStatus(s)
}

// The server signs in through discovery, says so in its status, and a bad ID stops it starting.
func TestSignInToSignaling(t *testing.T) {
	connected := make(chan string, 1)
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/api/v1.0/discovery/MinecraftDedicatedServer/builds/", func(w http.ResponseWriter, _ *http.Request) {
		b, _ := json.Marshal(map[string]any{"result": map[string]any{"serviceEnvironments": map[string]any{"signaling": map[string]any{"prod": map[string]any{"serviceUri": srv.URL}}}}})
		_, _ = w.Write(b)
	})
	mux.Handle("/ws/", websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler: func(ws *websocket.Conn) {
			connected <- ws.Request().URL.Path
			var text string
			for websocket.Message.Receive(ws, &text) == nil {
			}
		},
	})
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const id = "12345678-1234-1234-1234-123456789abc"
	conf := network.NetherNetConfig{Address: "127.0.0.1:0", IdentityKey: key, SignInID: id, DiscoveryURL: srv.URL, CertificatePath: "no-such-file", Log: slog.New(slog.DiscardHandler)}
	tr, err := network.NetherNet(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tr.Close() }()
	server := network.InsideNetherNet(inside.Open(), tr)
	setStatus(t, tr, network.Status{Name: "a"})

	select {
	case p := <-connected:
		if p != "/ws/v1.0/messaging/connect/20CA2/"+id {
			t.Errorf("path %s", p)
		}
	case <-time.After(testwait.Limit):
		t.Fatal("did not sign in")
	}
	want := `"connection":` + strconv.Itoa(network.ConnectionSignedIn)
	deadline := time.Now().Add(testwait.Limit)
	for {
		rec := httptest.NewRecorder()
		server.Signaling.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/join", nil))
		if strings.Contains(rec.Body.String(), want) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status %s", rec.Body.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	conf.SignInID = "not-a-uuid"
	if bad, err := network.NetherNet(conf); err == nil {
		_ = bad.Close()
		t.Error("started with a bad nethernet-id")
	}
}

// Signing in while the status is set must not leave the server list with the kind of connection from
// before: the last one told has to be the last one that was true.
func TestSignedInStatusKeepsUp(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := network.NetherNet(network.NetherNetConfig{Address: "127.0.0.1:0", IdentityKey: key, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tr.Close() }()
	server := network.InsideNetherNet(inside.Open(), tr)
	for i := range 5000 {
		in := i%2 == 0
		var wg sync.WaitGroup
		wg.Go(func() { setStatus(t, tr, network.Status{Name: "a", Players: i}) })
		wg.Go(func() { server.SetSignedIn(in) })
		wg.Wait()
		want := network.ConnectionNetherNet
		if in {
			want = network.ConnectionSignedIn
		}
		rec := httptest.NewRecorder()
		server.Signaling.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/join", nil))
		var got endpoint.Status
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Connection != want || got.PlayerCount != i {
			t.Fatalf("round %d: connection %d with %d players, want %d with %d", i, got.Connection, got.PlayerCount, want, i)
		}
	}
}
