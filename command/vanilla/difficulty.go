package vanilla

import (
	"strings"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
)

// /difficulty <peaceful|easy|normal|hard|p|e|n|h> and /difficulty <0-3>: sets the level's
// difficulty for everyone and keeps it in level.dat.

var difficultySpec = command.Spec{
	Name: commandname.Difficulty, Permission: command.GameDirectors,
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

// difficultyNames are the words for the difficulties, peaceful to hard.
func difficultyNames() []string {
	return []string{commandword.Peaceful, commandword.Easy, commandword.Normal, commandword.Hard}
}

// difficultyOf is the number of a difficulty by its name or first letter.
func difficultyOf(name command.Difficulty) (int32, bool) {
	switch name {
	case commandword.Peaceful, commandword.P:
		return 0, true
	case commandword.Easy, commandword.E:
		return 1, true
	case commandword.Normal, commandword.N:
		return 2, true
	case commandword.Hard, commandword.H:
		return 3, true
	}
	return 0, false
}

// Run sets the difficulty by name or its first letter.
func (c difficultyByName) Run(src command.Source, out *command.Output) {
	d, ok := difficultyOf(c.Difficulty)
	if !ok {
		out.Fail(command.KeySyntax, "", string(c.Difficulty), "")
		return
	}
	setDifficulty(src, out, d)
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
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	h.SetDifficulty(d)
	// BDS answers with the name in capitals.
	out.Success(messagekey.CommandsDifficultySuccess, strings.ToUpper(difficultyNames()[d]))
}
