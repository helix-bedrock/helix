package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// An operator runs /scoreboard: an objective shown in the sidebar reaches the client with
// the player's score by unique ID, changes follow, and the readers of scores (selectors,
// /execute if score, rawtext) see them.
func TestScoreboardCommands(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	w, err := Start(ctx, Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat latencies
	alpha, err := newBot(ctx, w.memory, "alpha", 1, &lat, packet.IDSetDisplayObjective, packet.IDSetScore, packet.IDRemoveObjective)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()

	run := func(p *player.Player, line string, wantOK bool) *command.Output {
		t.Helper()
		out := p.ExecuteCommand(line)
		if out.Failed() == wantOK {
			t.Errorf("%s: %+v", line, out.Messages())
		}
		return out
	}
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		p.SetPermission(player.PermissionOperator)
		run(p, "scoreboard objectives add kills dummy Kills", true)
		run(p, "scoreboard objectives add kills dummy", false)
		run(p, "scoreboard players set alpha kills 5", true)
		run(p, "scoreboard objectives setdisplay sidebar kills ascending", true)
		run(p, "scoreboard players add @s kills 2", true)
		run(p, "scoreboard players add #bonus kills 3", true)
		run(p, "scoreboard players operation @s kills += #bonus kills", true)
		if out := p.ExecuteCommand("scoreboard players add @s kills 2147483647"); len(out.Messages()) != 0 {
			t.Errorf("overflowing add said %+v; BDS says nothing", out.Messages())
		}
		run(p, "scoreboard players test @s kills 10 10", true)
		run(p, "scoreboard players test @s kills 11 *", false)
		run(p, "scoreboard players operation @s kills /= #none kills", false)
		run(p, "execute if score @s kills matches 5..15", true)
		run(p, "execute unless score @s kills matches 10", false)
		run(p, "execute if score @s kills > #bonus kills", true)
		run(p, "execute unless score @s deaths matches 1", true)
		run(p, "execute if entity @a[scores={kills=10}]", true)
		run(p, "execute if entity @a[scores={kills=!10}]", false)
		run(p, `tellraw @s {"rawtext":[{"text":"k="},{"score":{"name":"*","objective":"kills"}}]}`, true)
		if out := run(p, "scoreboard players list", true); out.Messages()[0].Params[1] != "alpha, #bonus" {
			t.Errorf("list %+v", out.Messages())
		}
		run(p, "scoreboard players reset @s kills", true)
		run(p, "scoreboard objectives remove kills", true)
	})

	eventually(t, "the objective removed", func() bool { return len(alpha.Received(packet.IDRemoveObjective)) == 1 })
	shows := alpha.Received(packet.IDSetDisplayObjective)
	if len(shows) != 1 {
		t.Fatalf("%d displays, want 1", len(shows))
	}
	if d := shows[0].(*packet.SetDisplayObjective); d.DisplaySlot != "sidebar" || d.ObjectiveName != "kills" || d.DisplayName != "Kills" ||
		d.SortOrder != packet.ScoreboardSortOrderAscending {
		t.Errorf("display %+v", d)
	}
	var entries []protocol.ScoreboardEntry
	for _, pk := range alpha.Received(packet.IDSetScore) {
		entries = append(entries, pk.(*packet.SetScore).Entries...)
	}
	// Shown with 5, then 7, the bonus 3, 10, and the reset.
	if len(entries) != 5 {
		t.Fatalf("%d score entries %+v, want 5", len(entries), entries)
	}
	if e := entries[0]; e.IdentityType != protocol.ScoreboardIdentityPlayer || e.EntityUniqueID != alpha.UniqueID || e.Score != 5 {
		t.Errorf("first entry %+v", e)
	}
	if e := entries[2]; e.IdentityType != protocol.ScoreboardIdentityFakePlayer || e.DisplayName != "#bonus" || e.Score != 3 {
		t.Errorf("fake entry %+v", e)
	}
	if e := entries[3]; e.Score != 10 {
		t.Errorf("after the operation %+v", e)
	}
	if e := entries[4]; e.IdentityType != protocol.ScoreboardIdentityRemove || e.ObjectiveName != "kills" || e.EntryID != entries[0].EntryID {
		t.Errorf("reset entry %+v", e)
	}
	found := false
	for _, tx := range alpha.Texts() {
		if tx.TextType == packet.TextTypeObject && strings.Contains(tx.Message, `"text":"10"`) {
			found = true
		}
	}
	if !found {
		t.Errorf("tellraw's score not sent as 10: %+v", alpha.Texts())
	}
	b := w.Host.Scoreboard()
	if _, ok := b.Identity(scoreboard.FakeKey("#bonus")); ok {
		t.Error("the fake player kept after its only objective went")
	}
}
