package vanilla

import (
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
// objective is an error and counts as no score; no score fails if and passes unless.

// optScore is Option_Condition_Score: "score".
type optScore struct{}

// enum is the list's name.
func (optScore) enum() string { return commandenum.OptionConditionScore }

// scoreMatches is the word before the range of a score test. BDS's list of it goes by another name.
type scoreMatches string

// Type is the list's name.
func (scoreMatches) Type() string { return enumScoreMatches }

// Options is the one word.
func (scoreMatches) Options(command.Source) []string { return []string{commandword.Matches} }

// executeIfScore is /execute if|unless score <target> <objective> <operation> <source>
// <objective> [chain].
type executeIfScore struct {
	Subcommand          execWord[optIfUnless]
	SecondarySubcommand execWord[optScore] `cmd:"secondary subcommand"`
	Target              command.ScoreHolders
	TargetObjective     objectiveName `cmd:"objective"`
	Operation           command.CompareOperator
	Source              command.ScoreHolders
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
	Target              command.ScoreHolders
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

// scoreOf is the score of the one holder h names, as seen from the context. A missing
// objective or score tells BDS's error and is no score. It is false, with BDS's errors told and the
// test failed, when h names no one or more than one.
func (x *ExecuteRun) scoreOf(c *player.ContextSource, b *scoreboard.Board, h command.ScoreHolders, obj, word string) (heldScore, bool) {
	if b == nil || !b.HasObjective(obj) {
		x.Out.Fail(messagekey.CommandsExecuteIfUnlessScoreObjectiveNotFound, obj)
		return heldScore{}, true
	}
	var keys []scoreboard.Key
	var names []string
	switch {
	case h.Wildcard:
		for _, id := range b.Identities() {
			keys, names = append(keys, id.Key), append(names, identityName(c, id.Key))
		}
	default:
		found := c.Targets(h.Selector)
		if len(found) == 0 && h.Selector.Kind == "" {
			keys, names = append(keys, scoreboard.FakeKey(h.Selector.Name)), append(names, h.Selector.Name)
		}
		for _, t := range found {
			if k, ok := player.ScoreKey(t); ok {
				keys, names = append(keys, k), append(names, t.Name())
			}
		}
	}
	switch {
	case len(keys) == 0:
		x.conditionError(word, commandword.Score, messagekey.CommandsExecuteIfUnlessScoreTargetsEmpty)
		return heldScore{}, false
	case len(keys) > 1:
		x.conditionError(word, commandword.Score, messagekey.CommandsExecuteIfUnlessScoreTargetsTooMany)
		return heldScore{}, false
	}
	v, has := b.Score(obj, keys[0])
	if !has {
		// BDS tells it, then the test fails (unless passes).
		x.Out.Fail(messagekey.CommandsExecuteIfUnlessScoreScoreNotFound, obj, names[0])
	}
	return heldScore{v: v, has: has}, true
}
