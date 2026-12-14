package main

import (
	"fmt"
	"strconv"
	"strings"

	uiform "github.com/helix-bedrock/helix/form"
	"github.com/helix-bedrock/helix/player"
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
// "list" says which are on; "<view>" toggles the view at its default range, "<view>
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

// debugMenu shows the player a form with a toggle and a range slider for each debug view,
// filled in with what is on now, and applies the answer.
func debugMenu(p *player.Player) {
	views := player.DebugViews()
	f := uiform.CustomForm{Title: "Debug views"}
	for _, v := range views {
		r := p.DebugViewRange(v.Name)
		at := v.DefaultRange
		if r > 0 {
			at = r
		}
		f.Elements = append(f.Elements,
			uiform.Toggle{Text: v.Name + ": " + v.Description, Default: r > 0},
			uiform.Slider{Text: v.Name + " range (" + v.Unit + ")", Min: 1, Max: float64(v.MaxRange), Step: 1, Default: float64(at)},
		)
	}
	sent := p.SendForm(f, func(p *player.Player, r uiform.Response) {
		switch {
		case r.Busy:
			p.Message("Close the chat to see the debug menu, then run /debug again.")
			return
		case r.Closed:
			return
		}
		for i, v := range views {
			if !r.Bool(2 * i) {
				p.StopDebugView(v.Name)
				continue
			}
			if radius := float32(r.Number(2*i + 1)); radius != p.DebugViewRange(v.Name) {
				p.SetDebugView(v.Name, radius)
			}
		}
		p.Message(debugList(p))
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
