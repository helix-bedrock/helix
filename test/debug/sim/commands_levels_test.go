package sim_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// TestLevelCommandSounds gives and takes levels with /xp and hears the level-up sounds BDS 1.26.70 was
// recorded to play for the same lines: at every fifth level given, not again within 100 ticks unless the
// levels went below none in between, and at level 0 for a sum over what an int32 holds.
func TestLevelCommandSounds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDLevelSoundEvent, packet.IDCommandOutput)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player to be online", func() bool { return len(w.Server.Players()) == 1 })
	makeOperator(w)
	// The first sound needs 100 ticks since the player came, which its movement counts.
	for range 120 {
		if err := b.Input(b.Pos, nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	lines := []string{"xp 0L", "xp 1L", "xp 4L", "xp -1L", "xp -100L", "xp 10L", "xp 19L", "xp 1L", "xp 15L", "xp 2147483647L"}
	for _, line := range lines {
		if err := b.Send(&packet.CommandRequest{CommandLine: line}); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the answers", func() bool { return len(b.Received(packet.IDCommandOutput)) >= len(lines) })
	sounds := func() (levels []int32) {
		for _, pk := range b.Received(packet.IDLevelSoundEvent) {
			if s, ok := pk.(*packet.LevelSoundEvent); ok && s.SoundType == packet.SoundEventLevelUp {
				levels = append(levels, s.ExtraData)
			}
		}
		return levels
	}
	want := []int32{2097151, 4194303, 0}
	defer func() {
		if t.Failed() {
			t.Log("sounds:", sounds())
		}
	}()
	eventually(t, "the sounds", func() bool { return len(sounds()) >= len(want) })
	if got := sounds(); !slices.Equal(got, want) {
		t.Errorf("level-up sounds of the loudness %v, want %v", got, want)
	}
}

// TestKillCountsTargets has /kill count one success for each target, as BDS 1.26.70 does.
func TestKillCountsTargets(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDCommandOutput, packet.IDAddActor)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player to be online", func() bool { return len(w.Server.Players()) == 1 })
	makeOperator(w)
	run := func(line string) {
		t.Helper()
		if err := b.Send(&packet.CommandRequest{CommandLine: line}); err != nil {
			t.Fatal(err)
		}
	}
	run("summon armor_stand ~2 ~ ~")
	run("summon armor_stand ~2 ~ ~2")
	eventually(t, "the armour stands", func() bool {
		return len(slices.DeleteFunc(b.Received(packet.IDAddActor), func(pk packet.Packet) bool {
			a, ok := pk.(*packet.AddActor)
			return !ok || a.EntityType != entityname.ArmorStand
		})) == 2
	})
	run("kill @e[type=armor_stand]")
	eventually(t, "the answers", func() bool { return len(b.Received(packet.IDCommandOutput)) >= 3 })
	if o, ok := b.Received(packet.IDCommandOutput)[2].(*packet.CommandOutput); !ok || o.SuccessCount != 2 {
		t.Errorf("killing two targets answers %+v, want 2 successes", o)
	}
}
