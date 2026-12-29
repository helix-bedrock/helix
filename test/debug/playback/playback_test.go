package playback_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/playback"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/protocol/packet"
)

// recorded is how many ticks the test records.
const recorded = 60

// TestRewindWithPlayer records a player walking beside lit TNT, goes back to the start and runs the recording again: the
// player is where it was at both ends, no tick differs, and the world goes on after it.
func TestRewindWithPlayer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	bots, err := w.JoinBots(ctx, 1, packet.GameTypeCreative)
	if err != nil {
		t.Fatal(err)
	}
	defer bots.Close()
	bot, p := bots.List[0], w.Host.Online()[0]
	for _, line := range []string{"gamerule domobspawning false", "fill 20 -60 20 24 -58 24 tnt", "summon tnt 22 -50 22", "summon cow 10 -60 10"} {
		if out := w.Server.RunCommandAndWait(line).Messages(); len(out) == 0 || !out[0].Success {
			t.Fatalf("%s: %+v", line, out)
		}
	}
	never := func(*player.Player, packet.Packet) bool { return false }
	rec := playback.New(w.Host, playback.DefaultConfig(), never, w.Host.Dimensions()...)
	do := func(o playback.Order) {
		t.Helper()
		said, err := rec.Do(o)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(said)
	}
	begin := time.Now()
	do(playback.Record)
	t.Log("first copy after", time.Since(begin))
	from := p.State().Position
	for until := time.Now().Add(testwait.Limit); ; {
		last := bot.Pos
		bot.MoveTo(bot.Feet().Add(mgl32.Vec3{0.1, 0, 0}))
		if err := bot.Input(last, nil); err != nil {
			t.Fatal(err)
		}
		st, err := rec.Status()
		if err != nil {
			t.Fatal(err)
		}
		if st.Ticks >= recorded {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("%d ticks recorded", st.Ticks)
		}
		time.Sleep(20 * time.Millisecond)
	}
	do(playback.Pause)
	if st, err := rec.Status(); err != nil || st.Slowest <= 0 {
		t.Errorf("slowest tick: %+v, %v", st, err)
	}
	end := p.State().Position
	if end == from {
		t.Fatal("the player did not move")
	}
	do(playback.Rewind)
	if at := p.State().Position; at != from {
		t.Errorf("after the rewind the player is at %v, not %v", at, from)
	}
	st, err := rec.Status()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Step(st.Ticks); err != nil {
		t.Fatal(err)
	}
	if st, err = rec.Status(); err != nil || st.At != st.Ticks || st.Differs != 0 {
		t.Errorf("run again: %+v, %v", st, err)
	}
	if at := p.State().Position; at != end {
		t.Errorf("run again the player ends at %v, not %v", at, end)
	}
	if _, err := rec.Step(-st.Ticks); err != nil {
		t.Fatal(err)
	}
	if at := p.State().Position; at != from {
		t.Errorf("back again the player is at %v, not %v", at, from)
	}
	do(playback.Backward)
	do(playback.Record)
	do(playback.Stop)
	if rec.Active() {
		t.Error("still active after the stop")
	}
	tick := w.Dim.Scheduler().CurrentTick()
	for until := time.Now().Add(testwait.Limit); w.Dim.Scheduler().CurrentTick() < tick+5; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("the world does not go on")
		}
	}
}
