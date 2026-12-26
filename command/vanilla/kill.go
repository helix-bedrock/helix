package vanilla

import (
	"strings"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// BDS 1.26.60's /kill (KillCommand: names, execute): kill [target],
// the runner without one. Every target is killed except creative players, which
// only add commands.kill.attemptKillPlayerCreative, a line of no success, and count as not found.

var kill = command.Spec{
	Name: commandname.Kill, Permission: command.GameDirectors,
	Overloads: []command.Runnable{killOverload{}},
}

// killOverload is /kill [target].
type killOverload struct {
	Target command.Optional[command.Targets]
}

// Run kills the targets and names them, each a success of its own (measured on BDS 1.26.70).
func (c killOverload) Run(src command.Source, out *command.Output) {
	targets := targetsOr(src, c.Target)
	var names []string
	creative := false
	for _, t := range targets {
		if p, ok := t.(*player.Player); ok && player.KillCreative(p) {
			creative = true
			continue
		}
		player.Kill(t)
		names = append(names, t.Name())
	}
	if creative {
		out.Also(messagekey.CommandsKillAttemptKillPlayerCreative)
	}
	if len(names) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	out.Success(messagekey.CommandsKillSuccessful, strings.Join(names, ", "))
	for range len(names) - 1 {
		out.Succeed()
	}
}
