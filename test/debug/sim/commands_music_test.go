package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// TestMusicCommand checks /music's answers and what clients are sent.
func TestMusicCommand(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{Dir: t.TempDir()}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDLevelEventGeneric)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player online", func() bool { return len(w.Server.Players()) == 1 })
	for _, c := range []commandCase{
		{`music play music.game 0.5 2 loop`, `+music.success.playAction ["music.game"]`},
		{`music queue nosuch`, `+music.success.queueAction ["nosuch"]`},
		{`music volume 0.5`, `+music.success.volumeAction ["0.50"]`},
		{`music stop 1`, `+music.success.stopAction`},
		{`music play ""`, `-music.failure.emptyTrackName`},
		{`music play a 0`, `-generic.num.tooSmall ["0.00" "0.01"]`},
		{`music play a 1 11`, `-generic.num.tooBig ["11.00" "10.00"]`},
		{`music volume 1.5`, `-generic.num.tooBig ["1.50" "1.00"]`},
	} {
		if got := console(w, c.line); got != c.want {
			t.Errorf("%s: %s, want %s", c.line, got, c.want)
		}
	}
	eventually(t, "four music events", func() bool { return len(b.Received(packet.IDLevelEventGeneric)) >= 4 })
	for i, id := range []int32{1901, 1900, 1903, 1902} {
		if got := b.Received(packet.IDLevelEventGeneric)[i].(*packet.LevelEventGeneric).EventID; got != id {
			t.Errorf("event %d is %d, want %d", i, got, id)
		}
	}
}

// mobEventCommand checks /mobevent's answers.
func mobEventCommand(t *testing.T, w *sim.World) {
	t.Helper()
	const dragon = `["%entity.ender_dragon.name" "minecraft:ender_dragon_event"]`
	runCommandCasesIn(t, w, []commandCase{
		{"mobevent events_enabled", `+mobevent.eventsEnabledIsTrue`},
		{"mobevent minecraft:ender_dragon_event", `+mobevent.eventIsTrue ` + dragon},
		{"mobevent minecraft:ender_dragon_event false", `+mobevent.eventSetToFalse ` + dragon},
		{"mobevent events_enabled false", `+mobevent.eventsEnabledSetToFalse`},
		{"mobevent minecraft:ender_dragon_event", `+mobevent.eventIsFalse ` + dragon},
		{"mobevent minecraft:ender_dragon_event true", `+mobevent.eventSetToTrueButEventsDisabled ` + dragon},
		{"mobevent minecraft:ender_dragon_event", `+mobevent.eventIsTrueButEventsDisabled ` + dragon},
		{"mobevent events_enabled true", `+mobevent.eventsEnabledSetToTrue`},
	})
}

// TestDragonWaitsForItsEvent checks that the End's first dragon does not come while its mob
// event is off, and comes once it is on again.
func TestDragonWaitsForItsEvent(t *testing.T) {
	t.Parallel()
	const find = "testfor @e[type=ender_dragon]"
	wait := commandCase{"list", ""}
	runCommandCasesOn(t, []commandCase{
		{"execute in the_end run tp @s 100 50 0", ""},
		wait, wait, wait, wait, wait, wait, wait, wait,
		{find, `-generic.noTargetMatch`},
		{"mobevent minecraft:ender_dragon_event true", ""},
		{find, until + `+testfor.success ["Ender Dragon"]`},
		{"tp @e[type=ender_dragon] 0 90 0", `+tp.success.coordinates ["Ender Dragon" "0.50" "90.00" "0.50"]`},
	}, func(w *sim.World) { console(w, "mobevent minecraft:ender_dragon_event false") })
}
