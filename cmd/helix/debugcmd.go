package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandword"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	uiform "github.com/helix-bedrock/helix/server/form"
)

// debugCommand is the test command that turns the debug views (actor/player/debug_view.go) on and
// off.
const debugCommand = "debug"

// debugViewNames are the names of every debug view, for the client's suggestions.
func debugViewNames() []string {
	views := player.DebugViews()
	names := make([]string, len(views))
	for i, v := range views {
		names[i] = v.Name
	}
	return names
}

// debugRun is /debug: with no words it opens the menu form; "off" turns every view off,
// "list" says which are on, "texttest" lays flat test labels around the player; "<view>" toggles the view at its default range, "<view>
// <radius>" turns it on within radius blocks and "<view> off" turns it off; "tab <tab>"
// picks the mob info view's tab and turns the view on; "colour <role> <colour>" sets the
// colour the redstone view's links panel shows a role in; "pin", "unpin [all]" and "pins"
// pin, unpin and list the redstone parts whose links stay drawn; "light mode <mode>" picks
// what the light view shows and turns it on; "spawns stats" prints the spawner's numbers for
// the player's region; "group <group> [radius]" adds a component group to the mobs near the
// player and "trace [action]" watches mobs tick by tick (debugmobscmd.go). These words are
// not view names, so the client's suggestions never
// list a view twice.
func debugRun(p *player.Player, args []string) string {
	var run func(p *player.Player)
	switch {
	case len(args) == 0:
		run = debugMenu
	case args[0] == commandword.Off:
		run = func(p *player.Player) {
			p.StopDebugViews()
			p.Message("Every debug view is off.")
		}
	case args[0] == commandword.List:
		run = func(p *player.Player) { p.Message(debugList(p)) }
	case args[0] == wordTab:
		if len(args) < 2 {
			return "Use: /debug tab <" + strings.Join(player.MobInfoTabs(), "|") + ">"
		}
		tab := args[1]
		run = func(p *player.Player) {
			if !p.SetMobInfoTab(tab) {
				p.Message("Unknown tab " + tab + ". Tabs: " + strings.Join(player.MobInfoTabs(), ", ") + ".")
				return
			}
			if p.DebugViewRange(debugMobInfo) == 0 {
				p.SetDebugView(debugMobInfo, 0)
			}
			p.Message("Mob info shows the " + tab + " tab; look at a mob within range.")
		}
	case args[0] == wordColour || args[0] == wordColor:
		if len(args) < 3 {
			return "Use: /debug colour <" + strings.Join(player.RedstoneRoles(), "|") + "> <" + strings.Join(player.RedstoneColours(), "|") + ">"
		}
		role, colour := args[1], args[2]
		run = func(p *player.Player) {
			if !p.SetRedstoneColour(role, colour) {
				p.Message("Unknown role or colour. Roles: " + strings.Join(player.RedstoneRoles(), ", ") + ". Colours: " + strings.Join(player.RedstoneColours(), ", ") + ".")
				return
			}
			p.Message("The redstone links panel shows " + role + "s in " + p.RedstoneColour(role) + ".")
		}
	case args[0] == wordPin || args[0] == wordUnpin || args[0] == wordPins:
		run = debugRedstonePins(args)
	case args[0] == debugLight && len(args) > 1 && args[1] == wordMode:
		if len(args) < 3 {
			return "Use: /debug light mode <" + strings.Join(player.LightModes(), "|") + ">"
		}
		run = debugLightMode(args[2])
	case args[0] == debugSpawns && len(args) > 1 && args[1] == wordStats:
		run = func(p *player.Player) { p.Message(p.SpawnStats()) }
	case args[0] == debugGroup:
		return debugGroupRun(p, args)
	case args[0] == debugTrace:
		return debugTraceRun(p, args)
	case args[0] == wordTexttest:
		run = func(p *player.Player) {
			p.DebugTextTest()
			p.Message("Flat text test: N E S W on the floor 3 blocks away, North to West standing 6 blocks away, for 10 seconds.")
		}
	default:
		name := args[0]
		radius := float32(-1)
		switch {
		case len(args) > 1 && args[1] == commandword.Off:
			radius = 0
		case len(args) > 1:
			r, err := strconv.ParseFloat(args[1], 32)
			if err != nil {
				return "Use: /debug <view> [radius|off], /debug off, /debug list or /debug"
			}
			radius = max(float32(r), 1)
		}
		run = func(p *player.Player) {
			if radius < 0 && p.DebugViewRange(name) > 0 {
				radius = 0
			}
			if radius == 0 {
				if !p.StopDebugView(name) {
					p.Message("Unknown debug view " + name + ".")
					return
				}
				p.Message("Debug view " + name + " off.")
				return
			}
			set, ok := p.SetDebugView(name, radius)
			if !ok {
				p.Message("Unknown debug view " + name + ".")
				return
			}
			p.Message(fmt.Sprintf("Debug view %s on within %.0f %s; /debug %s off turns it off.", name, set, debugUnit(name), name))
		}
	}
	if !p.Run(run) {
		return "Could not reach your region."
	}
	return ""
}

