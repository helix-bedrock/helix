package sim_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/protocol/packet"
)

// commandCase is a command line and the answer BDS 1.26.70 gave it: + or -, then the key
// without "commands." and its parameters, one per message. A line with no answer is only set-up.
type commandCase struct{ line, want string }

// silent is the want of a line BDS answers with no command output at all.
const silent = "silent"

// markCommand is a line sent for its answer alone, which starts with markAnswer whether the world's cheats
// are on or off.
const (
	markCommand = "list"
	markAnswer  = "+players.list "
)

// until before a want sends the line again until its answer is that, for one that tells what the
// world does in its own time.
const until = "until "

// runCommandCases joins an operator called Probe and runs the cases in order.
func runCommandCases(t *testing.T, cases []commandCase) {
	t.Helper()
	runCommandCasesOn(t, cases, func(*sim.World) {})
}

// runCommandCasesOn is runCommandCases with set-up of the world once the operator is online.
func runCommandCasesOn(t *testing.T, cases []commandCase, setUp func(w *sim.World)) {
	t.Helper()
	runCommandCasesKeeping(t, cases, setUp, 0)
}

// runCommandCasesKeeping is runCommandCasesOn that returns the packets with an ID the operator
// got, up to a second after the last line; none for ID 0.
func runCommandCasesKeeping(t *testing.T, cases []commandCase, setUp func(w *sim.World), id uint32) []packet.Packet {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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
	return runCommandCasesWith(ctx, t, w, cases, setUp, id)
}

// runCommandCasesIn is runCommandCases on a server that runs already, once nobody is on it any more.
func runCommandCasesIn(t *testing.T, w *sim.World, cases []commandCase) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	runCommandCasesWith(ctx, t, w, cases, func(*sim.World) {}, 0)
}

// makeOperator makes the player Probe an operator.
func makeOperator(w *sim.World) {
	p, _ := w.Host.FindName("Probe")
	done := make(chan struct{})
	p.Run(func(p *player.Player) { p.SetPermission(player.PermissionOperator); close(done) })
	<-done
}

// runCommandCasesWith is runCommandCasesKeeping on the server w.
func runCommandCasesWith(ctx context.Context, t *testing.T, w *sim.World, cases []commandCase, setUp func(w *sim.World), id uint32) []packet.Packet {
	t.Helper()
	eventually(t, "everyone who left to be gone", func() bool { return len(w.Server.Players()) == 0 })
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDCommandOutput, id)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player online", func() bool { return len(w.Server.Players()) == 1 })
	makeOperator(w)
	setUp(w)
	answers := 0
	next := func(line string) string { // the next answer, waited for
		t.Helper()
		var o *packet.CommandOutput
		eventually(t, "the answer to "+line, func() bool {
			got := b.Received(packet.IDCommandOutput)
			if len(got) <= answers {
				return false
			}
			o, _ = got[answers].(*packet.CommandOutput)
			return o != nil
		})
		answers++
		return sentAnswer(o)
	}
	giveUp := time.Now().Add(testwait.Limit) // for a line sent until its answer comes
	for i := 0; i < len(cases); i++ {
		c := cases[i]
		want, again := strings.CutPrefix(c.want, until)
		time.Sleep(250 * time.Millisecond) // a player earns a command every 4 ticks
		if err := b.Send(&packet.CommandRequest{CommandLine: c.line}); err != nil {
			t.Fatal(err)
		}
		if c.want == silent {
			// Answers come in the order of the lines, so the next one is that of the marking line, and
			// then the line before it ran.
			if err := b.Send(&packet.CommandRequest{CommandLine: markCommand}); err != nil {
				t.Fatal(err)
			}
			if got := next(c.line); !strings.HasPrefix(got, markAnswer) {
				t.Errorf("/%s was answered: %s", c.line, got)
				next(markCommand)
			}
			continue
		}
		got := next(c.line)
		if again && got != want && time.Now().Before(giveUp) {
			i--
			continue
		}
		giveUp = time.Now().Add(testwait.Limit)
		if want != "" && got != want {
			t.Errorf("/%s\n got %s\nwant %s", c.line, got, want)
		}
	}
	if id == 0 {
		return nil
	}
	time.Sleep(time.Second)
	return b.Received(id)
}

