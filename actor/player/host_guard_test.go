package player

import (
	"log/slog"
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// TestPlayerPanicEndsOnlyPlayer checks that a panic in a player's own work is kept to them.
func TestPlayerPanicEndsOnlyPlayer(t *testing.T) {
	stopped := false
	h := (&Host{log: slog.New(slog.DiscardHandler)}).putOn(&Server{onPanic: func(any, []byte) { stopped = true }})
	// A panic of Go's own, not a nil pointer: Go 1.26 on Windows ends the whole process when the
	// fault of one comes on a small stack.
	p := &Player{s: h, entity: &world.Entity{}, unsent: func(packet.Packet) { panic("test") }}
	p.handleInput(p.entity)
	if !p.broken.Load() || stopped {
		t.Fatalf("broken %v, server stopped %v", p.broken.Load(), stopped)
	}
	p.handleInput(nil)
	h.server.onPlayerPanic = func(*Player, any, []byte) bool { return true }
	func() {
		defer p.guard()
		panic("test")
	}()
	if !stopped {
		t.Fatal("OnPlayerPanic did not stop the server")
	}
}
