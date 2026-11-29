package commands

import (
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
)

// /difficulty <peaceful|easy|normal|hard|p|e|n|h> and /difficulty <0-3>: sets the level's
// difficulty for everyone and keeps it in level.dat.

var difficultySpec = command.Spec{
	Name: "difficulty", Description: "commands.difficulty.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{difficultyByName{}, difficultyByNumber{}},
}

// difficultyByName is /difficulty <name>.
type difficultyByName struct {
	Difficulty command.Difficulty
}

// difficultyByNumber is /difficulty <0-3>.
type difficultyByNumber struct {
	Difficulty int32 `cmd:"difficulty"`
}

// difficultyNames are the difficulties' names, peaceful to hard.
func difficultyNames() []string { return []string{"Peaceful", "Easy", "Normal", "Hard"} }

// Run sets the difficulty by name or its first letter.
func (c difficultyByName) Run(src command.Source, out *command.Output) {
	switch c.Difficulty {
	case "peaceful", "p":
		setDifficulty(src, out, 0)
	case "easy", "e":
		setDifficulty(src, out, 1)
	case "normal", "n":
		setDifficulty(src, out, 2)
	case "hard", "h":
		setDifficulty(src, out, 3)
	default:
		out.Fail("commands.generic.syntax", "", string(c.Difficulty), "")
	}
}

// Run sets the difficulty by number.
func (c difficultyByNumber) Run(src command.Source, out *command.Output) {
	if !inRange(out, c.Difficulty, 0, 3) {
		return
	}
	setDifficulty(src, out, c.Difficulty)
}

// setDifficulty changes the difficulty on the source's server.
func setDifficulty(src command.Source, out *command.Output, d int32) {
	p, ok := player.SourcePlayer(src)
	if !ok {
		out.Fail("commands.generic.dimension.notFound")
		return
	}
	p.Host().SetDifficulty(d)
	out.Success("commands.difficulty.success", difficultyNames()[d])
}