// TestCommands runs the tests of commands that leave nothing behind another minds, one after the other on one server, each
// with a new player, and with the blocks and entities of the one before cleared away. The last ones change the world's rules.
func TestCommands(t *testing.T) {
	t.Parallel()
	w, err := sim.Start(t.Context(), sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, c := range []struct {
		name string
		run  func(t *testing.T, w *sim.World)
	}{
		{"TagCommand", tagCommand},
		{"EnchantCommand", enchantCommand},
		{"ReplaceItemCommand", replaceItemCommand},
		{"PlayerCommands", playerCommands},
		{"CommandTorch", commandTorch},
		{"BlockCommands", blockCommands},
		{"DamageCommand", damageCommand},
		{"SpawnPointCommands", spawnPointCommands},
		{"MobEventCommand", mobEventCommand},
		{"GameRuleCommands", gameRuleCommands},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, w) })
		w.Server.RunCommandAndWait("kill @e[type=!player]")
		w.Server.RunCommandAndWait("fill -5 88 -5 25 106 25 air")
	}
}

// sentAnswer is the answer a player was sent, as commandCase.want writes it.
func sentAnswer(o *packet.CommandOutput) string {
	list := make([]command.Message, 0, len(o.OutputMessages))
	for _, m := range o.OutputMessages {
		list = append(list, command.Message{Text: m.Message, Success: m.Success, Params: m.Parameters})
	}
	return answerText(list)
}

