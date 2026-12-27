package sim_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/login"
)

// joinTogether has a bot of each account join at the same moment and returns those let in.
func joinTogether(ctx context.Context, w *sim.World, accounts []login.IdentityData) (in []*sim.Bot) {
	var lat sim.Latencies
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, id := range accounts {
		wg.Go(func() {
			b, err := sim.JoinAs(ctx, w.Memory, id, id.Identity, uint64(i), &lat) //nolint:gosec // an index
			if err != nil {
				return
			}
			mu.Lock()
			in = append(in, b)
			mu.Unlock()
		})
	}
	wg.Wait()
	return in
}

// leaveAll has the bots leave and waits until the server took them off its list.
func leaveAll(t *testing.T, w *sim.World, bots []*sim.Bot) {
	t.Helper()
	for _, b := range bots {
		_ = b.Close()
	}
	eventually(t, "everybody to leave", func() bool { return w.Server.PlayerCount() == 0 && len(w.Host.Online()) == 0 })
}

// TestJoinsAtOnce has more bots join at the same moment than there are places, then one account several times, then
// bots while the server stops.
func TestJoinsAtOnce(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = w.Close()
		}
	}()
	const places, asking = 10, 50
	if set, _ := w.Host.SetMaxPlayers(places); set != places {
		t.Fatalf("limit %d", set)
	}
	many := make([]login.IdentityData, asking)
	for i := range many {
		many[i] = login.IdentityData{Identity: uuid.NewString(), DisplayName: fmt.Sprintf("bot%d", i)}
	}
	in := joinTogether(ctx, w, many)
	if len(in) != places || w.Server.PlayerCount() != places || len(w.Host.Online()) != places {
		t.Fatalf("%d let in, %d counted, %d in the world, want %d", len(in), w.Server.PlayerCount(), len(w.Host.Online()), places)
	}
	leaveAll(t, w, in)
	for range 3 {
		in = joinTogether(ctx, w, slices.Repeat(many[:1], 4))
		if len(in) != 1 || len(w.Host.Online()) != 1 {
			t.Fatalf("one account is in %d times, %d in the world", len(in), len(w.Host.Online()))
		}
		leaveAll(t, w, in)
	}
	// Some come before the stop, some during it, some after: it ends all the same, with nobody left.
	joined := make(chan []*sim.Bot, 1)
	go func() { joined <- joinTogether(ctx, w, many[:places]) }()
	time.Sleep(20 * time.Millisecond)
	closed = true
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if n := w.Server.PlayerCount(); n != 0 {
		t.Errorf("%d players on a stopped server", n)
	}
	for _, b := range <-joined {
		_ = b.Close()
	}
}

// TestKickWhileJoining kicks an account while it joins, over and over: once a kick found it, it is gone, whatever its
// join had come to, and it can join again.
func TestKickWhileJoining(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	account := login.IdentityData{Identity: uuid.NewString(), DisplayName: "kicked"}
	for round := range 10 {
		joined := make(chan []*sim.Bot, 1)
		go func() { joined <- joinTogether(ctx, w, []login.IdentityData{account}) }()
		// Each round the kick comes a little later in the join.
		time.Sleep(time.Duration(round) * 5 * time.Millisecond)
		eventually(t, "a kick to find the player", func() bool { return w.Server.RunCommand("kick "+account.DisplayName).Successes() > 0 })
		eventually(t, "the kicked player to be gone", func() bool { return w.Server.PlayerCount() == 0 && len(w.Host.Online()) == 0 })
		for _, b := range <-joined {
			_ = b.Close()
		}
	}
	leaveAll(t, w, joinTogether(ctx, w, []login.IdentityData{account}))
}
