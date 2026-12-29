package sim_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
)

// leaveGiven is how many diamonds each /give of TestGiveThenLeave hands out.
const leaveGiven = 20

// leaveRounds is how many times TestGiveThenLeave gives and leaves.
const leaveRounds = 10

// givenOf counts the items called name in the player's inventory.
func givenOf(p *player.Player, name string) (n int) {
	for _, st := range p.Inventory().Items() {
		if st.Name == name {
			n += int(st.Count)
		}
	}
	return n
}

// TestGiveThenLeave gives a player items and lets it leave before its next tick: what the give queued for the
// player still reaches its save, so it has every item after a rejoin.
func TestGiveThenLeave(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 32)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	join := func() *sim.Bot {
		b, err := sim.JoinAs(ctx, w.Memory, stepsPlayer, stepsPlayer.Identity, 1, &lat)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := join()
	for round := range leaveRounds {
		runLines(t, w, []string{fmt.Sprintf("give %s %s %d", stepsPlayer.DisplayName, itemname.Diamond, leaveGiven)})
		_ = b.Close()
		eventually(t, "the player gone", func() bool { _, on := w.Host.FindName(stepsPlayer.DisplayName); return !on })
		b = join()
		var n int
		onPlayer(ctx, t, w, b, func(p *player.Player) { n = givenOf(p, itemname.Diamond) })
		if want := (round + 1) * leaveGiven; n != want {
			t.Fatalf("round %d: %d diamonds after the give and a rejoin, want %d", round, n, want)
		}
	}
	_ = b.Close()
}