// blockCommands runs /setblock, /fill, /clone and the testfor commands against the answers
// a running BDS gave (block names as Helix writes them).
func blockCommands(t *testing.T, w *sim.World) {
	t.Helper()
	runCommandCasesIn(t, w, []commandCase{
		{"tp @s 0 100 0", ""},
		{"setblock 5 100 5 stone", `+setblock.success`},
		{"setblock 5 100 5 stone", `-setblock.noChange`},
		{"setblock 5 100 5 dirt keep", `-setblock.noChange`},
		{"setblock 5 100 5 minecraft:dirt destroy", `+setblock.success`},
		{"setblock 5 100 5 air destroy", `+setblock.success`},
		{"setblock 5 100 5 air", `-setblock.noChange`},
		{"setblock 5 400 5 stone", `-setblock.noChange`},
		{"setblock 50000 0 5 stone", `-setblock.outOfWorld`},
		{"setblock 5 100 5 nosuchblock", `-generic.syntax ["k 5 100 5 " "nosuchblock" ""]`},
		{`setblock 5 100 5 oak_log ["pillar_axis"="x"]`, `+setblock.success`},
		{`testforblock 5 100 5 oak_log ["pillar_axis"="x"]`, `+testforblock.success ["5" "100" "5"]`},
		{`testforblock 5 100 5 oak_log ["pillar_axis"="y"]`, `-testforblock.failed.data ["5" "100" "5"]`},
		{`testforblock 5 100 5 oak_log`, `+testforblock.success ["5" "100" "5"]`},
		{`testforblock 5 100 5 stone`, `-testforblock.failed.tile ["5" "100" "5" "%tile.log.oak.name" "%tile.stone.stone.name"]`},
		{`setblock 5 100 5 oak_log ["pillar_axis"="q"]`, `-blockstate.valueError ["pillar_axis" "minecraft:oak_log"]`},
		{`setblock 5 100 5 oak_log ["nosuch"="x"]`, `-blockstate.stateError ["nosuch" "minecraft:oak_log"]`},
		{`setblock 5 100 5 oak_log ["pillar_axis"=true]`, `-blockstate.valueError ["pillar_axis" "minecraft:oak_log"]`},
		{`setblock 5 100 5 oak_stairs ["upside_down_bit"=true,"weirdo_direction"=2]`, `+setblock.success`},
		{`testforblock 5 100 5 oak_stairs ["weirdo_direction"=2]`, `+testforblock.success ["5" "100" "5"]`},
		{"setblock 9 100 5 torch", `+setblock.success`},
		{"testforblock 9 100 5 air", `+testforblock.success ["9" "100" "5"]`},
		{"setblock 9 100 5 lever", `+setblock.success`},
		{"testforblock 9 100 5 lever", `+testforblock.success ["9" "100" "5"]`},
		{"setblock 9 100 5 stone_button", `+setblock.success`},
		{"testforblock 9 100 5 air", `+testforblock.success ["9" "100" "5"]`},
		{"setblock 20 100 5 grass_block", `+setblock.success`},
		{"setblock 20 101 5 wheat", `+setblock.success`},
		{"testforblock 20 101 5 wheat", `+testforblock.success ["20" "101" "5"]`},
		{"setblock 9 100 5 wooden_door", `+setblock.success`},
		{"testforblock 9 101 5 wooden_door", `+testforblock.success ["9" "101" "5"]`},
		{"fill 5 100 5 7 102 7 stone", `+fill.success ["27"]`},
		{"fill 5 100 5 7 102 7 stone", `-fill.success ["0"]`},
		{"fill 5 100 5 7 102 7 glass hollow", `+fill.success ["27"]`},
		{"fill 5 100 5 7 102 7 dirt outline", `+fill.success ["26"]`},
		{"fill 5 100 5 7 102 7 stone replace dirt", `+fill.success ["26"]`},
		{"fill 5 100 5 7 102 7 gold_block keep", `+fill.success ["1"]`},
		{"fill 5 100 5 7 102 7 dirt destroy", `+fill.success ["27"]`},
		{"fill 0 100 0 40 140 40 stone", `-fill.tooManyBlocks ["68921" "32768"]`},
		{"fill 5 310 5 5 330 5 stone", `-fill.outOfWorld`},
		{`fill 5 100 5 7 102 7 oak_log ["pillar_axis"="x"]`, `+fill.success ["27"]`},
		{`fill 5 100 5 7 102 7 stone replace oak_log ["pillar_axis"="y"]`, `-fill.success ["0"]`},
		{"fill 5 100 5 7 102 7 stone replace oak_log", `+fill.success ["27"]`},
		{"clone 5 100 5 7 102 7 10 100 10", `+clone.success ["27"]`},
		{"clone 5 100 5 7 102 7 6 100 6", `-clone.noOverlap`},
		{"clone 5 100 5 7 102 7 15 100 5 filtered normal gold_block", `-clone.failed`},
		{"clone 5 100 5 7 102 7 15 319 5", `-generic.outOfWorld`},
		{"testforblocks 5 100 5 7 102 7 10 100 10", `+compare.success ["27"]`},
		{"clone 5 100 5 7 102 7 6 100 6 masked move", `+clone.success ["27"]`},
		{"testforblock 5 100 5 air", `+testforblock.success ["5" "100" "5"]`},
		{"testforblock 8 102 8 stone", `+testforblock.success ["8" "102" "8"]`},
		{"testforblocks 5 100 5 7 102 7 10 100 10", `-compare.failed`},
		{"setblock 1 100 1 chest", `+setblock.success`},
		{"clone 1 100 1 1 100 1 2 100 1 replace move", `+clone.success ["1"]`},
		{"testforblock 2 100 1 chest", `+testforblock.success ["2" "100" "1"]`},
		{"testfor @s", `+testfor.success ["Probe"]`},
		{"testfor @e[type=cow]", `-generic.noTargetMatch`},
		{"execute positioned 1 100 1 run setblock ~~~ gold_block", `+setblock.success`},
		{"testforblock 1 100 1 gold_block", `+testforblock.success ["1" "100" "1"]`},
	})
}

