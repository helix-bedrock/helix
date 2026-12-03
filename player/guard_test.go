package player

import (
	"log/slog"
	"testing"

	"github.com/helix-bedrock/helix/world"
)

// TestPlayerPanicEndsOnlyPlayer checks that a panic in a player's own work is kept to them.
func TestPlayerPanicEndsOnlyPlayer(t *testing.T) {
	stopped := false
	h := &Host{log: slog.New(slog.DiscardHandler), onPanic: func(any, []byte) { stopped = true }}
	p := &Player{s: h}
	p.handleInput(&world.Entity{}) // a player with nothing set up panics here
	if !p.broken.Load() || stopped {
		t.Fatalf("broken %v, server stopped %v", p.broken.Load(), stopped)
	}
	p.handleInput(nil)
	h.onPlayerPanic = func(*Player, any, []byte) bool { return true }
	func() {
		defer p.guard()
		panic("test")
	}()
	if !stopped {
		t.Fatal("OnPlayerPanic did not stop the server")
	}
}
