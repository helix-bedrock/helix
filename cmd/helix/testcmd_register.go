package main

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/helix-bedrock/helix/game/daytime"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol/packet"
)

// testOwner is who the test commands are registered for.
const testOwner = "testcmds"

// testRun is a test command's body: the player and the words after the command.
type testRun func(p *player.Player, args []string) string

// testForm is one way to call a test command: its arguments, which the client suggests.
type testForm []command.Arg

// form is a testForm.
func form(args ...command.Arg) testForm { return args }

// number, decimal and word are an argument of the kind.
func number(name string) command.Arg  { return command.Param(name, int32(0)) }
func decimal(name string) command.Arg { return command.Param(name, float32(0)) }
func word(name string) command.Arg    { return command.Param(name, "") }

// testCommand is a stand-in command: run gets the words of whichever form was typed. perm is
// the command level a player needs to see and run it (command.Any for everyone,
// command.GameDirectors for operators only): the command manager leaves it out of the list a
// player below it gets and answers it as an unknown command, as BDS does for its op commands.
// Test commands change what players have, so they are cheats.
func testCommand(name, description string, perm command.Permission, forms []testForm, run testRun) (*command.Command, error) {
	b := command.NewBuilder(name, description).Permission(perm).Cheat()
	if len(forms) == 0 {
		forms = []testForm{nil}
	}
	for _, f := range forms {
		b.Overload(func(src command.Source, a command.Args, out *command.Output) {
			p, ok := player.SourcePlayer(src)
			if !ok {
				out.Error("Only players can run this.")
				return
			}
			var words []string
			for _, arg := range f {
				switch v, ok := a[arg.Name()]; {
				case arg.IsLiteral():
					words = append(words, arg.Name())
				case ok:
					words = append(words, fmt.Sprint(v))
				}
			}
			if msg := run(p, words); msg != "" {
				out.Print(msg)
			}
		}, f...)
	}
	return b.Build()
}

