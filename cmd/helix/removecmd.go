package main

import (
	"strconv"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /remove takes entities straight out of the world, as a despawn does (player.RemoveEntity):
// no death, drops, experience, loot, death or kill events or death message; plugins hear it as
// EntityRemoveEvent (RemoveCommand). Players are never removed. Operators only.

const (
	// removeCommand is the command's name.
	removeCommand = "remove"
	// removeReach is how far /remove's look reaches, in blocks.
	removeReach = 32
)

// removeSpec is /remove [selector], for operators only: hidden from everyone below and
// answered as an unknown command.
func removeSpec() command.Spec {
	return command.Spec{
		Name: removeCommand, Description: "Removes entities with no death, drops or experience: the one you look at, or a selector's. Players are skipped.",
		Permission: command.GameDirectors,
		Overloads:  []command.Runnable{removeOverload{}},
	}
}

// removeOverload is /remove [target]: the selector's entities, else the one looked at.
type removeOverload struct {
	// Target is the selector or name typed; unset for the entity looked at.
	Target command.Optional[command.Targets]
}

// Run removes the targets and says how many went, and that players were skipped when the
// selector matched any.
func (c removeOverload) Run(src command.Source, out *command.Output) {
	p, ok := player.SourcePlayer(src)
	if !ok {
		out.Error("Only players can run this.")
		return
	}
	var targets []command.Target
	if c.Target.Set {
		targets = c.Target.Value.List
	} else if t, ok := p.LookedAtTarget(removeReach); ok {
		targets = []command.Target{t}
	}
	if len(targets) == 0 {
		if c.Target.Set {
			out.Error("No entity matched.")
		} else {
			out.Error("No entity to remove: look at one or give a selector.")
		}
		return
	}
	removed, players := removeTargets(p, targets)
	msg := "Removed " + strconv.Itoa(removed) + " entities"
	if players {
		msg += "; players are skipped"
	}
	out.Print(msg + ".")
}

// removeTargets removes each target that is not a player and reports how many went and
// whether any target was a player.
func removeTargets(p *player.Player, targets []command.Target) (removed int, players bool) {
	for _, t := range targets {
		if _, ok := t.(*player.Player); ok {
			players = true
			continue
		}
		if p.RemoveEntity(t) {
			removed++
		}
	}
	return removed, players
}
