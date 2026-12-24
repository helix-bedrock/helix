package sim_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// An operator runs /scoreboard: an objective shown in the sidebar reaches the client with
// the player's score by unique ID, changes follow, and the readers of scores (selectors,
// /execute if score, rawtext) see them.
func TestScoreboardCommands(t *testing.T) {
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
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDSetDisplayObjective, packet.IDSetScore, packet.IDRemoveObjective)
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
		run(p, "execute if score @s kills > \"#bonus\" kills", true)
		run(p, "execute unless score @s deaths matches 1", true)
		run(p, "execute if entity @a[scores={kills=10}]", true)
		run(p, "execute if entity @a[scores={kills=!10}]", false)
		run(p, `tellraw @s {"rawtext":[{"text":"k="},{"score":{"name":"*","objective":"kills"}}]}`, true)
		if out := run(p, "scoreboard players list", true); !slices.Equal(out.Messages()[1].Params, []string{"#bonus", "alpha"}) {
			t.Errorf("list %+v", out.Messages())
		}
		run(p, `tellraw @s {"rawtext":[{"score":{"name":"*","objective":7}}]}`, false)
		run(p, "scoreboard objectives setdisplay belowname kills", true)
		run(p, "summon minecraft:pig ~ ~ ~", true)
	})
	eventually(t, "the pig", func() bool {
		seen := false
		onPlayer(ctx, t, w, alpha, func(p *player.Player) { seen = !p.ExecuteCommand("execute if entity @e[type=pig]").Failed() })
		return seen
	})
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		run(p, "scoreboard players set @e[type=pig] kills 1", true)
		run(p, "kill @e[type=pig]", true)
		run(p, "scoreboard players reset @s kills", true)
	})
	b := w.Host.Scoreboard()
	eventually(t, "the dead pig's scores gone", func() bool {
		for _, id := range b.Identities() {
			if id.Key.Type == scoreboard.Entity {
				return false
			}
		}
		return true
	})
	onPlayer(ctx, t, w, alpha, func(p *player.Player) { run(p, "scoreboard objectives remove kills", true) })

	eventually(t, "the objective removed", func() bool { return len(alpha.Received(packet.IDRemoveObjective)) == 1 })
	shows := alpha.Received(packet.IDSetDisplayObjective)
	if len(shows) != 2 {
		t.Fatalf("%d displays, want 2", len(shows))
	}
	if d := shows[0].(*packet.SetDisplayObjective); d.DisplaySlot != "sidebar" || d.ObjectiveName != "kills" || d.DisplayName != "Kills" ||
		d.SortOrder != packet.ScoreboardSortOrderAscending {
		t.Errorf("display %+v", d)
	}
	var entries []protocol.ScoreboardEntry
	for _, pk := range alpha.Received(packet.IDSetScore) {
		entries = append(entries, pk.(*packet.SetScore).Entries...)
	}
	// Shown with 5, then 7, the bonus 3, 10, the pig's 1, alpha's reset, the pig's removal
	// once it is gone after dying, and the bonus reset as the objective goes; belowname's
	// setdisplay sends none.
	if len(entries) != 8 {
		t.Fatalf("%d score entries %+v, want 8", len(entries), entries)
	}
	if e := entries[6]; e.IdentityType != protocol.ScoreboardIdentityRemove || e.EntryID != entries[4].EntryID {
		t.Errorf("pig removal %+v", e)
	}
	if e := entries[7]; e.IdentityType != protocol.ScoreboardIdentityRemove || e.EntryID != entries[2].EntryID {
		t.Errorf("bonus reset on removal %+v", e)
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
	if e := entries[4]; e.IdentityType != protocol.ScoreboardIdentityEntity || e.Score != 1 {
		t.Errorf("pig entry %+v", e)
	}
	if e := entries[5]; e.IdentityType != protocol.ScoreboardIdentityRemove || e.ObjectiveName != "kills" || e.EntryID != entries[0].EntryID {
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
	if _, ok := b.Identity(scoreboard.FakeKey("#bonus")); ok {
		t.Error("the fake player kept after its only objective went")
	}
}

// A plugin changes the world's scoreboard straight from code, then gives one player a
// scoreboard of its own and takes it back; only that player sees its board.
func TestScoreboardPlugin(t *testing.T) {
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
	ids := []uint32{packet.IDSetDisplayObjective, packet.IDSetScore, packet.IDRemoveObjective}
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, ids...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	world := w.Host.Scoreboard()
	if err := world.AddObjective("coins", "Coins", scoreboard.Criteria); err != nil {
		t.Fatal(err)
	}
	// A fake player with a joining player's name becomes that player, scores and all.
	if err := world.SetScore("coins", scoreboard.FakeKey("beta"), 4); err != nil {
		t.Fatal(err)
	}
	beta, err := sim.NewBot(ctx, w.Memory, "beta", 2, &lat, ids...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = beta.Close() }()
	onPlayer(ctx, t, w, beta, func(*player.Player) {})
	if v, ok := world.Score("coins", scoreboard.PlayerKey(beta.UniqueID)); !ok || v != 4 {
		t.Errorf("beta's claimed score %d, %v; want 4", v, ok)
	}
	if err := world.SetDisplay(scoreboard.List, "coins", scoreboard.Descending); err != nil {
		t.Fatal(err)
	}
	if err := world.SetScore("coins", scoreboard.PlayerKey(alpha.UniqueID), 12); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the world's board on both", func() bool {
		return len(alpha.Received(packet.IDSetScore)) == 2 && len(beta.Received(packet.IDSetScore)) == 2
	})
	if e := alpha.Received(packet.IDSetScore)[0].(*packet.SetScore).Entries; len(e) != 1 || e[0].IdentityType != protocol.ScoreboardIdentityPlayer || e[0].EntityUniqueID != beta.UniqueID {
		t.Errorf("shown with %+v, want beta's claimed score", e)
	}

	own := scoreboard.New()
	if err := own.AddObjective("quest", "Quest", scoreboard.Criteria); err != nil {
		t.Fatal(err)
	}
	if err := own.SetDisplay(scoreboard.Sidebar, "quest", scoreboard.Ascending); err != nil {
		t.Fatal(err)
	}
	onPlayer(ctx, t, w, alpha, func(p *player.Player) { p.SetScoreboard(own) })
	if err := own.SetScore("quest", scoreboard.FakeKey("Step 1"), 1); err != nil {
		t.Fatal(err)
	}
	if err := world.SetScore("coins", scoreboard.PlayerKey(alpha.UniqueID), 13); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the world's change on beta", func() bool { return len(beta.Received(packet.IDSetScore)) == 3 })
	eventually(t, "alpha's own board", func() bool { return len(alpha.Received(packet.IDSetScore)) == 3 })
	if got := alpha.Received(packet.IDRemoveObjective); len(got) != 1 || got[0].(*packet.RemoveObjective).ObjectiveName != "coins" {
		t.Errorf("alpha's world board taken off as %+v", got)
	}
	if e := alpha.Received(packet.IDSetScore)[2].(*packet.SetScore).Entries[0]; e.DisplayName != "Step 1" || e.ObjectiveName != "quest" {
		t.Errorf("alpha got %+v, want its own quest line", e)
	}
	onPlayer(ctx, t, w, alpha, func(p *player.Player) { p.SetScoreboard(nil) })
	eventually(t, "the world's board back", func() bool { return len(alpha.Received(packet.IDSetScore)) == 4 })
	if e := alpha.Received(packet.IDSetScore)[3].(*packet.SetScore).Entries; len(e) != 2 || e[1].Score != 13 {
		t.Errorf("back on the world's board with %+v, want 13", e)
	}
	if len(beta.Received(packet.IDRemoveObjective)) != 0 {
		t.Error("beta lost its board")
	}
}