// registerTestCommands puts the stand-in commands on the command manager.
func registerTestCommands(setup *player.Setup, srv *atomic.Pointer[helix.Server], settings func(*player.Player) *itemTestDrops, chestMode, chestNames *atomic.Int32, flags *chestTestFlags) error {
	var smithStart atomic.Pointer[packet.CraftingData]
	// visits are the structures /tpstructure sent each player to, for its "next".
	var visits tpVisits
	registry := func() bool { return srv.Load() != nil }
	start := func() *packet.CraftingData {
		reg := srv.Load().Registry()
		smithStart.CompareAndSwap(nil, reg.Crafting.Packet())
		return smithStart.Load()
	}
	gameMode := func(p *player.Player, args []string) string {
		if mode, ok := testModes[strings.ToLower(args[0])]; ok {
			p.SetGameMode(mode)
			return "Game mode set."
		}
		return "Unknown game mode " + args[0]
	}
	chest := func(_ *player.Player, args []string) string {
		switch args[0] {
		case "refuse":
			chestMode.Store(chestTestRefuse)
		case "rewrite":
			chestMode.Store(chestTestRewrite)
		case "name":
			chestNames.Store(1)
		case "price":
			flags.price.Store(true)
		case "noopen":
			flags.noOpen.Store(true)
		case "nobang":
			flags.noBang.Store(true)
		case "playersonly":
			flags.playersOnly.Store(true)
		default:
			chestMode.Store(chestTestOff)
			flags.noOpen.Store(false)
			flags.noBang.Store(false)
			flags.playersOnly.Store(false)
			flags.price.Store(false)
		}
		return "/chesttest " + args[0]
	}
	// entry is one test command: its name and description, its forms and its body.
	type entry struct {
		name, description string
		forms             []testForm
		run               testRun
	}
	entries := []entry{
		{"gamemode", "Sets your game mode (test stand-in).", []testForm{form(command.Choice("mode", testModeNames...))}, gameMode},
		{"gm", "Sets your game mode (test stand-in).", []testForm{form(command.Choice("mode", testModeNames...))}, gameMode},
		{itemTestCommand, "Tests the item API: private, life, server, timer, off.", []testForm{form(command.Choice("action", "private", "timer", "off")), form(command.Choice("set", "life", "server"), command.Choice("time", "forever", "default")), form(command.Choice("set", "life", "server"), number("seconds"))}, func(p *player.Player, args []string) string {
			return itemTest(settings(p), srv, args)
		}},
		{chestTestCommand, "Tests the container and explosion API.", []testForm{form(command.Choice("action", chestTestActions...))}, func(p *player.Player, args []string) string {
			msg := chest(p, args)
			p.RefreshItems()
			return msg
		}},
		{smithTestCommand, "Tests the smithing API: clear, remove, change, reset.", []testForm{form(command.Choice("action", smithTestActions...))}, func(_ *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return smithTest(srv.Load().Registry(), start(), args[0])
		}},
		{recipeTestCommand, "Tests the recipe API.", []testForm{form(command.Choice("action", recipeTestActions...), command.Opt("item", command.Item("")))}, func(p *player.Player, args []string) string {
			if msg, ok := recipeTestPlayer(p, args[0], recipeTestItem(args[1:])); ok {
				return msg
			}
			if !registry() {
				return ""
			}
			server := srv.Load()
			if args[0] == "reset" {
				for _, o := range server.Players() {
					o.EditRecipes(func(r *player.PlayerRecipes) { r.Reset() })
				}
			}
			return recipeTest(server.Registry(), start(), args[0], recipeTestItem(args[1:]))
		}},
		{tuneTestCommand, "Tests the number API: <name> <value>, clear [name], server <name> <value>, serverclear [name].", []testForm{form(command.Choice("clear", "clear", "serverclear"), command.Choice("name", player.TuneNames()...).AsOptional()), form(command.Lit("server"), command.Choice("name", player.TuneNames()...), decimal("value")), form(command.Choice("name", player.TuneNames()...), decimal("value"))}, tuneTest},
		{enchantTestCommand, "Tests enchanting: levels <n>, max <enchantment id> <level>.", []testForm{form(command.Lit("levels"), number("amount")), form(command.Lit("max"), number("enchantment"), number("level"))}, enchantTest},
		{targetTestCommand, "Hits nearby target blocks: [edge] [arrow].", []testForm{form(command.Choice("first", "edge", "arrow").AsOptional(), command.Choice("second", "edge", "arrow").AsOptional())}, targetTest},
		{lightTestCommand, "Shows the server's sky and block light where you stand.", nil, func(p *player.Player, _ []string) string {
			var darken uint8
			if server := srv.Load(); server != nil && server.Clock() != nil {
				c := server.Clock()
				darken = uint8(min(max(daytime.SkyDarken(c.Time(), c.Cycle(), server.Weather().Rain(), server.Weather().Thunder()), 0), 15)) //nolint:gosec // 0 to 15
			}
			return lightTest(p, darken)
		}},
		{damageTestCommand, "Damages the item in your hand: <amount>, max, or fix.", []testForm{form(number("amount")), form(command.Choice("action", "max", "fix"))}, func(p *player.Player, args []string) string {
			if len(args) != 1 {
				return "Use: /damageitem <amount>, max, or fix"
			}
			return damageTest(p, args)
		}},
		{tickSpeedCommand, "Sets the random tick speed until the server stops (BDS's default is 1).", []testForm{form(number("speed"))}, func(_ *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return tickSpeed(srv.Load(), args)
		}},
		{borderBlocksCommand, "Turns the walls of border blocks on or off until the server stops: on or off.", []testForm{form(command.Choice("state", "on", "off"))}, func(_ *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return borderBlocks(srv.Load(), args)
		}},
		{hiveCommand, "Speeds up bee tests near you: honey <0-5>, or rush (bees inside leave now).", []testForm{form(command.Lit("honey"), number("level")), form(command.Lit("rush"))}, func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return hive(p, args)
		}},
		{lightningCommand, "Strikes you with lightning, or sets the odds: odds <n> (BDS: 100000), reset.", []testForm{form(), form(command.Lit("odds"), number("ticks")), form(command.Lit("reset"))}, func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return lightning(srv.Load(), p, args)
		}},
		{transformFastCommand, "Hurries the transforming mobs near you, such as a zombie villager being cured: [seconds left, default 5] [radius].", []testForm{form(command.Opt("seconds", float32(0)), command.Opt("radius", float32(0)))}, func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return transformFast(p, args)
		}},
		{tpsCommand, "Shows the server's, your region's and your client's ticks per second: [live] keeps them on screen.", []testForm{form(command.Choice("mode", "live").AsOptional())}, func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return tpsRun(srv.Load(), p, args)
		}},
		{chestBombCommand, "Builds chests full of shulker boxes full of 50-page books: [count] [pistons].", []testForm{form(command.Opt("count", int32(0)), command.Choice("pistons", "pistons").AsOptional())}, func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return chestBomb(srv.Load(), p, args)
		}},
		{tpStructureCommand, "Sends you to the nearest structure of a kind, found as /locate finds it: <structure> [next] (next: one not visited yet).", []testForm{form(command.Choice("structure", tpStructureNames()...), command.Choice("next", "next").AsOptional())}, func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return tpStructure(srv.Load().Registry(), &visits, p, args)
		}},
		{cloudBombCommand, "Drops lingering potion clouds around you: [count] [potion id].", []testForm{form(command.Opt("count", int32(0)), command.Opt("potion", int32(0)))}, func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return cloudBomb(p, args)
		}},
	}
	for _, e := range entries {
		c, err := testCommand(e.name, e.description, command.Any, e.forms, e.run)
		if err != nil {
			return err
		}
		player.Commands(setup).Register(testOwner, c)
	}
	return nil
}

