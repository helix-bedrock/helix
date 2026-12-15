package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/player"
	uiform "github.com/helix-bedrock/helix/server/form"
)

// debugCommand is the test command that turns the debug views (player/debugview.go) on and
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
// <radius>" turns it on within radius blocks and "<view> off" turns it off.
func debugRun(p *player.Player, args []string) string {
	var run func(p *player.Player)
	switch {
	case len(args) == 0:
		run = debugMenu
	case args[0] == "off":
		run = func(p *player.Player) {
			p.StopDebugViews()
			p.Message("Every debug view is off.")
		}
	case args[0] == "list":
		run = func(p *player.Player) { p.Message(debugList(p)) }
	case args[0] == "texttest":
		run = func(p *player.Player) {
			p.DebugTextTest()
			p.Message("Flat text test: N E S W on the floor 3 blocks away, North to West standing 6 blocks away, for 10 seconds.")
		}
	default:
		name := args[0]
		radius := float32(-1)
		switch {
		case len(args) > 1 && args[1] == "off":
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

// debugCategories is the order the debug menu lists view categories in.
var debugCategories = []string{"Entities", "World", "Redstone"}

// debugMenu shows the player the debug menu: one button per view, grouped by category, each
// saying whether the view is on and at what range, and a last button that turns every view
// off. A view's button opens debugViewMenu.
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
	f.Buttons = append(f.Buttons, uiform.Button{Text: "§lTurn all off§r\nclears every view", Image: "textures/ui/cancel"})
	sent := p.SendForm(f, func(p *player.Player, r uiform.Response) {
		switch {
		case r.Busy:
			p.Message("Close the chat to see the debug menu, then run /debug again.")
			return
		case r.Closed:
			return
		case r.Button == len(order):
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
	sent := p.SendForm(f, func(p *player.Player, resp uiform.Response) {
		switch {
		case resp.Busy:
			return
		case resp.Closed:
			debugMenu(p)
			return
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

// debugUnit is what the named view's range counts, "blocks" or "chunks".
func debugUnit(name string) string {
	for _, v := range player.DebugViews() {
		if v.Name == name {
			return v.Unit
		}
	}
	return "blocks"
}
