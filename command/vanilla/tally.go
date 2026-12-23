package vanilla

import (
	"strings"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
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

// runLater runs fn on a target of another region at its next tick. Its answer comes too late for
// what looks at the command's success count, such as a comparator on a command block, so it
// counts as the success it nearly always is: BDS runs it at once.
func runLater(out *command.Output, t command.Target, fn func(t command.Target)) {
	out.Succeed()
	player.RunOnTarget(t, fn)
}

// tally runs fn on every target and answers one line per verdict, in the verdicts' order. fn
// gives the index of the verdict. Those on the runner's own region run at once;
// one elsewhere runs on its own region's next tick, and a player who ran the command is
// told that one's line then, as onEach does. It counts as a success already (runLater).
func tally(src command.Source, out *command.Output, targets []command.Target, verdicts []verdict, fn func(t command.Target) int) {
	runner, isPlayer := player.SourcePlayer(src)
	names := make([][]string, len(verdicts))
	for _, t := range targets {
		if player.OnSource(src, t) {
			i := fn(t)
			names[i] = append(names[i], t.Name())
			continue
		}
		runLater(out, t, func(t command.Target) {
			v := verdicts[fn(t)]
			if isPlayer && (!v.ok || runner.Host().GameRules().SendCommandFeedback) {
				params := append(append([]string{}, v.before...), t.Name())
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

// tellLater gives a player who ran a command the lines it answered on another region: those of
// a success only with the game rule for them on.
func tellLater(src command.Source, out *command.Output) {
	runner, ok := player.SourcePlayer(src)
	if !ok || out.Successes() > 0 && !runner.Host().GameRules().SendCommandFeedback {
		return
	}
	lines := out.Messages()
	runner.Run(func(p *player.Player) {
		for _, m := range lines {
			if m.Translate {
				p.MessageTranslated(m.Text, m.Params...)
			} else {
				p.Message(m.Text)
			}
		}
	})
}
