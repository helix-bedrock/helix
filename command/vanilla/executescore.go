package vanilla

import (
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/scoreboard"
)

// /execute if|unless score, matching BDS 1.26.70: compare one holder's score with
// another's (<, <=, =, >=, >), or test it against a range with matches. A missing
// holder, objective or score is told and counts as no score, which fails if and passes unless.

// optScore is Option_Condition_Score: "score".
type optScore struct{}

// enum is the list's name.
func (optScore) enum() string { return commandenum.OptionConditionScore }

// scoreMatches is the word before the range of a score test.
type scoreMatches string

// Type is the list's name.
func (scoreMatches) Type() string { return commandenum.ScoreRangeMode }

// executeIfScore is /execute if|unless score <target> <objective> <operation> <source>
// <objective> [chain].
type executeIfScore struct {
	Subcommand          execWord[optIfUnless]
	SecondarySubcommand execWord[optScore] `cmd:"secondary subcommand"`
	Target              command.TargetsOrNone
	TargetObjective     objectiveName `cmd:"objective"`
	Operation           command.CompareOperator
	Source              command.TargetsOrNone
	SourceObjective     objectiveName `cmd:"objective"`
	ChainedCommand      command.Optional[command.Chain]
}

// Run starts the chain.
func (e executeIfScore) Run(src command.Source, out *command.Output) { StartExecute(e, src, out) }

// Step compares the two scores as seen from the context.
func (e executeIfScore) Step(x *ExecuteRun, c *player.ContextSource) {
	word := string(e.Subcommand)
	b := boardOf(c)
	t, ok := x.scoreOf(c, b, e.Target, string(e.TargetObjective), word)
	if !ok {
		return
	}
	s, ok := x.scoreOf(c, b, e.Source, string(e.SourceObjective), word)
	if !ok {
		return
	}
	if !t.has || !s.has {
		x.Condition(c, word, commandword.Score, false, 0, false, e.ChainedCommand)
		return
	}
	var pass bool
	switch e.Operation {
	case "<":
		pass = t.v < s.v
	case "<=":
		pass = t.v <= s.v
	case "=":
		pass = t.v == s.v
	case ">=":
		pass = t.v >= s.v
	case ">":
		pass = t.v > s.v
	}
	x.Condition(c, word, commandword.Score, pass, 0, false, e.ChainedCommand)
}

// executeIfScoreMatches is /execute if|unless score <target> <objective> matches <range>
// [chain].
type executeIfScoreMatches struct {
	Subcommand          execWord[optIfUnless]
	SecondarySubcommand execWord[optScore] `cmd:"secondary subcommand"`
	Target              command.TargetsOrNone
	TargetObjective     objectiveName `cmd:"objective"`
	Matches             scoreMatches  `cmd:"matches"`
	Range               command.Range `cmd:"range"`
	ChainedCommand      command.Optional[command.Chain]
}

// Run starts the chain.
func (e executeIfScoreMatches) Run(src command.Source, out *command.Output) {
	StartExecute(e, src, out)
}

// Step tests the score against the range; "!" before it inverts it.
func (e executeIfScoreMatches) Step(x *ExecuteRun, c *player.ContextSource) {
	word := string(e.Subcommand)
	text, negated := strings.CutPrefix(string(e.Range), "!")
	r, ok := scoreboard.ParseRange(text)
	if !ok {
		x.Out.Fail(command.KeySyntax, "", string(e.Range), "")
		return
	}
	t, ok := x.scoreOf(c, boardOf(c), e.Target, string(e.TargetObjective), word)
	if !ok {
		return
	}
	pass := t.has && r.Contains(t.v) != negated
	x.Condition(c, word, commandword.Score, pass, 0, false, e.ChainedCommand)
}

// heldScore is a score that may be missing.
type heldScore struct {
	// v is the score when has is set.
	v int32
	// has says the holder has a score for the objective.
	has bool
}

// scoreOf is the score of the one holder h names, as seen from the context: a player, an entity or
// the name of a fake player. A holder the scoreboard does not know, a missing objective or score
// tells BDS's error and is no score. It is false, with BDS's errors told and the test failed for if
// and unless alike, when a selector finds no one or more than one.
func (x *ExecuteRun) scoreOf(c *player.ContextSource, b *scoreboard.Board, h command.TargetsOrNone, obj, word string) (heldScore, bool) {
	key, name, unknown := scoreboard.FakeKey(h.Selector.Name), h.Selector.Name, h.Selector.Name
	switch found := c.Targets(h.Selector); {
	case len(found) == 1:
		key, _ = player.ScoreKey(found[0])
		name, unknown = found[0].Name(), ""
		if _, ok := found[0].(*player.Player); ok {
			unknown = name
		}
	case len(found) > 1:
		x.Out.Fail(messagekey.CommandsExecuteIfUnlessScoreTargetsTooMany, strconv.Itoa(len(found)))
		x.conditionError(word, commandword.Score, messagekey.CommandsSelectorErrorMoreThanOne)
		return heldScore{}, false
	case h.Selector.Kind != "":
		x.Out.Fail(command.KeyNoTarget)
		x.conditionError(word, commandword.Score, messagekey.CommandsSelectorErrorMoreThanOne)
		return heldScore{}, false
	}
	known := b != nil
	if known {
		_, known = b.Identity(key)
	}
	if !known {
		x.Out.Fail(messagekey.CommandsExecuteIfUnlessScoreTargetsEmpty, unknown)
		return heldScore{}, true
	}
	if !b.HasObjective(obj) {
		x.Out.Fail(messagekey.CommandsExecuteIfUnlessScoreObjectiveNotFound, obj)
		return heldScore{}, true
	}
	v, has := b.Score(obj, key)
	if !has {
		x.Out.Fail(messagekey.CommandsExecuteIfUnlessScoreScoreNotFound, obj, name)
	}
	return heldScore{v: v, has: has}, true
}
