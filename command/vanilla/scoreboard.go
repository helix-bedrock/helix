package vanilla

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/scoreboard"
)

// /scoreboard, matching BDS 1.26.70: objectives add/remove/list/setdisplay and players
// set/add/remove/reset/list/test/random/operation, with BDS's messages, limits and
// arithmetic. The rules are in helix-memory's scoreboard research note.

var scoreboardSpec = command.Spec{
	Name: commandname.Scoreboard, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		sbObjectivesAdd{}, sbObjectivesRemove{}, sbObjectivesList{}, sbSetDisplayList{}, sbSetDisplayBelow{},
		sbPlayersSet{}, sbPlayersAdd{}, sbPlayersRemove{}, sbPlayersReset{}, sbPlayersList{},
		sbPlayersTest{}, sbPlayersRandom{}, sbPlayersOperation{},
	},
}

// objectiveName is an objective's name, offered from the scoreboard's objectives.
type objectiveName string

// Type is the list's name, the soft enum BDS fills with the objectives.
func (objectiveName) Type() string { return commandenum.ScoreboardObjectives }

// Dynamic makes the list a soft enum, sent again when objectives change.
func (objectiveName) Dynamic() {}

// Options are the objectives' names.
func (objectiveName) Options(src command.Source) []string {
	b := boardOf(src)
	if b == nil {
		return nil
	}
	objs := b.Objectives()
	out := make([]string, len(objs))
	for i, o := range objs {
		out[i] = o.Name
	}
	return out
}

// criteriaName is an objective's criteria, of which Bedrock has one.
type criteriaName string

// Type is the list's name.
func (criteriaName) Type() string { return commandenum.ScoreboardCriteria }

// Options are the criteria.
func (criteriaName) Options(command.Source) []string { return []string{scoreboard.Criteria} }

// sidebarSlot is a display slot that takes a sort order: list or sidebar.
type sidebarSlot string

// Type is the list's name.
func (sidebarSlot) Type() string { return enumSidebarSlot }

// Options are the slots.
func (sidebarSlot) Options(command.Source) []string {
	return []string{string(scoreboard.List), string(scoreboard.Sidebar)}
}

// belowNameSlot is the belowname display slot, which has no sort order.
type belowNameSlot string

// Type is the list's name.
func (belowNameSlot) Type() string { return enumBelowNameSlot }

// Options are the slots.
func (belowNameSlot) Options(command.Source) []string { return []string{string(scoreboard.BelowName)} }

// sortOrder is ascending or descending.
type sortOrder string

// Type is the list's name.
func (sortOrder) Type() string { return enumSortOrder }

// Options are the orders.
func (sortOrder) Options(command.Source) []string {
	return []string{commandword.Ascending, commandword.Descending}
}

// boardOf is the world's scoreboard as a source reaches it; nil when it cannot.
func boardOf(src command.Source) *scoreboard.Board {
	if h, ok := player.SourceHost(src); ok {
		return h.Scoreboard()
	}
	return nil
}

// refreshObjectives sends the new list of objectives to online players.
func refreshObjectives(src command.Source) {
	if h, ok := player.SourceHost(src); ok {
		h.Commands().RefreshEnum(objectiveName("").Type())
	}
}

// sbObjectivesAdd is /scoreboard objectives add <name> dummy [display name].
type sbObjectivesAdd struct {
	Objectives  command.Literal          `cmd:"objectives"`
	Add         command.Literal          `cmd:"add"`
	Objective   string                   `cmd:"objective"`
	Criteria    criteriaName             `cmd:"criteria"`
	DisplayName command.Optional[string] `cmd:"displayName"`
}

// Run adds the objective.
func (c sbObjectivesAdd) Run(src command.Source, out *command.Output) {
	b := boardOf(src)
	if b == nil {
		out.Fail(keyNoBoard)
		return
	}
	display := c.DisplayName.Value
	if display == "" {
		display = c.Objective
	}
	switch err := b.AddObjective(c.Objective, display, string(c.Criteria)); {
	case err == nil:
		out.Success(messagekey.CommandsScoreboardObjectivesAddSuccess, c.Objective)
		refreshObjectives(src)
	case errors.Is(err, scoreboard.ErrCriteria):
		out.Fail(messagekey.CommandsScoreboardObjectivesAddWrongType, string(c.Criteria))
	case errors.Is(err, scoreboard.ErrExists):
		out.Fail(messagekey.CommandsScoreboardObjectivesAddAlreadyExists, c.Objective)
	case errors.Is(err, scoreboard.ErrName):
		out.Fail(messagekey.CommandsScoreboardObjectivesAddNeedName)
	default:
		out.Fail(keyNoBoard)
	}
}