// gameRuleCommands runs /gamerule and /daylock against the answers a running BDS gave.
func gameRuleCommands(t *testing.T, w *sim.World) {
	t.Helper()
	runCommandCasesIn(t, w, []commandCase{
		{"gamerule keepinventory", `+keepinventory = false`},
		{"gamerule keepinventory true", `+gamerule.success ["keepinventory" "true"]`},
		{"gamerule KeepInventory", `+KeepInventory = true`},
		{"gamerule randomtickspeed", `+randomtickspeed = 1`},
		{"gamerule randomtickspeed 5", `+gamerule.success ["randomtickspeed" "5"]`},
		{"gamerule randomtickspeed -1", `-generic.num.tooSmall ["-1" "0"]`},
		{"gamerule randomtickspeed 5000", `-generic.num.tooBig ["5000" "4096"]`},
		{"gamerule maxcommandchainlength -5", `+gamerule.success ["maxcommandchainlength" "-5"]`},
		{"gamerule functioncommandlimit 10001", `-generic.num.tooBig ["10001" "10000"]`},
		{"gamerule spawnradius 129", `-generic.num.tooBig ["129" "128"]`},
		{"gamerule playerssleepingpercentage 200", `+gamerule.success ["playerssleepingpercentage" "200"]`},
		{"gamerule playerwaypoints everyone", `+gamerule.success ["playerwaypoints" "everyone"]`},
		{"gamerule playerwaypoints", `-generic.syntax ["rwaypoints" "" ""]`},
		{"gamerule keepinventory 5", `-generic.syntax ["inventory " "5" ""]`},
		{"gamerule nosuchrule true", `-generic.syntax ["gamerule " "nosuchrule" " true"]`},
		{"gamerule locatorbar", `-generic.syntax ["gamerule " "locatorbar" ""]`},
		{"gamerule sendcommandfeedback false", silent},
		{"gamerule keepinventory", silent},
		{"nosuchcommand a b", `-generic.syntax ["" "nosuchcommand" " a b"]`},
		{"gamerule sendcommandfeedback true", `+gamerule.success ["sendcommandfeedback" "true"]`},
		{"daylock", silent},
		{"gamerule dodaylightcycle", `+dodaylightcycle = false`},
		{"time query daytime", `+time.query.daytime ["6000"]`},
	})
}

// tagCommand runs /tag and the selector argument tag= against the answers a running BDS
// gave (entity names as Helix writes them).
func tagCommand(t *testing.T, w *sim.World) {
	t.Helper()
	runCommandCasesIn(t, w, []commandCase{
		{"tag @s list", `+tag.list.single.empty ["Probe"]`},
		{"tag @s add alpha", `+tag.add.success.single ["alpha" "Probe"]`},
		{"tag @s add alpha", `-tag.add.failed`},
		{`tag @s add "two words"`, `+tag.add.success.single ["two words" "Probe"]`},
		{"tag @s list", `+tag.list.single.success ["Probe" "2" "§atwo words§r, §aalpha§r"]`},
		{"tag @s remove nope", `-tag.remove.failed`},
		{"testfor @s[tag=alpha]", `+testfor.success ["Probe"]`},
		{`testfor @s[tag="two words",tag=alpha]`, `+testfor.success ["Probe"]`},
		{`testfor @s[tag=alpha,tag=!"two words"]`, `-generic.noTargetMatch`},
		{"testfor @s[tag=Alpha]", `-generic.noTargetMatch`},
		{"testfor @s[tag=]", `-generic.noTargetMatch`},
		{"testfor @s[tag=!]", `+testfor.success ["Probe"]`},
		{"tag @s remove alpha", `+tag.remove.success.single ["alpha" "Probe"]`},
		{`tag @s remove "two words"`, `+tag.remove.success.single ["two words" "Probe"]`},
		{"testfor @s[tag=]", `+testfor.success ["Probe"]`},
		{"tag nobody add x", `-generic.noTargetMatch`},
		{"tag * add x", `-generic.noTargetMatch`},
		{"kill @e[type=!player]", ""},
		{"tp @s 0 120 0", ""},
		{"summon armor_stand 1 120 0", ""},
		{"summon armor_stand 2 120 0", ""},
		{"tag @e[type=armor_stand] add herd", `+tag.add.success.multiple ["herd" "2"]`},
		{"tag @e[tag=herd] list", `+tag.list.multiple.success ["2" "1" "§aherd§r"]`},
		{"tag @e[tag=herd] remove herd", `+tag.remove.success.multiple ["herd" "2"]`},
		{"tag @e[type=armor_stand] list", `+tag.list.multiple.empty ["2"]`},
	})
}