// debugList says which debug views are on, with their ranges.
func debugList(p *player.Player) string {
	var b strings.Builder
	for _, v := range player.DebugViews() {
		if r := p.DebugViewRange(v.Name); r > 0 {
			fmt.Fprintf(&b, "\n%s: %.0f %s", v.Name, r, v.Unit)
		}
	}
	if b.Len() == 0 {
		return "No debug view is on. Views: " + strings.Join(debugViewNames(), ", ") + "."
	}
	return "Debug views on:" + b.String()
}

// debugMobInfo is the mob info view's name, whose page also picks its tab.
const debugMobInfo = "mobinfo"

// debugRedstone is the redstone view's name, whose page also sets the links panel's colours.
const debugRedstone = "redstone"

// debugLight is the light view's name, whose page also picks its mode.
const debugLight = "light"

// debugSpawns is the spawn tracking view's name, which also has /debug spawns stats.
const debugSpawns = "spawns"

// debugLightMode is /debug light mode <mode>: it sets the light view's mode and turns the
// view on.
func debugLightMode(mode string) func(p *player.Player) {
	return func(p *player.Player) {
		if !p.SetLightMode(mode) {
			p.Message("Unknown mode " + mode + ". Modes: " + strings.Join(player.LightModes(), ", ") + ".")
			return
		}
		if p.DebugViewRange(debugLight) == 0 {
			p.SetDebugView(debugLight, 0)
		}
		p.Message("Light levels show " + debugLightModeSays(mode) + ".")
	}
}

// debugLightModeSays is what a light mode's numbers are, for the chat message.
func debugLightModeSays(mode string) string {
	switch mode {
	case wordSky:
		return "sky light as stored, before night and weather darken it"
	case wordMax:
		return "the brighter of block and sky light, before night and weather darken the sky"
	case commandword.Spawn:
		return "the brightness the spawner reads now (night and storms included): red where every hostile mob may spawn, yellow where only some may, green where none may"
	}
	return "block light"
}

// debugWordsForm is a form of /debug followed by the words.
func debugWordsForm(words ...string) testForm {
	f := form()
	for _, w := range words {
		f = append(f, command.Lit(w))
	}
	return f
}

