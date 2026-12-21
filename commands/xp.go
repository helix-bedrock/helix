package commands

import (
	"math"
	"strconv"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
)

// /xp as BDS 1.26.70 has it.

var xpSpec = command.Spec{
	Name: "xp", Description: "commands.xp.description", Permission: command.GameDirectors,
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
		out.Fail("commands.xp.failure.widthdrawXp")
		return
	}
	onEach(src, out, list, func(p *player.Player) (string, []string, bool) {
		p.AddExperience(c.Amount)
		return "commands.xp.success", []string{strconv.Itoa(int(c.Amount)), p.Name()}, true
	})
}

// Run gives the players levels or takes them; one left with fewer than none starts at 0.
func (c xpLevels) Run(src command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, targetsOr(src, c.Player))
	if !ok {
		return
	}
	n := int64(c.Amount)
	onEach(src, out, list, func(p *player.Player) (string, []string, bool) {
		if level := int64(p.Level()) + n; level < 0 {
			p.SetLevel(0, 0)
		} else {
			p.SetLevel(int32(min(level, math.MaxInt32)), p.ExperienceProgress()) //nolint:gosec // clamped
		}
		if n < 0 {
			return "commands.xp.success.negative.levels", []string{strconv.FormatInt(-n, 10), p.Name()}, true
		}
		return "commands.xp.success.levels", []string{strconv.FormatInt(n, 10), p.Name()}, true
	})
}