// sbObjectivesRemove is /scoreboard objectives remove <objective>.
type sbObjectivesRemove struct {
	Objectives command.Literal `cmd:"objectives"`
	Remove     command.Literal `cmd:"remove"`
	Objective  objectiveName   `cmd:"objective"`
}

// Run removes the objective.
func (c sbObjectivesRemove) Run(src command.Source, out *command.Output) {
	b := boardOf(src)
	if b == nil || b.RemoveObjective(string(c.Objective)) != nil {
		out.Fail(keyObjectiveNotFound, string(c.Objective))
		return
	}
	out.Success(messagekey.CommandsScoreboardObjectivesRemoveSuccess, string(c.Objective))
	refreshObjectives(src)
}

// sbObjectivesList is /scoreboard objectives list.
type sbObjectivesList struct {
	Objectives command.Literal `cmd:"objectives"`
	List       command.Literal `cmd:"list"`
}

// Run lists the objectives.
func (sbObjectivesList) Run(src command.Source, out *command.Output) {
	b := boardOf(src)
	var objs []scoreboard.Objective
	if b != nil {
		objs = b.Objectives()
	}
	if len(objs) == 0 {
		out.Fail(messagekey.CommandsScoreboardObjectivesListEmpty)
		return
	}
	slices.SortFunc(objs, func(a, b scoreboard.Objective) int { return strings.Compare(a.Name, b.Name) })
	out.Success(messagekey.CommandsScoreboardObjectivesListCount, strconv.Itoa(len(objs)))
	for _, o := range objs {
		out.Success(messagekey.CommandsScoreboardObjectivesListEntry, o.Name, o.DisplayName, o.Criteria)
	}
}

// sbSetDisplayList is /scoreboard objectives setdisplay <list|sidebar> [objective]
// [ascending|descending].
type sbSetDisplayList struct {
	Objectives command.Literal                 `cmd:"objectives"`
	SetDisplay command.Literal                 `cmd:"setdisplay"`
	Slot       sidebarSlot                     `cmd:"displaySlot"`
	Objective  command.Optional[objectiveName] `cmd:"objective"`
	Order      command.Optional[sortOrder]     `cmd:"sortOrder"`
}

// Run shows or clears the slot.
func (c sbSetDisplayList) Run(src command.Source, out *command.Output) {
	order := scoreboard.Descending
	if c.Order.Set && c.Order.Value == commandword.Ascending {
		order = scoreboard.Ascending
	}
	setDisplay(src, out, scoreboard.Slot(c.Slot), c.Objective, order)
}

// sbSetDisplayBelow is /scoreboard objectives setdisplay belowname [objective].
type sbSetDisplayBelow struct {
	Objectives command.Literal                 `cmd:"objectives"`
	SetDisplay command.Literal                 `cmd:"setdisplay"`
	Slot       belowNameSlot                   `cmd:"displaySlot"`
	Objective  command.Optional[objectiveName] `cmd:"objective"`
}

// Run shows or clears the slot.
func (c sbSetDisplayBelow) Run(src command.Source, out *command.Output) {
	setDisplay(src, out, scoreboard.Slot(c.Slot), c.Objective, scoreboard.Descending)
}

// setDisplay shows an objective in a slot, or clears it when none is given.
func setDisplay(src command.Source, out *command.Output, slot scoreboard.Slot, obj command.Optional[objectiveName], order scoreboard.SortOrder) {
	b := boardOf(src)
	if b == nil {
		out.Fail(keyNoBoard)
		return
	}
	if !obj.Set {
		b.ClearDisplay(slot)
		out.Success(messagekey.CommandsScoreboardObjectivesSetdisplaySuccessCleared, string(slot))
		return
	}
	if b.SetDisplay(slot, string(obj.Value), order) != nil {
		out.Fail(keyObjectiveNotFound, string(obj.Value))
		return
	}
	out.Success(messagekey.CommandsScoreboardObjectivesSetdisplaySuccessSet, string(slot), string(obj.Value))
}

