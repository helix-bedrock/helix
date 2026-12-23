package main

import (
	"strings"

	"github.com/helix-bedrock/helix-data/commandword"

	"github.com/helix-bedrock/helix/actor/player"
	uiform "github.com/helix-bedrock/helix/server/form"
)

// debugTickActions are the /tick words the ticks page runs, in the order of its dropdown;
// debugTickActionTitles are their names there. "rate", "step" and "sprint" take the page's
// value.
var (
	debugTickActions      = [][]string{{commandword.Query}, {wordFreeze}, {wordUnfreeze}, {wordStep}, {wordStep, commandword.Stop}, {wordSprint}, {wordSprint, commandword.Stop}, {wordRate}}
	debugTickActionTitles = []string{"Show the state (query)", "Freeze", "Unfreeze", "Step (value: time, default 1 tick)", "Stop the step", "Sprint (value: time)", "Stop the sprint", "Set the rate (value: ticks a second)"}
)

// debugTickMenu shows the player the ticks page of the debug menu: the state now, an action
// and a value. It runs the same code as /tick and goes back to the debug menu when closed.
func debugTickMenu(p *player.Player) {
	f := uiform.CustomForm{Title: "Ticks", Elements: []uiform.Element{
		uiform.Label{Text: tickQuery(p.Host()) + "\n\nSame as /tick. A time is ticks (20 or 20t), seconds (5s) or days (1d)."},
		uiform.Dropdown{Text: "Action", Options: debugTickActionTitles},
		uiform.Input{Text: "Value (time or rate)", Placeholder: "20"},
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
		if i < 0 || i >= len(debugTickActions) {
			debugMenu(p)
			return
		}
		if msg := tickRun(p, debugTickArgs(debugTickActions[i], strings.TrimSpace(resp.Text(2)))); msg != "" {
			p.Message(msg)
		}
	})
	if !sent {
		p.Message("Could not open the debug menu.")
	}
}

// debugTickArgs are the /tick words for the ticks page's answer: the action's words, then
// the value where the action takes one and one was typed.
func debugTickArgs(action []string, value string) []string {
	args := append([]string(nil), action...)
	if len(action) == 1 && value != "" && (action[0] == wordRate || action[0] == wordStep || action[0] == wordSprint) {
		args = append(args, value)
	}
	return args
}