// The belowname slot writes "<score> <display name>" under the player's name tag and
// clears it as BDS does; the sidebar and list leave out fake players named "#...", and
// the list leaves out entities.
func TestScoreboardBelowNameAndHidden(t *testing.T) {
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
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDSetActorData, packet.IDSetScore)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	run := func(p *player.Player, line string) *command.Output {
		t.Helper()
		out := p.ExecuteCommand(line)
		if out.Failed() {
			t.Errorf("%s: %+v", line, out.Messages())
		}
		return out
	}
	score := func() any { v, _ := actorData(alpha, alpha.RuntimeID, protocol.EntityDataKeyScore); return v }
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		p.SetPermission(player.PermissionOperator)
		run(p, "scoreboard objectives add k dummy Kills")
		run(p, "scoreboard players set alpha k 5")
		run(p, "scoreboard players set #hidden k 1")
		run(p, "scoreboard players set shown k 2")
		run(p, "scoreboard objectives setdisplay belowname k")
	})
	eventually(t, "the belowname line", func() bool { return score() == "5 Kills" })
	onPlayer(ctx, t, w, alpha, func(p *player.Player) { run(p, "scoreboard players add @s k 1") })
	eventually(t, "the changed line", func() bool { return score() == "6 Kills" })
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		if out := run(p, "scoreboard players list *"); len(out.Messages()) != 6 || out.Successes() != 3 {
			t.Errorf("list * %+v", out.Messages())
		}
		run(p, "scoreboard players reset @s k")
	})
	eventually(t, "the line cleared", func() bool { return score() == "" })

	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		run(p, `tellraw @s {"rawtext":[{"score":{"name":"*","objective":"k"}}]}`)
		if out := run(p, "scoreboard players random shown k 1 5"); out.Messages()[0].Text != "commands.scoreboard.players.set.success" {
			t.Errorf("random on one %+v", out.Messages())
		}
		if out := run(p, "scoreboard players random * k 1 5"); out.Messages()[0].Text != "commands.scoreboard.players.operation.success" {
			t.Errorf("random on many %+v", out.Messages())
		}
		if out := p.ExecuteCommand("execute if entity @a[scores={k=x}]"); len(out.Messages()) != 1 || out.Messages()[0].Params[1] != "x" {
			t.Errorf("bad scores %+v", out.Messages())
		}
		if out := p.ExecuteCommand("execute unless score @s k matches 1"); out.Failed() || out.Messages()[0].Text != "commands.execute.ifUnlessScore.targets.empty" {
			t.Errorf("unless without a score %+v", out.Messages())
		}
		run(p, `tellraw @s {"rawtext":[{"text":"scores sent"}]}`)
	})
	heard := func(text string) func() bool {
		return func() bool {
			return slices.ContainsFunc(alpha.Texts(), func(tx packet.Text) bool { return strings.Contains(tx.Message, text) })
		}
	}
	eventually(t, "the unresolved star score", heard(`{"score":{"name":"*","objective":"k"}}`))
	// The scores set above are sent one by one, after that text: the sidebar's come next only
	// once all of them are here.
	eventually(t, "the scores set before", heard("scores sent"))

	before := len(alpha.Received(packet.IDSetScore))
	onPlayer(ctx, t, w, alpha, func(p *player.Player) { run(p, "scoreboard objectives setdisplay sidebar k") })
	eventually(t, "the sidebar scores", func() bool { return len(alpha.Received(packet.IDSetScore)) > before })
	got := alpha.Received(packet.IDSetScore)[before].(*packet.SetScore)
	if len(got.Entries) != 1 || got.Entries[0].DisplayName != "shown" {
		t.Errorf("sidebar entries %+v, want only the fake player not named #...", got.Entries)
	}
}