// Message keys several subcommands use.
const (
	// keyObjectiveNotFound is an objective name not on the scoreboard (param: the name).
	keyObjectiveNotFound = messagekey.CommandsScoreboardObjectiveNotFound
	// keyNoBoard is shown when the source reaches no world, as BDS's generic failure.
	keyNoBoard = command.KeyException
	// keyScoreNotFound is a holder without a score (params: holder, objective).
	keyScoreNotFound = messagekey.CommandsScoreboardPlayersScoreNotFound
	// keyListEmpty is a "*" that found no tracked identity.
	keyListEmpty = messagekey.CommandsScoreboardPlayersListEmpty
	// keyOverflow is an operation whose result does not fit a score.
	keyOverflow = messagekey.CommandsScoreboardPlayersOperationIntegerOverflow
)

// offlinePlayerName is what a player identity is called while the player is not online:
// BDS's translation, marked with % so the client translates the parameter.
const offlinePlayerName = "%commands.scoreboard.players.offlinePlayerName"

// holder is one score holder a command acts on, with the name messages give it.
type holder struct {
	// key is its scoreboard key.
	key scoreboard.Key
	// name is what messages call it.
	name string
}

// holders are the score holders a ScoreHolders names, as BDS reads its wildcard target:
// "*" is every identity the scoreboard tracks, a selector the players and entities it
// found, and a name that is no online player's a fake player. ok is false, with the error
// told, when "*" tracks no one.
func holders(src command.Source, out *command.Output, b *scoreboard.Board, h command.ScoreHolders) ([]holder, bool) {
	if h.Wildcard {
		ids := b.Identities()
		if len(ids) == 0 {
			out.Fail(keyListEmpty)
			return nil, false
		}
		list := make([]holder, len(ids))
		for i, id := range ids {
			list[i] = holder{key: id.Key, name: identityName(src, id.Key)}
		}
		return list, true
	}
	if len(h.List) == 0 && h.Selector.Kind == "" {
		return []holder{{key: scoreboard.FakeKey(h.Selector.Name), name: h.Selector.Name}}, true
	}
	list := make([]holder, 0, len(h.List))
	for _, t := range h.List {
		if k, ok := player.ScoreKey(t); ok {
			list = append(list, holder{key: k, name: t.Name()})
		}
	}
	if len(list) == 0 {
		out.Fail(command.KeyNoTarget)
		return nil, false
	}
	return list, true
}

// identityName is the name messages give an identity: the online player's name, the fake
// player's name, an entity's unique ID, or BDS's "Player Offline" for a player who is not
// online.
func identityName(src command.Source, k scoreboard.Key) string {
	switch k.Type {
	case scoreboard.FakePlayer:
		return k.Name
	case scoreboard.Entity:
		return strconv.FormatInt(k.UniqueID, 10)
	}
	if h, ok := player.SourceHost(src); ok {
		for _, p := range h.Online() {
			if pk, _ := player.ScoreKey(p); pk == k {
				return p.Name()
			}
		}
	}
	return offlinePlayerName
}

// writable is the objective a changing subcommand writes to, or false with BDS's error
// told when there is none or its criteria is read-only.
func writable(src command.Source, out *command.Output, obj string) (*scoreboard.Board, bool) {
	b := boardOf(src)
	if b == nil || !b.HasObjective(obj) {
		out.Fail(keyObjectiveNotFound, obj)
		return nil, false
	}
	if b.ReadOnly(obj) {
		out.Fail(messagekey.CommandsScoreboardObjectiveReadOnly, obj)
		return nil, false
	}
	return b, true
}

// sbPlayersSet is /scoreboard players set <player> <objective> <score>.
type sbPlayersSet struct {
	Players   command.Literal      `cmd:"players"`
	Set       command.Literal      `cmd:"set"`
	Holders   command.ScoreHolders `cmd:"player"`
	Objective objectiveName        `cmd:"objective"`
	Score     int32                `cmd:"count"`
}

// Run sets the scores.
func (c sbPlayersSet) Run(src command.Source, out *command.Output) {
	changeScores(src, out, c.Holders, string(c.Objective), commandword.Set, c.Score)
}

// sbPlayersAdd is /scoreboard players add <player> <objective> <count>.
type sbPlayersAdd struct {
	Players   command.Literal      `cmd:"players"`
	Add       command.Literal      `cmd:"add"`
	Holders   command.ScoreHolders `cmd:"player"`
	Objective objectiveName        `cmd:"objective"`
	Count     int32                `cmd:"count"`
}

