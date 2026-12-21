package commands

import (
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
)

// verdict is one way a command can end for a target. BDS answers one line per verdict, naming
// every target that ended that way.
type verdict struct {
	key string
	ok  bool
	// before are the line's parameters ahead of the names.
	before []string
}

// tell adds the verdict's line for the named targets; each counts as a success of its own.
func (v verdict) tell(out *command.Output, names []string) {
	params := append(append([]string{}, v.before...), strings.Join(names, ", "))
	if !v.ok {
		out.Fail(v.key, params...)
		return
	}
	out.Success(v.key, params...)
	for range len(names) - 1 {
		out.Succeed()
	}
}

// tally runs fn on every target and answers one line per verdict, in the verdicts' order. fn
// gives the index of the verdict. Entities and players on the runner's own region run at once;
// a player elsewhere runs on its own region's next tick, and a player who ran the command is
// told that one's line then, as onEach does.
func tally(src command.Source, out *command.Output, targets []command.Target, verdicts []verdict, fn func(t command.Target) int) {
	runner, isPlayer := player.SourcePlayer(src)
	region := player.SourceRegion(src)
	names := make([][]string, len(verdicts))
	for _, t := range targets {
		p, ok := t.(*player.Player)
		if !ok || region != nil && p.State().Region == region {
			i := fn(t)
			names[i] = append(names[i], t.Name())
			continue
		}
		p.Run(func(p *player.Player) {
			v := verdicts[fn(p)]
			if isPlayer && (!v.ok || p.Host().GameRules().SendCommandFeedback) {
				params := append(append([]string{}, v.before...), p.Name())
				runner.Run(func(r *player.Player) { r.MessageTranslated(v.key, params...) })
			}
		})
	}
	for i, v := range verdicts {
		if len(names[i]) > 0 {
			v.tell(out, names[i])
		}
	}
}
