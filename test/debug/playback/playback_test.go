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
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// recorded is how many ticks the test records.
const recorded = 60

// fastGrass has the grass under the TNT die at once in most of the recorded ticks: which of it does when depends on the
// order the chunks round the player tick in, so one that differs after a rewind is seen.
const fastGrass = "gamerule randomtickspeed 200"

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
	for _, line := range []string{"gamerule domobspawning false", fastGrass, "fill 20 -60 20 24 -58 24 tnt", "summon tnt 22 -50 22", "summon cow 10 -60 10"} {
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
	const back = 5
	if _, err := rec.Step(-back); err != nil {
		t.Fatal(err)
	}
	if st, err = rec.Status(); err != nil || st.At != st.Ticks-back || st.Differs != 0 {
		t.Errorf("%d ticks back: %+v, %v", back, st, err)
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

// TestRewindIsSaved changes what the world saves apart from its chunks while recording, has it saved, goes back to the
// start and stops the server: the next one has the world as it was at the start.
func TestRewindIsSaved(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	conf := sim.Config{Dir: t.TempDir(), LevelSaveInterval: 50 * time.Millisecond}
	w, err := sim.Start(ctx, conf, 0)
	if err != nil {
		t.Fatal(err)
	}
	// always keeps the chunk loaded while the other areas come and go: a part of the world that stops ticking ends a
	// recording.
	const always, before, after = "always", "before", "after"
	far := w.Dim.Scheduler().CurrentTick() + 1_000_000
	run := func(line string) {
		t.Helper()
		if out := w.Server.RunCommandAndWait(line).Messages(); len(out) == 0 || !out[0].Success {
			t.Fatalf("%s: %+v", line, out)
		}
	}
	saved := func() {
		t.Helper()
		for until := time.Now().Add(testwait.Limit); w.Host.Scoreboard().Dirty() || w.Host.MobEvents().Dirty() || w.Host.TickingAreas().Dirty() || w.Host.FunctionSchedule().Dirty(); time.Sleep(time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("not saved")
			}
		}
	}
	run("scoreboard objectives add " + before + " dummy")
	run("tickingarea add 0 0 0 15 0 15 " + always)
	run("tickingarea add 0 0 0 15 0 15 " + before)
	run("mobevent events_enabled false")
	w.Host.FunctionSchedule().AddTimed(before, far, false)
	saved()
	never := func(*player.Player, packet.Packet) bool { return false }
	rec := playback.New(w.Host, playback.DefaultConfig(), never, w.Host.Dimensions()...)
	do := func(o playback.Order) {
		t.Helper()
		if _, err := rec.Do(o); err != nil {
			t.Fatal(err)
		}
	}
	do(playback.Record)
	// The first command may come before the first tick: it is undone all the same.
	run("scoreboard objectives remove " + before)
	run("scoreboard objectives add " + after + " dummy")
	run("tickingarea remove " + before)
	run("tickingarea add 0 0 0 15 0 15 " + after)
	run("mobevent events_enabled true")
	w.Host.FunctionSchedule().Clear(before)
	w.Host.FunctionSchedule().AddTimed(after, far, false)
	saved()
	do(playback.Rewind)
	if st, err := rec.Status(); err != nil || st.At != 0 {
		t.Fatalf("after the rewind: %+v, %v", st, err)
	}
	do(playback.Stop)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if w, err = sim.Start(ctx, conf, 0); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	for name, want := range map[string]bool{before: true, after: false} {
		if _, has := w.Host.Scoreboard().Objective(name); has != want {
			t.Errorf("objective %s: %v", name, has)
		}
		if has := w.Host.TickingAreas().Named(mcdb.Overworld, name); has != want {
			t.Errorf("ticking area %s: %v", name, has)
		}
		if has := w.Host.FunctionSchedule().Clear(name) == 1; has != want {
			t.Errorf("scheduled function %s: %v", name, has)
		}
	}
	if w.Host.MobEvents().Enabled() {
		t.Error("the mob events are on")
	}
}

// TestRewindUndoesConsole sets a block from the console as soon as a recording starts, before its first tick: the block
// is gone after a rewind, and there again after going forward.
func TestRewindUndoesConsole(t *testing.T) {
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
	run := func(line string) {
		t.Helper()
		if out := w.Server.RunCommandAndWait(line).Messages(); len(out) == 0 || !out[0].Success {
			t.Fatalf("%s: %+v", line, out)
		}
	}
	at := cube.Pos{5, -55, 5}
	block := func() uint32 {
		t.Helper()
		h, ok := w.Dim.Hold()
		if !ok {
			t.Fatal("the dimension is closed")
		}
		defer h.Release()
		r, ok := h.RegionAt(world.ChunkPos(int32(at[0]), int32(at[2])))
		if !ok {
			t.Fatal("nothing ticks there")
		}
		b, ok := r.Block(at, 0)
		if !ok {
			t.Fatal("the chunk is not loaded")
		}
		return b
	}
	run("tickingarea add 0 0 0 15 0 15 always")
	for until := time.Now().Add(testwait.Limit); ; time.Sleep(time.Millisecond) {
		if out := w.Server.RunCommandAndWait("testforblock 5 -55 5 air").Messages(); len(out) > 0 && out[0].Success {
			break
		}
		if time.Now().After(until) {
			t.Fatal("the area does not load")
		}
	}
	before := block()
	// Ticks so long that the command comes before the first one.
	w.Dim.Scheduler().SetTickLength(time.Second)
	rec := playback.New(w.Host, playback.DefaultConfig(), func(*player.Player, packet.Packet) bool { return false }, w.Host.Dimensions()...)
	do := func(o playback.Order) {
		t.Helper()
		if _, err := rec.Do(o); err != nil {
			t.Fatal(err)
		}
	}
	do(playback.Record)
	run("setblock 5 -55 5 stone")
	set := block()
	if set == before {
		t.Fatal("no block set")
	}
	do(playback.Rewind)
	if b := block(); b != before {
		t.Errorf("after the rewind the block is %d, not %d", b, before)
	}
	st, err := rec.Status()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Step(st.Ticks); err != nil {
		t.Fatal(err)
	}
	if b := block(); b != set {
		t.Errorf("forward again the block is %d, not %d", b, set)
	}
	do(playback.Stop)
}
