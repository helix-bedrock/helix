package vanilla

import (
	"strconv"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/daytime"
)

// /time set <time name or number>, /time add <number> and /time query
// <time|daytime|gametime|day>, with BDS's messages. BDS's newer forms for single clocks are not
// built, and the numbers BDS refuses were not checked.

var timeSpec = command.Spec{
	Name: commandname.Time, Permission: command.GameDirectors,
	Overloads: []command.Runnable{timeSetName{}, timeSet{}, timeAdd{}, timeQuery{}},
}

// timeSetName is /time set <sunrise|day|noon|sunset|night|midnight>.
type timeSetName struct {
	Set  command.Literal  `cmd:"set"`
	Time command.TimeSpec `cmd:"time"`
}

// timeSet is /time set <amount>.
type timeSet struct {
	Set    command.Literal `cmd:"set"`
	Amount int32           `cmd:"amount"`
}

// timeAdd is /time add <amount>.
type timeAdd struct {
	Add    command.Literal `cmd:"add"`
	Amount int32           `cmd:"amount"`
}

// timeQuery is /time query <time|daytime|gametime|day>.
type timeQuery struct {
	Query command.Literal `cmd:"query"`
	Time  timeQueried     `cmd:"time"`
}

// timeQueried is what /time query tells.
type timeQueried string

const (
	// queryTime is the time of the world's clock, which goes on counting day after day.
	queryTime     timeQueried = commandword.Time
	queryDaytime  timeQueried = commandword.Daytime
	queryGametime timeQueried = commandword.Gametime
	queryDay      timeQueried = commandword.Day
)

// timeLines are the answers to what can be asked.
var timeLines = map[timeQueried]string{
	queryDaytime: messagekey.CommandsTimeQueryDaytime, queryGametime: messagekey.CommandsTimeQueryGametime, queryDay: messagekey.CommandsTimeQueryDay,
}

// Type is the list's name.
func (timeQueried) Type() string { return commandenum.TimeQuery2 }

// worldClock is the clock of the world the command runs in, with the host it belongs to.
func worldClock(src command.Source, out *command.Output) (*player.Host, *daytime.Clock) {
	h, ok := player.SourceHost(src)
	if !ok || h.Clock() == nil {
		out.Fail(messagekey.CommandsGenericDimensionNotFound)
		return nil, nil
	}
	return h, h.Clock()
}

// setTime sets the time and tells everyone online.
func setTime(h *player.Host, time int32, out *command.Output, key string, n int32) {
	h.SetTime(time)
	out.Success(key, strconv.Itoa(int(n)))
}

// Run moves on to the next time of day with the name.
func (c timeSetName) Run(src command.Source, out *command.Output) {
	h, clock := worldClock(src, out)
	if h == nil {
		return
	}
	at, ok := daytime.MarkerTime(string(c.Time))
	if !ok {
		out.Fail(command.KeyNum, string(c.Time))
		return
	}
	time := daytime.NextOccurrence(clock.Time(), at)
	setTime(h, time, out, messagekey.CommandsTimeSet, time)
}

// Run sets the clock to a number of ticks.
func (c timeSet) Run(src command.Source, out *command.Output) {
	if h, _ := worldClock(src, out); h != nil && notNegative(out, c.Amount) {
		setTime(h, c.Amount, out, messagekey.CommandsTimeSet, c.Amount)
	}
}

// Run moves the clock on.
func (c timeAdd) Run(src command.Source, out *command.Output) {
	if h, clock := worldClock(src, out); h != nil && notNegative(out, c.Amount) {
		setTime(h, daytime.Added(clock.Time(), c.Amount), out, messagekey.CommandsTimeAdded, c.Amount)
	}
}

// notNegative refuses a number below 0: the clock never goes there.
func notNegative(out *command.Output, n int32) bool {
	if n >= 0 {
		return true
	}
	out.Fail(messagekey.CommandsGenericNumTooSmall, strconv.Itoa(int(n)), "0")
	return false
}

// Run tells the clock's time, the time of day, the world's age or the day.
func (c timeQuery) Run(src command.Source, out *command.Output) {
	h, clock := worldClock(src, out)
	if h == nil {
		return
	}
	var n int64
	switch c.Time {
	case queryTime:
		out.Success(messagekey.CommandsTimeClockQueryTime, daytime.OverworldClockName, itoa(clock.Time()))
		return
	case queryGametime:
		n = h.Overworld().CurrentTick()
	case queryDay:
		n = int64(clock.Time() / daytime.DayLength)
	default:
		n = int64(clock.Time() % daytime.DayLength)
	}
	out.Success(timeLines[c.Time], strconv.FormatInt(n, 10))
}