// Run adds to the scores.
func (c sbPlayersAdd) Run(src command.Source, out *command.Output) {
	changeScores(src, out, c.Holders, string(c.Objective), commandword.Add, c.Count)
}

// sbPlayersRemove is /scoreboard players remove <player> <objective> <count>.
type sbPlayersRemove struct {
	Players   command.Literal      `cmd:"players"`
	Remove    command.Literal      `cmd:"remove"`
	Holders   command.ScoreHolders `cmd:"player"`
	Objective objectiveName        `cmd:"objective"`
	Count     int32                `cmd:"count"`
}

// Run takes from the scores.
func (c sbPlayersRemove) Run(src command.Source, out *command.Output) {
	changeScores(src, out, c.Holders, string(c.Objective), commandword.Remove, c.Count)
}

// changeScores sets, adds or removes n for each holder, a missing score counting as 0.
// A result that does not fit a score skips that holder. One message follows, as BDS
// gives it: the holder and its new score for one, a count for more, nothing when none
// changed.
func changeScores(src command.Source, out *command.Output, h command.ScoreHolders, obj, verb string, n int32) {
	b, ok := writable(src, out, obj)
	if !ok {
		return
	}
	list, ok := holders(src, out, b, h)
	if !ok {
		return
	}
	var last int32
	var name string
	done := 0
	for _, t := range list {
		var v int32
		var err error
		switch verb {
		case commandword.Set:
			v, err = n, b.SetScore(obj, t.key, n)
		case commandword.Add:
			v, err = b.AddScore(obj, t.key, n)
		default:
			v, err = b.RemoveScore(obj, t.key, n)
		}
		if err == nil {
			if done == 0 {
				name, last = t.name, v
			}
			done++
		}
	}
	reportChange(out, verb, obj, done, name, n, last)
}

// changedLines are the answers to a change of scores: for one target and for more.
type changedLines struct{ one, more string }

// changeLines are the answers of set, add and remove, by the word.
var changeLines = map[string]changedLines{
	commandword.Set:    {messagekey.CommandsScoreboardPlayersSetSuccess, messagekey.CommandsScoreboardPlayersSetMultipleSuccess},
	commandword.Add:    {messagekey.CommandsScoreboardPlayersAddSuccess, messagekey.CommandsScoreboardPlayersAddMultipleSuccess},
	commandword.Remove: {messagekey.CommandsScoreboardPlayersRemoveSuccess, messagekey.CommandsScoreboardPlayersRemoveMultipleSuccess},
}

// reportChange gives BDS's one summary line of set, add and remove, after all targets:
// none for no success, the single wording naming the target that worked (with its new
// score) for one, the multiple wording with the count for more.
func reportChange(out *command.Output, verb, obj string, done int, name string, n, last int32) {
	lines := changeLines[verb]
	switch {
	case done == 0:
	case done == 1 && verb == commandword.Set:
		out.Success(lines.one, obj, name, itoa(n))
	case done == 1:
		out.Success(lines.one, itoa(n), obj, name, itoa(last))
	case verb == commandword.Set:
		out.Success(lines.more, obj, strconv.Itoa(done), itoa(n))
	default:
		out.Success(lines.more, itoa(n), obj, strconv.Itoa(done))
	}
}

// reportApplied gives BDS's summary of random and operation: none for no success, the set
// wording with the first target that worked and its score for one, the operation wording
// with the count for more.
func reportApplied(out *command.Output, obj string, done int, name string, first int32) {
	switch done {
	case 0:
	case 1:
		out.Success(messagekey.CommandsScoreboardPlayersSetSuccess, obj, name, itoa(first))
	default:
		out.Success(messagekey.CommandsScoreboardPlayersOperationSuccess, obj, strconv.Itoa(done))
	}
}

// itoa writes a score.
func itoa(v int32) string { return strconv.FormatInt(int64(v), 10) }

// sbPlayersReset is /scoreboard players reset <player> [objective].
type sbPlayersReset struct {
	Players   command.Literal                 `cmd:"players"`
	Reset     command.Literal                 `cmd:"reset"`
	Holders   command.ScoreHolders            `cmd:"player"`
	Objective command.Optional[objectiveName] `cmd:"objective"`
}

