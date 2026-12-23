package sim_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/debug/sim"
)

// answer is one message a line is answered with; no words means they are not looked at.
type answer struct {
	key   string
	words []string
}

// key is a message by its key, and its words when they matter.
func key(k string, words ...string) answer { return answer{k, words} }

// oneOperator starts a server with one player on it, alpha, who is an operator.
func oneOperator(ctx context.Context, t *testing.T) (*sim.World, *sim.Bot) {
	t.Helper()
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
	onPlayer(ctx, t, w, alpha, func(p *player.Player) { p.SetPermission(player.PermissionOperator) })
	return w, alpha
}

// mustRun runs lines that have to work.
func mustRun(t *testing.T, p *player.Player, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if out := p.ExecuteCommand(line); out.Failed() {
			t.Fatalf("%s: %+v", line, out.Messages())
		}
	}
}

// checkAnswer runs a line and compares every message it is answered with.
func checkAnswer(t *testing.T, p *player.Player, line string, want ...answer) {
	t.Helper()
	got := p.ExecuteCommand(line).Messages()
	if !slices.EqualFunc(got, want, func(m command.Message, w answer) bool {
		return m.Text == w.key && (len(w.words) == 0 || slices.Equal(m.Params, w.words))
	}) {
		t.Errorf("%s:\ngot  %+v\nwant %+v", line, got, want)
	}
}

// TestCommandAnswers checks lines of /execute if score, /loot and /structure load whose answers were
// recorded from BDS 1.26.70, wrong ones among them: every message key, and its words where they say
// who or what was meant.
func TestCommandAnswers(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	w, alpha := oneOperator(ctx, t)

	yes := key(messagekey.CommandsExecuteTrueCondition)
	no := func(word string) answer { return key(messagekey.CommandsExecuteFalseCondition, word, "score") }
	unknown := func(who string) answer { return key(messagekey.CommandsExecuteIfUnlessScoreTargetsEmpty, who) }
	noScore := func(obj, who string) answer {
		return key(messagekey.CommandsExecuteIfUnlessScoreScoreNotFound, obj, who)
	}
	noObjective := key(messagekey.CommandsExecuteIfUnlessScoreObjectiveNotFound, "nosuch")
	notOne := key(messagekey.CommandsSelectorErrorMoreThanOne)
	syntax, loaded := key(command.KeySyntax), key(messagekey.CommandsStructureLoadSuccess, "a:b")
	looted := key(messagekey.CommandsLootSuccess)

	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		mustRun(t, p,
			"scoreboard objectives add o dummy", "scoreboard objectives add q dummy",
			`scoreboard players set "two words" o 6`, "scoreboard players set #hid o 5",
			"summon cow", "summon cow", "structure save a:b ~ ~ ~ ~1 ~1 ~1",
		)
		check := func(line string, want ...answer) {
			t.Helper()
			checkAnswer(t, p, line, want...)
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

// TestStarTarget checks a lone "*" where a command asks for players, entities or score holders, as
// recorded from BDS 1.26.70: every identity the scoreboard tracks for /scoreboard players, a name
// nobody has for all other commands, so none of them acts on anyone.
func TestStarTarget(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	w, alpha := oneOperator(ctx, t)
	nobody := key(command.KeyNoTarget)

	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		check := func(line string, want ...answer) {
			t.Helper()
			checkAnswer(t, p, line, want...)
		}
		mustRun(t, p, "scoreboard objectives add w dummy", "scoreboard players set alpha w 1",
			"scoreboard players set fake w 2", "summon cow", "summon cow")
		at := p.Position()

		for _, star := range []string{"*", `"*"`} {
			check("scoreboard players set "+star+" w 5", key(messagekey.CommandsScoreboardPlayersSetMultipleSuccess, "w", "2", "5"))
			check("scoreboard players add "+star+" w 1", key(messagekey.CommandsScoreboardPlayersAddMultipleSuccess, "1", "w", "2"))
			check("scoreboard players operation "+star+" w = "+star+" w", key(messagekey.CommandsScoreboardNoMultiWildcard))
			check("scoreboard players operation alpha w = "+star+" w", key(messagekey.CommandsScoreboardPlayersSetSuccess, "w", "alpha", "6"))
			for _, line := range []string{
				"tag * add t", "tag * remove t", "tag * list", "tp * 0 -60 0", "tp * ~ ~1 ~", "tp alpha *", "tp *",
				"tp @s 0 -60 0 facing *", "kill *", "testfor *", "effect * speed 5", "give * stick", "clear *",
				"gamemode creative *", "tell * hi", `tellraw * {"rawtext":[{"text":"hi"}]}`, "title * title hi", "xp 1 *",
				"execute as * run time query day", "execute at * run time query day", "spawnpoint *", "clearspawnpoint *",
				"enchant * sharpness 1", "damage * 1", "playsound random.pop *", "stopsound *",
				"replaceitem entity * slot.hotbar 0 stick", "ride * start_riding alpha", "event entity * minecraft:foo",
				"spreadplayers 0 0 1 10 *", "camerashake stop *", "fog * push minecraft:fog_ocean x", "hud * hide all",
			} {
				check(strings.Replace(line, "*", star, 1), nobody)
			}
			check("execute if entity "+star, key(messagekey.CommandsExecuteFalseCondition, "if", "entity"))
			check("kick "+star, nobody, key(messagekey.CommandsKickNotFound, "*"))
			check("recipe give "+star+" *", nobody, key(messagekey.CommandsGenericPlayerNotFound))
		}
		check("kill *a", key(command.KeySyntax, "kill *", "a", ""))
		check("testfor @e[name=*]", nobody)
		check("testfor @e[tag=*]", nobody)
		check("testfor @e[name=!*,c=1]", key(messagekey.CommandsTestforSuccess, "alpha"))
		check("testfor @e[name=*a]", key(command.KeySyntax, " @e[name=*", "a", "]"))
		check("execute as nobody run time query day", nobody)
		check("scoreboard players reset * w", key(messagekey.CommandsScoreboardPlayersResetscoreSuccess, "w", "alpha"),
			key(messagekey.CommandsScoreboardPlayersResetscoreSuccess, "w", "fake"))
		check("tag @e list", key(messagekey.CommandsTagListMultipleEmpty, "3"))
		if p.Position() != at {
			t.Errorf("moved from %v to %v", at, p.Position())
		}
	})
}
