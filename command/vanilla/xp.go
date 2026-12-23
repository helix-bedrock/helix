package vanilla

import (
	"math"
	"strconv"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /xp as BDS 1.26.70 has it.

var xpSpec = command.Spec{
	Name: commandname.Xp, Permission: command.GameDirectors,
	Overloads: []command.Runnable{xpPoints{}, xpLevels{}},
}

// xpPoints is /xp <amount> [player].
type xpPoints struct {
	Amount int32
	Player command.Optional[command.Targets]
}

// xpLevels is /xp <amount>L [player].
type xpLevels struct {
	Amount command.Levels
	Player command.Optional[command.Targets]
}

// Run gives the players experience; points cannot be taken away.
func (c xpPoints) Run(src command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, targetsOr(src, c.Player))
	if !ok {
		return
	}
	if c.Amount < 0 {
		out.Fail(messagekey.CommandsXpFailureWidthdrawXp)
		return
	}
	tally(src, out, asTargets(list), []verdict{{key: messagekey.CommandsXpSuccess, ok: true, before: []string{strconv.Itoa(int(c.Amount))}}}, func(t command.Target) int {
		t.(*player.Player).AddExperience(c.Amount) //nolint:forcetypeassert // from a list of players
		return 0
	})
}

// Run gives the players levels or takes them; one left with fewer than none starts at 0.
func (c xpLevels) Run(src command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, targetsOr(src, c.Player))
	if !ok {
		return
	}
	n := int64(c.Amount)
	line := verdict{key: messagekey.CommandsXpSuccessLevels, ok: true, before: []string{strconv.FormatInt(n, 10)}}
	if n < 0 {
		line = verdict{key: messagekey.CommandsXpSuccessNegativeLevels, ok: true, before: []string{strconv.FormatInt(-n, 10)}}
	}
	tally(src, out, asTargets(list), []verdict{line}, func(t command.Target) int {
		p := t.(*player.Player) //nolint:forcetypeassert // from a list of players
		if level := int64(p.Level()) + n; level < 0 {
			p.SetLevel(0, 0)
		} else {
			p.SetLevel(int32(min(level, math.MaxInt32)), p.ExperienceProgress()) //nolint:gosec // clamped
		}
		return 0
	})
}

// asTargets is a list of players as targets.
func asTargets(list []*player.Player) []command.Target {
	out := make([]command.Target, len(list))
	for i, p := range list {
		out[i] = p
	}
	return out
}