// Run takes the scores away: one objective's, or all of them.
func (c sbPlayersReset) Run(src command.Source, out *command.Output) {
	obj := string(c.Objective.Value)
	b := boardOf(src)
	if c.Objective.Set {
		var ok bool
		if b, ok = writable(src, out, obj); !ok {
			return
		}
	}
	if b == nil {
		out.Fail(keyNoBoard)
		return
	}
	list, ok := holders(src, out, b, c.Holders)
	if !ok {
		return
	}
	for _, t := range list {
		if c.Objective.Set {
			_ = b.ResetScore(obj, t.key)
			out.Success(messagekey.CommandsScoreboardPlayersResetscoreSuccess, obj, t.name)
			continue
		}
		b.ResetScores(t.key)
		out.Success(messagekey.CommandsScoreboardPlayersResetSuccess, t.name)
	}
}

// sbPlayersList is /scoreboard players list [playername].
type sbPlayersList struct {
	Players command.Literal                        `cmd:"players"`
	List    command.Literal                        `cmd:"list"`
	Holders command.Optional[command.ScoreHolders] `cmd:"playername"`
}

// Run lists who has scores, or the scores of who is named.
func (c sbPlayersList) Run(src command.Source, out *command.Output) {
	b := boardOf(src)
	if b == nil {
		out.Fail(keyNoBoard)
		return
	}
	if !c.Holders.Set || c.Holders.Value.Wildcard {
		// "*" lists the names on one line, as no name does in BDS.
		ids := b.Identities()
		if len(ids) == 0 {
			out.Fail(keyListEmpty)
			return
		}
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = identityName(src, id.Key)
		}
		out.Success(messagekey.CommandsScoreboardPlayersListCount, strconv.Itoa(len(ids)), strings.Join(names, ", "))
		return
	}
	list, ok := holders(src, out, b, c.Holders.Value)
	if !ok {
		return
	}
	for _, t := range list {
		scores := b.ScoresOf(t.key)
		if len(scores) == 0 {
			out.Fail(messagekey.CommandsScoreboardPlayersListPlayerEmpty, t.name)
			continue
		}
		out.Success(messagekey.CommandsScoreboardPlayersListPlayerCount, strconv.Itoa(len(scores)), t.name)
		for _, s := range scores {
			o, _ := b.Objective(s.Objective)
			out.Success(messagekey.CommandsScoreboardPlayersListPlayerEntry, itoa(s.Value), o.DisplayName, s.Objective)
		}
	}
}

// sbPlayersTest is /scoreboard players test <player> <objective> <min|*> [max|*].
type sbPlayersTest struct {
	Players   command.Literal                       `cmd:"players"`
	Test      command.Literal                       `cmd:"test"`
	Holders   command.ScoreHolders                  `cmd:"player"`
	Objective objectiveName                         `cmd:"objective"`
	Min       command.WildcardInt                   `cmd:"min"`
	Max       command.Optional[command.WildcardInt] `cmd:"max"`
}

// Run tests each holder's score against the range, both ends included.
func (c sbPlayersTest) Run(src command.Source, out *command.Output) {
	obj := string(c.Objective)
	b := boardOf(src)
	if b == nil || !b.HasObjective(obj) {
		out.Fail(keyObjectiveNotFound, obj)
		return
	}
	lo, hi := c.Min.Or(math.MinInt32), int32(math.MaxInt32)
	if c.Max.Set {
		hi = c.Max.Value.Or(math.MaxInt32)
	}
	list, ok := holders(src, out, b, c.Holders)
	if !ok {
		return
	}
	for _, t := range list {
		v, ok := b.Score(obj, t.key)
		switch {
		case !ok:
			out.Fail(keyScoreNotFound, t.name, obj)
		case v < lo || v > hi:
			out.Fail(messagekey.CommandsScoreboardPlayersTestFailed, itoa(v), itoa(lo), itoa(hi))
		default:
			out.Success(messagekey.CommandsScoreboardPlayersTestSuccess, itoa(v), itoa(lo), itoa(hi))
		}
	}
}

// sbPlayersRandom is /scoreboard players random <player> <objective> <min> <max>.
type sbPlayersRandom struct {
	Players   command.Literal      `cmd:"players"`
	Random    command.Literal      `cmd:"random"`
	Holders   command.ScoreHolders `cmd:"player"`
	Objective objectiveName        `cmd:"objective"`
	Min       int32                `cmd:"min"`
	Max       int32                `cmd:"max"`
}