// toolOwner is the owner Helix's own operator tools are registered for.
const toolOwner = "helix"

// registerToolCommands puts Helix's own operator tools on the command manager, whatever
// the -testcmds flag says: /debug (debug views), /tick (tick rate, freeze, step, sprint),
// /nbt (saved data) and /remove (takes an entity out without a death), and the stick click that pins redstone panels. Only
// operators see and run them. srv holds the server once it is built.
func registerToolCommands(setup *player.Setup, srv *atomic.Pointer[helix.Server]) error {
	if err := registerRedstonePinClick(setup); err != nil {
		return err
	}
	registry := func() bool { return srv.Load() != nil }
	entries := []struct {
		name, description string
		forms             []testForm
		run               testRun
	}{
		{debugCommand, "Debug views drawn for you: <view> [radius|off], off, list, texttest, tab <tab> (mob info), colour <role> <colour>, pin, unpin [all], pins (redstone), light mode <mode>, spawns stats, group <group> [radius] (adds a component group to mobs near you), trace [action] (watches mobs: near [r], type <id> [r], list, level 1-3, pause, resume, step [n], dump, off), or nothing for the menu.", append([]testForm{form(), form(command.Lit("off")), form(command.Lit("list")), form(command.Lit("texttest")), form(command.Lit(debugLight), command.Lit("mode"), command.Choice("mode", player.LightModes()...)), debugWordsForm(debugSpawns, "stats"), form(command.Lit("tab"), command.Choice("tab", player.MobInfoTabs()...)), debugRedstoneColourForm(), debugWordsForm("pin"), debugWordsForm("unpin"), debugWordsForm("unpin", "all"), debugWordsForm("pins"), form(command.Choice("view", debugViewNames()...), command.Opt("radius", float32(0))), form(command.Choice("view", debugViewNames()...), command.Lit("off"))}, debugMobForms()...), func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return debugRun(p, args)
		}},
		{tickCommand, "The world's ticks: query, rate <1-10000>, freeze, unfreeze, step [time|stop], sprint <time|stop>; a time is ticks (20, 20t), seconds (5s) or days (1d).", tickForms(), func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return tickRun(p, args)
		}},
		{nbtCommand, "Shows saved NBT, like /data get: [hand|block|self] [path] [copy]; nothing for what you look at.", nbtForms(), func(p *player.Player, args []string) string {
			if !registry() {
				return ""
			}
			return nbtRun(p, args)
		}},
	}
	for _, e := range entries {
		c, err := testCommand(e.name, e.description, command.GameDirectors, e.forms, e.run)
		if err != nil {
			return err
		}
		player.Commands(setup).Register(toolOwner, c)
	}
	remove, err := command.Define(removeSpec())
	if err != nil {
		return fmt.Errorf("define /%s: %w", removeCommand, err)
	}
	player.Commands(setup).Register(toolOwner, remove)
	return nil
}