// debugRedstonePins is /debug pin, unpin, unpin all and pins (args from "pin").
func debugRedstonePins(args []string) func(p *player.Player) {
	switch {
	case args[0] == wordPin:
		return func(p *player.Player) {
			pos, err := p.PinRedstone()
			if err != nil {
				p.Message("Could not pin: " + err.Error() + ".")
				return
			}
			p.Message(fmt.Sprintf("Pinned the part at %v; its links stay drawn within the view's range.", pos))
		}
	case args[0] == wordUnpin && len(args) > 1 && args[1] == commandword.All:
		return func(p *player.Player) { p.Message(fmt.Sprintf("Unpinned %d parts.", p.UnpinAllRedstone())) }
	case args[0] == wordUnpin:
		return func(p *player.Player) {
			pos, err := p.UnpinRedstone()
			if err != nil {
				p.Message("Could not unpin: " + err.Error() + ".")
				return
			}
			p.Message(fmt.Sprintf("Unpinned the part at %v.", pos))
		}
	}
	return func(p *player.Player) {
		pins := p.RedstonePins()
		if len(pins) == 0 {
			p.Message("No redstone parts pinned. Look at one and run /debug pin, or sneak and use it with a stick.")
			return
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Pinned redstone parts (%d):", len(pins))
		for _, pos := range pins {
			fmt.Fprintf(&b, "\n  %v", pos)
		}
		p.Message(b.String())
	}
}

// registerRedstonePinClick makes a sneaking use of a stick on a redstone part toggle its pin
// while the redstone view is on (player.Player.RedstonePinClick), cancelling the click so it
// places, uses and breaks nothing.
func registerRedstonePinClick(setup *player.Setup) error {
	return player.OnBlockUse(setup, func(e *player.BlockUseEvent) {
		if handled, msg := e.Player.RedstonePinClick(e.Pos, e.Block); handled {
			e.Cancel()
			if msg != "" {
				e.Player.Message(msg)
			}
		}
	}, player.Normal)
}

// debugRedstoneColourForm is the form of /debug colour <role> <colour>.
func debugRedstoneColourForm() testForm {
	return form(command.Lit(wordColour), command.Choice("role", player.RedstoneRoles()...), command.Choice("colour", player.RedstoneColours()...))
}

// debugRedstoneColourTitles are the redstone view page's dropdowns, one per role of
// player.RedstoneRoles, in its order.
var debugRedstoneColourTitles = [...]string{"Producer colour", "Consumer colour", "Transporter colour"}

// debugCategories is the order the debug menu lists view categories in.
var debugCategories = []string{player.DebugCategoryEntities, player.DebugCategoryWorld, player.DebugCategoryRedstone}

// debugMenu shows the player the debug menu: one button per view, grouped by category, each
// saying whether the view is on and at what range, then the mob trace, component group
// and ticks pages (debugMenuExtras), and a last button that turns every view off. A view's button
// opens debugViewMenu.
func debugMenu(p *player.Player) {
	var order []player.DebugViewInfo
	for _, c := range debugCategories {
		for _, v := range player.DebugViews() {
			if v.Category == c {
				order = append(order, v)
			}
		}
	}
	f := uiform.ActionForm{Title: "Debug", Body: debugMenuBody(p)}
	for _, v := range order {
		state := "§coff"
		if r := p.DebugViewRange(v.Name); r > 0 {
			state = fmt.Sprintf("§aon§r · %.0f %s", r, v.Unit)
		}
		f.Buttons = append(f.Buttons, uiform.Button{Text: "§l" + v.Title + "§r\n" + v.Category + " · " + state, Image: v.Icon})
	}
	f.Buttons = append(f.Buttons, debugMenuExtras...)
	f.Buttons = append(f.Buttons, uiform.Button{Text: "§lTurn all off§r\nclears every view", Image: imageCancel})
	sent := p.SendForm(f, func(p *player.Player, r uiform.Response) {
		switch {
		case !debugAllowed(p):
			// Op was taken while the form was open.
			return
		case r.Busy:
			p.Message("Close the chat to see the debug menu, then run /debug again.")
			return
		case r.Closed:
			return
		case r.Button == len(order):
			debugTraceMenu(p)
		case r.Button == len(order)+1:
			debugGroupMenu(p)
		case r.Button == len(order)+2:
			debugTickMenu(p)
		case r.Button == len(order)+len(debugMenuExtras):
			p.StopDebugViews()
			debugMenu(p)
			return
		case r.Button >= 0 && r.Button < len(order):
			debugViewMenu(p, order[r.Button])
		}
	})
	if !sent {
		p.Message("Could not open the debug menu.")
	}
}

// debugMenuBody is the debug menu's text above the buttons: which views are on.
func debugMenuBody(p *player.Player) string {
	var on []string
	for _, v := range player.DebugViews() {
		if p.DebugViewRange(v.Name) > 0 {
			on = append(on, v.Title)
		}
	}
	if len(on) == 0 {
		return "Pick a view to turn it on and set its range. Tip: /debug <view> works from chat too."
	}
	return "On: §a" + strings.Join(on, "§r, §a") + "§r\nPick a view to change it."
}

// debugViewMenu shows the player one view's page: what it draws, a toggle and its range,
// and goes back to the debug menu once answered.
func debugViewMenu(p *player.Player, v player.DebugViewInfo) {
	r := p.DebugViewRange(v.Name)
	at := v.DefaultRange
	if r > 0 {
		at = r
	}
	f := uiform.CustomForm{Title: v.Title, Elements: []uiform.Element{
		uiform.Label{Text: "Shows " + v.Description + "."},
		uiform.Toggle{Text: "On", Default: r > 0},
		uiform.Slider{Text: "Range (" + v.Unit + ")", Min: 1, Max: float64(v.MaxRange), Step: 1, Default: float64(at)},
	}}
	tabs := player.MobInfoTabs()
	if v.Name == debugMobInfo {
		f.Elements = append(f.Elements, uiform.Dropdown{Text: "Tab", Options: tabs, Default: slices.Index(tabs, p.MobInfoTab())})
	}
	roles, colours := player.RedstoneRoles(), player.RedstoneColours()
	if v.Name == debugRedstone {
		titles := player.RedstoneColourTitles()
		for i, role := range roles {
			f.Elements = append(f.Elements, uiform.Dropdown{Text: debugRedstoneColourTitles[i], Options: titles, Default: slices.Index(colours, p.RedstoneColour(role))})
		}
		f.Elements = append(f.Elements,
			uiform.Toggle{Text: "Pin the part you look at"},
			uiform.Toggle{Text: fmt.Sprintf("Unpin all (%d pinned)", len(p.RedstonePins()))},
		)
	}
	modes := player.LightModes()
	if v.Name == debugLight {
		f.Elements = append(f.Elements, uiform.Dropdown{Text: "Show", Options: player.LightModeTitles(), Default: slices.Index(modes, p.LightMode())})
	}
	sent := p.SendForm(f, func(p *player.Player, resp uiform.Response) {
		switch {
		case !debugAllowed(p):
			// Op was taken while the form was open.
			return
		case resp.Busy:
			return
		case resp.Closed:
			debugMenu(p)
			return
		}
		if v.Name == debugLight {
			if i := resp.Choice(3); i >= 0 && i < len(modes) {
				p.SetLightMode(modes[i])
			}
		}
		if v.Name == debugMobInfo {
			if i := resp.Choice(3); i >= 0 && i < len(tabs) {
				p.SetMobInfoTab(tabs[i])
			}
		}
		if v.Name == debugRedstone {
			for i, role := range roles {
				if c := resp.Choice(3 + i); c >= 0 && c < len(colours) {
					p.SetRedstoneColour(role, colours[c])
				}
			}
			pin, unpinAll := 3+len(roles), 4+len(roles)
			if resp.Bool(unpinAll) {
				debugRedstonePins([]string{wordUnpin, commandword.All})(p)
			}
			if resp.Bool(pin) {
				debugRedstonePins([]string{wordPin})(p)
			}
		}
		if !resp.Bool(1) {
			p.StopDebugView(v.Name)
		} else if radius := float32(resp.Number(2)); radius != p.DebugViewRange(v.Name) {
			p.SetDebugView(v.Name, radius)
		}
		debugMenu(p)
	})
	if !sent {
		p.Message("Could not open the debug menu.")
	}
}

// debugAllowed reports whether the player may still use the debug views: /debug is for
// operators only, and an answer to its menu may come after op was taken.
func debugAllowed(p *player.Player) bool { return p.CommandPermission() >= command.GameDirectors }

// debugUnit is what the named view's range counts: player.DebugUnitBlocks or DebugUnitChunks.
func debugUnit(name string) string {
	for _, v := range player.DebugViews() {
		if v.Name == name {
			return v.Unit
		}
	}
	return player.DebugUnitBlocks
}
