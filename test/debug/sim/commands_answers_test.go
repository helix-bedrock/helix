package sim_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/debug/sim"
)

// TestCommandAnswers checks lines of /execute if score, /loot and /structure load whose answers were
// recorded from BDS 1.26.70, wrong ones among them: every message key, and its words where they say
// who or what was meant.
func TestCommandAnswers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{Dir: t.TempDir()}, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = alpha.Close() })

	// told is one message a line is answered with; no words means they are not looked at.
	type told struct {
		key   string
		words []string
	}
	key := func(k string, words ...string) told { return told{k, words} }
	yes := key(messagekey.CommandsExecuteTrueCondition)
	no := func(word string) told { return key(messagekey.CommandsExecuteFalseCondition, word, "score") }
	unknown := func(who string) told { return key(messagekey.CommandsExecuteIfUnlessScoreTargetsEmpty, who) }
	noScore := func(obj, who string) told {
		return key(messagekey.CommandsExecuteIfUnlessScoreScoreNotFound, obj, who)
	}
	noObjective := key(messagekey.CommandsExecuteIfUnlessScoreObjectiveNotFound, "nosuch")
	notOne := key(messagekey.CommandsSelectorErrorMoreThanOne)
	syntax, loaded := key(command.KeySyntax), key(messagekey.CommandsStructureLoadSuccess, "a:b")
	looted := key(messagekey.CommandsLootSuccess)

	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		p.SetPermission(player.PermissionOperator)
		for _, line := range []string{
			"scoreboard objectives add o dummy", "scoreboard objectives add q dummy",
			`scoreboard players set "two words" o 6`, "scoreboard players set #hid o 5",
			"summon cow", "summon cow", "structure save a:b ~ ~ ~ ~1 ~1 ~1",
		} {
			if out := p.ExecuteCommand(line); out.Failed() {
				t.Fatalf("%s: %+v", line, out.Messages())
			}
		}
		check := func(line string, want ...told) {
			t.Helper()
			got := p.ExecuteCommand(line).Messages()
			if !slices.EqualFunc(got, want, func(m command.Message, w told) bool {
				return m.Text == w.key && (len(w.words) == 0 || slices.Equal(m.Params, w.words))
			}) {
				t.Errorf("%s:\ngot  %+v\nwant %+v", line, got, want)
			}
		}
		check(`execute if score "two words" o matches 6`, yes)
		check(`execute if score "two words" o matches !6`, no("if"))
		check(`execute if score "two words" o > "#hid" o`, yes)
		check("execute if score #hid o matches 5", syntax)
		check("execute if score nobody o matches 6", unknown("nobody"), no("if"))
		check("execute unless score nobody nosuch matches 6", unknown("nobody"), yes)
		check("execute unless score * o matches 6", unknown("*"), yes)
		check("execute if score @s nosuch matches 6", unknown("alpha"), no("if"))
		check("execute if score @e[type=cow,c=1] o matches 6", unknown(""), no("if"))
		check(`execute if score "two words" nosuch matches 6`, noObjective, no("if"))
		check(`execute if score "two words" q = "#hid" nosuch`, noScore("q", "two words"), noObjective, no("if"))
		check(`execute if score "two words" q = nobody q`, noScore("q", "two words"), unknown("nobody"), no("if"))
		check("execute unless score @e[type=cow] o matches 6",
			key(messagekey.CommandsExecuteIfUnlessScoreTargetsTooMany, "2"), notOne, no("unless"))
		check("execute unless score @a[name=x] o matches 6", key(command.KeyNoTarget), notOne, no("unless"))

		check("structure load a:b ~ ~5 ~ 0_degrees none true true false 50", loaded)
		check("structure load a:b ~ ~5 ~ 90_degrees none layer_by_layer 1 true true false 50 seed", loaded)
		check("structure load a:b ~ ~5 ~ 0_degrees none true true 50", syntax)
		check("structure load a:b ~ ~5 ~ 0_degrees none layer_by_layer 1 true true 50", syntax)
		check("structure load a:b ~ ~5 ~ true", syntax)

		check("loot spawn ~ ~ ~ mine ~ ~-1 ~ mainhand", looted)
		check("loot spawn ~ ~ ~ mine ~ ~-1 ~ nosuchtool", looted)
		check(`loot spawn ~ ~ ~ loot "chests/simple_dungeon" minecraft:diamond_pickaxe`, looted)
	})
}
