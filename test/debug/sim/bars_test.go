package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// A plugin shows a player a boss bar of its own and a sidebar of lines, changes them and takes
// them away; nothing is sent to take away what was never shown.
func TestBossBarAndSidebar(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDBossEvent, packet.IDSetDisplayObjective, packet.IDSetScore, packet.IDRemoveObjective)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }

	// Nothing shown, nothing taken away.
	on(func(p *player.Player) { p.HideBossBar(); p.HideSidebar() })

	on(func(p *player.Player) {
		p.ShowBossBar(player.BossBar{Title: "Wave 1", Progress: 0.25, Colour: player.BossBarRed})
		p.ShowBossBar(player.BossBar{Title: "Wave 2", Progress: 2})
		p.HideBossBar()
		p.HideBossBar()
	})
	eventually(t, "the boss bars", func() bool { return len(alpha.Received(packet.IDBossEvent)) >= 3 })
	time.Sleep(300 * time.Millisecond)
	bars := alpha.Received(packet.IDBossEvent)
	if len(bars) != 3 {
		t.Fatalf("%d boss bar packets, want 3: hiding no bar sends nothing", len(bars))
	}
	first, _ := bars[0].(*packet.BossEvent)
	second, _ := bars[1].(*packet.BossEvent)
	gone, _ := bars[2].(*packet.BossEvent)
	if first.EventType != packet.BossEventShow || first.BossBarTitle != "Wave 1" || first.HealthPercentage != 0.25 ||
		first.Colour != packet.BossEventColourRed || first.BossEntityUniqueID != alpha.UniqueID {
		t.Errorf("first bar %+v", first)
	}
	if second.BossBarTitle != "Wave 2" || second.HealthPercentage != 1 {
		t.Errorf("second bar %+v: progress past 1 is full", second)
	}
	if gone.EventType != packet.BossEventHide || gone.BossEntityUniqueID != alpha.UniqueID {
		t.Errorf("hidden bar %+v", gone)
	}

	on(func(p *player.Player) {
		p.ShowSidebar(player.Sidebar{Title: "Stats", Lines: []string{"Kills: 3", "Deaths: 1", "Kills: 3"}})
		p.ShowSidebar(player.Sidebar{Title: "Empty"})
		p.HideSidebar()
		p.HideSidebar()
	})
	eventually(t, "the sidebars", func() bool {
		return len(alpha.Received(packet.IDSetDisplayObjective)) == 2 && len(alpha.Received(packet.IDRemoveObjective)) >= 2
	})
	time.Sleep(300 * time.Millisecond)
	if n := len(alpha.Received(packet.IDRemoveObjective)); n != 2 {
		t.Errorf("%d sidebars taken away, want 2: the one changed and the one hidden", n)
	}
	shows := alpha.Received(packet.IDSetDisplayObjective)
	if d, _ := shows[0].(*packet.SetDisplayObjective); d.DisplaySlot != "sidebar" || d.DisplayName != "Stats" || d.CriteriaName != "dummy" {
		t.Errorf("sidebar shown as %+v", d)
	}
	scores := alpha.Received(packet.IDSetScore)
	if len(scores) != 1 {
		t.Fatalf("%d score lists, want one: an empty sidebar has none", len(scores))
	}
	entries := scores[0].(*packet.SetScore).Entries
	if len(entries) != 3 {
		t.Fatalf("%d lines", len(entries))
	}
	for i, e := range entries {
		want := []string{"Kills: 3", "Deaths: 1", "Kills: 3"}[i]
		if e.DisplayName != want || e.Score != int32(i+1) || e.IdentityType != protocol.ScoreboardIdentityFakePlayer || e.ObjectiveName != shows[0].(*packet.SetDisplayObjective).ObjectiveName {
			t.Errorf("line %d: %+v", i, e)
		}
	}
	if entries[0].EntryID == entries[2].EntryID {
		t.Error("two lines alike share an entry")
	}
}
