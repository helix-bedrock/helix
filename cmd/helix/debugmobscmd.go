package main

import (
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/commandword"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	uiform "github.com/helix-bedrock/helix/server/form"
)

// The /debug words that change or watch mobs: "group" adds a component group to the mobs
// near the player, "trace" watches mobs tick by tick (actor/player/debug_mob.go).

const (
	// debugGroup is the /debug word that adds a component group to the mobs near the player.
	debugGroup = "group"
	// debugTrace is the /debug word that watches mobs tick by tick.
	debugTrace = "trace"
	// debugGroupRadius is the default reach of /debug group, in blocks.
	debugGroupRadius = 8
	// debugGroupMaxRadius is the largest reach /debug group takes, in blocks.
	debugGroupMaxRadius = 64
)

// debugGroupRun is /debug group <group> [radius] (args from "group"): it adds the component
// group to every living mob within radius blocks (flat) of the player, as an event's add
// does, such as minecraft:can_break_doors on zombies.
func debugGroupRun(p *player.Player, args []string) string {
	if len(args) < 2 || len(args) > 3 {
		return "Use: /debug group <component group> [radius], e.g. /debug group minecraft:can_break_doors"
	}
	radius := float32(debugGroupRadius)
	if len(args) == 3 {
		v, err := strconv.ParseFloat(args[2], 32)
		if err != nil || v <= 0 || v > debugGroupMaxRadius {
			return "The radius must be a number from 1 to 64."
		}
		radius = float32(v)
	}
	if !debugAddGroup(p, args[1], radius) {
		return "Could not reach your region."
	}
	return ""
}

// debugAddGroup adds group to the mobs within radius blocks of p and tells p how many took
// it. It reports false when p's region could not be reached.
func debugAddGroup(p *player.Player, group string, radius float32) bool {
	return p.Host().AddMobGroupNear(p, group, radius, func(n int) {
		p.Message("Added " + group + " to " + strconv.Itoa(n) + " mobs (it does nothing to mobs whose file has no such group).")
	})
}

// debugTraceRun is /debug trace [action ...] (args from "trace"): with no action it watches
// the mob the player looks at; the actions are near [r], type <id> [r], list, level 1-3,
// pause, resume, step [n], dump and off (Player.MobDebug).
func debugTraceRun(p *player.Player, args []string) string {
	if !p.MobDebug(args[1:]) {
		return "Could not reach your region."
	}
	return ""
}

// debugMobForms are the /debug forms of group and trace, for the client's suggestions. The
// first word of each is "group" or "trace", which are not view names.
func debugMobForms() []testForm {
	return []testForm{
		form(command.Lit(debugGroup), word("componentGroup"), command.Opt("radius", float32(0))),
		debugWordsForm(debugTrace),
		form(command.Lit(debugTrace), command.Choice("action", commandword.List, commandword.Pause, commandword.Resume, wordDump, commandword.Off)),
		form(command.Lit(debugTrace), command.Choice("count", wordNear, wordStep), command.Opt("amount", float32(0))),
		form(command.Lit(debugTrace), command.Lit(wordLevel), number("level")),
		form(command.Lit(debugTrace), command.Lit(wordType), command.Param("type", command.EntityType("")), command.Opt("radius", float32(0))),
	}
}

// debugTraceActions are the actions the trace page's dropdown offers, as /debug trace words
// ("" watches the looked-at mob).
var debugTraceActions = []string{"", wordNear, wordType, commandword.List, wordLevel, commandword.Pause, commandword.Resume, wordStep, wordDump, commandword.Off}

// debugTraceActionTitles are what the trace page's dropdown shows for debugTraceActions.
var debugTraceActionTitles = []string{
	"Watch the mob I look at (again: stop)", "Watch mobs near me (radius)", "Watch a mob type (type, radius)",
	"List watched mobs", "Detail level (number 1-3)", "Pause", "Resume", "Step (number = ticks)",
	"Dump last ticks to a file", "Stop watching all",
}

// debugMenuExtras are the buttons the debug menu shows after the views, in order: the mob
// trace page, the component group page and the ticks page (tickmenu.go).
var debugMenuExtras = []uiform.Button{
	{Text: "§lMob trace§r\nEntities · watch mobs tick by tick", Image: imageClock},
	{Text: "§lComponent group§r\nEntities · add a group to mobs near you", Image: imageBook},
	{Text: "§lTicks§r\nWorld · rate, freeze, step, sprint", Image: imageTimer},
}

// debugTraceMenu shows the player the mob trace page: an action, a mob type and a number
// (radius, level or ticks), and goes back to the debug menu once answered.
func debugTraceMenu(p *player.Player) {
	f := uiform.CustomForm{Title: "Mob trace", Elements: []uiform.Element{
		uiform.Label{Text: "Records each watched mob's goals, navigation, movement and events; the live summary shows above the hotbar. Same as /debug trace."},
		uiform.Dropdown{Text: "Action", Options: debugTraceActionTitles},
		uiform.Input{Text: "Mob type (for Watch a mob type)", Placeholder: entityname.Zombie},
		uiform.Slider{Text: "Number (radius, level or ticks)", Min: 1, Max: 64, Step: 1, Default: 8},
	}}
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
		i := resp.Choice(1)
		if i < 0 || i >= len(debugTraceActions) {
			debugMenu(p)
			return
		}
		args := debugTraceArgs(debugTraceActions[i], strings.TrimSpace(resp.Text(2)), strconv.Itoa(int(resp.Number(3))))
		if args == nil {
			p.Message("Watch a mob type needs the mob type, such as minecraft:zombie.")
		} else if !p.MobDebug(args) {
			p.Message("Could not reach your region.")
		}
	})
	if !sent {
		p.Message("Could not open the debug menu.")
	}
}

// debugTraceArgs are the /debug trace words for the trace page's answer: the action, then the
// mob type and number where the action takes them. It is nil for "type" with no mob type.
func debugTraceArgs(action, typ, number string) []string {
	switch action {
	case "":
		return []string{}
	case wordNear, wordLevel, wordStep:
		return []string{action, number}
	case wordType:
		if typ == "" {
			return nil
		}
		return []string{action, typ, number}
	}
	return []string{action}
}

// debugGroupMenu shows the player the component group page: the group and the radius, and
// goes back to the debug menu once answered.
func debugGroupMenu(p *player.Player) {
	f := uiform.CustomForm{Title: "Component group", Elements: []uiform.Element{
		uiform.Label{Text: "Adds a component group to every mob near you, as an event's add does. Same as /debug group."},
		uiform.Input{Text: "Component group", Placeholder: "minecraft:can_break_doors"},
		uiform.Slider{Text: "Radius (blocks)", Min: 1, Max: debugGroupMaxRadius, Step: 1, Default: debugGroupRadius},
	}}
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
		group := strings.TrimSpace(resp.Text(1))
		if group == "" {
			p.Message("Type a component group, such as minecraft:can_break_doors.")
			return
		}
		if !debugAddGroup(p, group, float32(resp.Number(2))) {
			p.Message("Could not reach your region.")
		}
	})
	if !sent {
		p.Message("Could not open the debug menu.")
	}
}
