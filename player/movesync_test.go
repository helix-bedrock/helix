package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
)

// TestActorMovesForgetGone checks an actor's move record drops the players that stopped
// seeing it, so a long-lived actor does not keep every player that ever passed by.
func TestActorMovesForgetGone(t *testing.T) {
	stay, gone := &world.Entity{}, &world.Entity{}
	m := &actorMoves{
		sentTo: map[*world.Entity]int64{stay: 1, gone: 1},
		missed: map[*world.Entity]bool{gone: true},
		seers:  []*world.Entity{stay},
	}
	m.forgetGone()
	if _, ok := m.sentTo[stay]; !ok || len(m.sentTo) != 1 || len(m.missed) != 0 {
		t.Fatalf("after forgetting: sentTo %d (seer kept %v), missed %d", len(m.sentTo), ok, len(m.missed))
	}
	if m.seers[0] != nil {
		t.Error("the scratch list still holds a player")
	}
}
