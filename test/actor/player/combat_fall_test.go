package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestFlyingClearsFall checks BDS's reset of the fall distance while the player flies: a flight
// down must not hurt on landing, while may-fly alone keeps the distance.
func TestFlyingClearsFall(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	w.StartGlobal(t)
	p := w.Player
	const before, down = 5, 1
	// fall has the player, who fell before blocks so far, move a block down, and gives how far it has fallen then.
	fall := func() (fallen float32) {
		w.Run(func(*world.Region) {
			p.SetFallDistance(before)
			from := p.Entity().Position()
			w.HostIn.Systems().Fall(p, &player.MoveInfo{From: from, To: from.Sub(mgl32.Vec3{0, down, 0})})
			fallen = p.FallDistance()
		})
		return fallen
	}
	w.Run(func(*world.Region) { p.SetAllowFlight(true) })
	if got := fall(); got != before+down {
		t.Fatalf("may-fly alone: fallen %v, want %v", got, before+down)
	}
	w.Run(func(*world.Region) { p.SetFlying(true) })
	if got := fall(); got != down {
		t.Fatalf("flying: fallen %v, want this move's %v only", got, down)
	}
}