// Run sets each holder's score to a random number from min to max, both included. BDS
// refuses min equal to max too.
func (c sbPlayersRandom) Run(src command.Source, out *command.Output) {
	obj := string(c.Objective)
	b, ok := writable(src, out, obj)
	if !ok {
		return
	}
	if c.Min >= c.Max {
		out.Fail(messagekey.CommandsScoreboardPlayersRandomInvalidRange, itoa(c.Min), itoa(c.Max))
		return
	}
	list, ok := holders(src, out, b, c.Holders)
	if !ok {
		return
	}
	span := uint64(int64(c.Max)-int64(c.Min)) + 1 //nolint:gosec // max > min
	var first int32
	var name string
	done := 0
	for _, t := range list {
		v := int32(int64(c.Min) + int64(rand.Uint64N(span))) //nolint:gosec // within min..max
		if b.SetScore(obj, t.key, v) == nil {
			if done == 0 {
				name, first = t.name, v
			}
			done++
		}
	}
	reportApplied(out, obj, done, name, first)
}

// sbPlayersOperation is /scoreboard players operation <targetName> <targetObjective>
// <operation> <selector> <objective>.
type sbPlayersOperation struct {
	Players         command.Literal      `cmd:"players"`
	Operation       command.Literal      `cmd:"operation"`
	Targets         command.ScoreHolders `cmd:"targetName"`
	TargetObjective objectiveName        `cmd:"targetObjective"`
	Operator        command.Operator     `cmd:"operation"`
	Sources         command.ScoreHolders `cmd:"selector"`
	SourceObjective objectiveName        `cmd:"objective"`
}

// Run applies the operation to each target with each source that has a score, in turn,
// matching BDS: a target without a score starts at 0, an overflow stops with an error and
// leaves that target as it was.
func (c sbPlayersOperation) Run(src command.Source, out *command.Output) {
	tobj, sobj := string(c.TargetObjective), string(c.SourceObjective)
	b, ok := writable(src, out, tobj)
	if !ok {
		return
	}
	if !b.HasObjective(sobj) {
		out.Fail(keyObjectiveNotFound, sobj)
		return
	}
	if c.Operator == "><" && b.ReadOnly(sobj) {
		// A swap writes the source too, so it must be writable as well.
		out.Fail(messagekey.CommandsScoreboardObjectiveReadOnly, sobj)
		return
	}
	if c.Targets.Wildcard && c.Sources.Wildcard {
		out.Fail(messagekey.CommandsScoreboardNoMultiWildcard)
		return
	}
	targets, ok := holders(src, out, b, c.Targets)
	if !ok {
		return
	}
	sourceList, ok := holders(src, out, b, c.Sources)
	if !ok {
		return
	}
	usable := false
	for _, s := range sourceList {
		if _, has := b.Score(sobj, s.key); has {
			usable = true
			break
		}
	}
	if !usable {
		out.Fail(messagekey.CommandsScoreboardAllMatchesFailed)
		return
	}
	var first int32
	var name string
	done := 0
	for _, t := range targets {
		if v, ok := c.apply(out, b, t, sourceList); ok {
			if done == 0 {
				name, first = t.name, v
			}
			done++
		}
	}
	reportApplied(out, tobj, done, name, first)
}

// apply runs the operation on one target with each source in turn, as BDS does: a source
// without a score is told (operation.notFound) and skipped, an overflow is told and
// stops this target, which then does not count. It returns the target's score after.
func (c sbPlayersOperation) apply(out *command.Output, b *scoreboard.Board, t holder, sources []holder) (int32, bool) {
	tobj, sobj := string(c.TargetObjective), string(c.SourceObjective)
	var last int32
	for _, s := range sources {
		sv, has := b.Score(sobj, s.key)
		if !has {
			out.Fail(messagekey.CommandsScoreboardPlayersOperationNotFound, sobj, s.name)
			continue
		}
		tv, _ := b.Score(tobj, t.key)
		nt, ns, err := scoreboard.Operate(string(c.Operator), tv, sv)
		if errors.Is(err, scoreboard.ErrOverflow) {
			out.Fail(keyOverflow)
			return 0, false
		}
		_ = b.SetScore(tobj, t.key, nt)
		if c.Operator == "><" {
			_ = b.SetScore(sobj, s.key, ns)
		}
		last = nt
	}
	return last, true
}