// playerCommands runs the commands that show, tell or play something to players, and /xp,
// against the answers a running BDS gave.
func playerCommands(t *testing.T, w *sim.World) {
	t.Helper()
	runCommandCasesIn(t, w, []commandCase{
		{"tp @s 0 100 0", ""},
		{"title @s clear", `+title.success ["Probe"]`},
		{"title @s title a @s b", `+title.success ["Probe"]`},
		{"title @s times -1 2 3", `+title.success ["Probe"]`},
		{"title @s times a b c", `-generic.syntax [" @s times " "a" " b c"]`},
		{"title nobody title x", `-generic.noTargetMatch`},
		{"say hi @s", silent},
		{"say", `-generic.invalidMessage`},
		{"me waves", silent},
		{"me", `-generic.invalidMessage`},
		{"list", `+players.list ["1" "10000"] | +players.list.names ["Probe"]`},
		{"list extra", `-generic.syntax ["list " "extra" ""]`},
		{"playsound random.orb", `+playsound.success.single ["random.orb" "Probe"]`},
		{"playsound random.orb @s 14 100 0", `+playsound.success.single ["random.orb" "Probe"]`},
		{"playsound random.orb @s 17 100 0", `-playsound.failed`},
		{"playsound random.orb @s 25 100 0 2", `+playsound.success.single ["random.orb" "Probe"]`},
		{"playsound random.orb @s 100 100 100 1 1 0.5", `+playsound.success.single ["random.orb" "Probe"]`},
		{"playsound random.orb nobody", `-generic.noTargetMatch`},
		{"stopsound @s", `+stopsound.success.all`},
		{"stopsound @s random.orb", `+stopsound.success ["random.orb"]`},
		{"hud @s hide health", `+hud.success`},
		{"hud @s reset", `+hud.success`},
		{"hud @s vanish", `-generic.syntax ["hud @s " "vanish" ""]`},
		{"camerashake add @s 2 1 rotational", `+screenshake.success ["Probe"]`},
		{"camerashake add @s 5 1", `-generic.num.tooBig ["5.00" "4.00"]`},
		{"camerashake add @s 1 0", `-generic.num.tooSmall ["0.00" "0.01"]`},
		{"camerashake stop", `+screenshake.successStop ["Probe"]`},
		{"playanimation @s a b 1.5 c d", `+playanimation.success`},
		{"xp 10", `+xp.success ["10" "Probe"]`},
		{"xp 5L", `+xp.success.levels ["5" "Probe"]`},
		{"xp -2L", `+xp.success.negative.levels ["2" "Probe"]`},
		{"xp -5", `-xp.failure.widthdrawXp`},
		{"xp 1.5", `-generic.syntax ["xp " "1.5" ""]`},
		{"xp -100L", `+xp.success.negative.levels ["100" "Probe"]`},
		{"testfor @s[lm=1]", `-generic.noTargetMatch`},
		{"kill @e[type=!player]", ""},
		{"summon armor_stand 1 100 0", ""},
		{"xp 5 @e", `-generic.targetNotPlayer`},
		{"kick nobody", `-generic.noTargetMatch | -kick.not.found ["nobody"]`},
		{"kick @e", `-generic.targetNotPlayer`},
	})
}

// enchantCommand runs /enchant against the answers a running BDS gave.
func enchantCommand(t *testing.T, w *sim.World) {
	t.Helper()
	runCommandCasesIn(t, w, []commandCase{
		{"clear @s", ""},
		{"enchant @s sharpness 1", `-enchant.noItem ["Probe"]`},
		{"enchant @s sharpness 9", `-generic.num.tooBig ["9" "5"] | -enchant.invalidLevel ["%enchantment.damage.all" "9"]`},
		{"give @s diamond_sword", ""},
		{"enchant @s sharpness 0", `-generic.num.tooSmall ["0" "1"] | -enchant.invalidLevel ["%enchantment.damage.all" "0"]`},
		{"enchant @s sharpness 3", `+enchant.success ["Probe"]`},
		{"enchant @s sharpness 2", `-enchant.cantEnchant ["Probe"]`},
		{"enchant @s sharpness 3", `-enchant.cantEnchant ["Probe"]`},
		{"enchant @s smite 1", `-enchant.cantEnchant ["Probe"]`},
		{"enchant @s 12 2", `+enchant.success ["Probe"]`},
		{"enchant @s unbreaking", `+enchant.success ["Probe"]`},
		{"enchant @s 200 99", `-enchant.notFound ["200"]`},
		{"enchant @s -1 1", `-enchant.notFound ["255"]`},
		{"enchant @s nosuch 1", `-generic.syntax ["nchant @s " "nosuch" " 1"]`},
		{"clear @s", ""},
		{"give @s book", ""},
		{"enchant @s sharpness 1", `+enchant.success ["Probe"]`},
		{"xp 5L", `+xp.success.levels ["5" "Probe"]`},
		{"xp -2L", `+xp.success.negative.levels ["2" "Probe"]`},
		{"xp 10", `+xp.success ["10" "Probe"]`},
	})
}
