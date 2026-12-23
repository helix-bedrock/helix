package vanilla

import (
	"strconv"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/daytime"
)

// /time as BDS 1.26.70 has it: set, add, query, pause and resume for the world's clock, and the same after
// "of <clock>" for the clock named, of which there is one, the overworld's. pause and resume stop
// it and let it go on, whatever the dodaylightcycle game rule says. Messages and rules were checked on
// the running server.

var timeSpec = command.Spec{
	Name: commandname.Time, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		timeAdd{}, timeSet{}, timeSetMarker{}, timeQuery{}, timePause{}, timeResume{},
		timeOfAdd{}, timeOfSet{}, timeOfSetMarker{}, timeOfQuery{}, timeOfPause{}, timeOfResume{},
	},
}

// timeSetMarker is /time set <timeMarkerName> [timeMarkerOccurrence].
type timeSetMarker struct {
	Set        command.Literal                    `cmd:"set"`
	Marker     command.TimeMarker                 `cmd:"timeMarkerName"`
	Occurrence command.Optional[markerOccurrence] `cmd:"timeMarkerOccurrence"`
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

// timePause is /time pause.
type timePause struct {
	Pause command.Literal `cmd:"pause"`
}

// timeResume is /time resume.
type timeResume struct {
	Resume command.Literal `cmd:"resume"`
}

// ofClock starts the forms for one clock: of <clockName>.
type ofClock struct {
	Of    command.Literal `cmd:"of"`
	Clock clockName       `cmd:"clockName"`
}

// timeOfSetMarker is /time of <clockName> set <timeMarkerName> [timeMarkerOccurrence].
type timeOfSetMarker struct {
	Clock ofClock       `cmd:",inline"`
	Set   timeSetMarker `cmd:",inline"`
}

// timeOfSet is /time of <clockName> set <amount>.
type timeOfSet struct {
	Clock ofClock `cmd:",inline"`
	Set   timeSet `cmd:",inline"`
}

// timeOfAdd is /time of <clockName> add <amount>.
type timeOfAdd struct {
	Clock ofClock `cmd:",inline"`
	Add   timeAdd `cmd:",inline"`
}

// timeOfPause is /time of <clockName> pause.
type timeOfPause struct {
	Clock ofClock   `cmd:",inline"`
	Pause timePause `cmd:",inline"`
}

// timeOfResume is /time of <clockName> resume.
type timeOfResume struct {
	Clock  ofClock    `cmd:",inline"`
	Resume timeResume `cmd:",inline"`
}

// timeOfQuery is /time of <clockName> query time.
type timeOfQuery struct {
	Clock ofClock         `cmd:",inline"`
	Query command.Literal `cmd:"query"`
	Time  clockQueried    `cmd:"clockQuery"`
}

// clockName is the name of a clock, with or without its namespace.
type clockName string

// Type is BDS's name of the list.
func (clockName) Type() string { return commandenum.WorldClocks }

// Options are the clocks there are.
func (clockName) Options(command.Source) []string { return []string{daytime.OverworldClockName} }

// Dynamic makes the list a soft one, as BDS sends it: any word is read.
func (clockName) Dynamic() {}

// clockQueried is what can be asked of a single clock: its time.
type clockQueried string

// Type is BDS's name of the list.
func (clockQueried) Type() string { return commandenum.ClockTimeQuery }

// markerOccurrence says which day's marker the clock goes to.
type markerOccurrence string

// Type is BDS's name of the list.
func (markerOccurrence) Type() string { return commandenum.TimeMarkerOccurrence }

// timeQueried is what /time query tells.
type timeQueried string

const (
	// queryTime is the time of the world's clock, which goes on counting day after day.
	queryTime     timeQueried = commandword.Time
	queryGametime timeQueried = commandword.Gametime
	queryDay      timeQueried = commandword.Day
)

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

// exists reports whether there is such a clock, and tells the source when there is none.
func (c ofClock) exists(out *command.Output) bool {
	if identifier.Full(string(c.Clock)) == daytime.OverworldClockName {
		return true
	}
	out.Fail(messagekey.CommandsTimeClockFailed, string(c.Clock))
	return false
}

// setTime sets the time and tells everyone online.
func setTime(h *player.Host, time int32, out *command.Output) {
	h.SetTime(time)
	out.Success(messagekey.CommandsTimeClockSet, daytime.OverworldClockName, itoa(time))
}

// Run moves the clock to the named time of day: the next one, the last one or that of the day
// it shows.
func (c timeSetMarker) Run(src command.Source, out *command.Output) {
	h, clock := worldClock(src, out)
	if h == nil {
		return
	}
	at, ok := daytime.MarkerTime(string(c.Marker))
	if !ok {
		out.Fail(messagekey.CommandsTimeClockTimemarkerFailed, string(c.Marker), daytime.OverworldClockName)
		return
	}
	now := clock.Time()
	switch c.Occurrence.Value {
	case commandword.Previous:
		if at, ok = daytime.PreviousOccurrence(now, at); !ok {
			out.Fail(messagekey.CommandsTimeClockTimemarkerPreviousFailed, string(c.Marker), daytime.OverworldClockName)
			return
		}
	case commandword.Stay:
		at = daytime.SameDay(now, at)
	default:
		at = daytime.NextOccurrence(now, at)
	}
	setTime(h, at, out)
}

// Run sets the clock to a number of ticks.
func (c timeSet) Run(src command.Source, out *command.Output) {
	if h, _ := worldClock(src, out); h != nil && atLeast(out, c.Amount, 0) {
		setTime(h, c.Amount, out)
	}
}

// Run moves the clock on, or back with a number below 0.
func (c timeAdd) Run(src command.Source, out *command.Output) {
	h, clock := worldClock(src, out)
	if h == nil {
		return
	}
	now := clock.Time()
	if !atLeast(out, c.Amount, -now) {
		return
	}
	now = daytime.Added(now, c.Amount)
	h.SetTime(now)
	out.Success(messagekey.CommandsTimeClockAdded, itoa(c.Amount), daytime.OverworldClockName, itoa(now))
}

// atLeast refuses a number that would take the clock below 0: least is the lowest it may be.
func atLeast(out *command.Output, n, least int32) bool {
	if n >= least {
		return true
	}
	out.Fail(messagekey.CommandsTimeClockNumTooSmall, itoa(least))
	return false
}

// tellTime tells the time of the clock.
func tellTime(clock *daytime.Clock, out *command.Output) {
	out.Success(messagekey.CommandsTimeClockQueryTime, daytime.OverworldClockName, itoa(clock.Time()))
}

// Run tells the clock's time, the time of day, the world's age or the day.
func (c timeQuery) Run(src command.Source, out *command.Output) {
	h, clock := worldClock(src, out)
	if h == nil {
		return
	}
	switch c.Time {
	case queryTime:
		tellTime(clock, out)
	case queryGametime:
		out.Success(messagekey.CommandsTimeQueryGametime, strconv.FormatInt(h.Overworld().CurrentTick(), 10))
	case queryDay:
		out.Success(messagekey.CommandsTimeQueryDay, itoa(clock.Time()/daytime.DayLength))
	default:
		out.Success(messagekey.CommandsTimeQueryDaytime, itoa(clock.Time()%daytime.DayLength))
	}
}

// setPaused stops the clock or lets it go on and tells its time, also when it did so already.
func setPaused(src command.Source, out *command.Output, paused bool, message string) {
	h, clock := worldClock(src, out)
	if h == nil {
		return
	}
	h.SetTimePaused(paused)
	out.Success(message, daytime.OverworldClockName, itoa(clock.Time()))
}

// Run stops the clock.
func (timePause) Run(src command.Source, out *command.Output) {
	setPaused(src, out, true, messagekey.CommandsTimeClockPaused)
}

// Run lets the clock go on.
func (timeResume) Run(src command.Source, out *command.Output) {
	setPaused(src, out, false, messagekey.CommandsTimeClockResumed)
}

// Run stops the clock named.
func (c timeOfPause) Run(src command.Source, out *command.Output) {
	if c.Clock.exists(out) {
		c.Pause.Run(src, out)
	}
}

// Run lets the clock named go on.
func (c timeOfResume) Run(src command.Source, out *command.Output) {
	if c.Clock.exists(out) {
		c.Resume.Run(src, out)
	}
}

// Run sets the clock named to a marker.
func (c timeOfSetMarker) Run(src command.Source, out *command.Output) {
	if c.Clock.exists(out) {
		c.Set.Run(src, out)
	}
}

// Run sets the clock named.
func (c timeOfSet) Run(src command.Source, out *command.Output) {
	if c.Clock.exists(out) {
		c.Set.Run(src, out)
	}
}

// Run moves the clock named.
func (c timeOfAdd) Run(src command.Source, out *command.Output) {
	if c.Clock.exists(out) {
		c.Add.Run(src, out)
	}
}

// Run tells the time of the clock named.
func (c timeOfQuery) Run(src command.Source, out *command.Output) {
	if !c.Clock.exists(out) {
		return
	}
	if h, clock := worldClock(src, out); h != nil {
		tellTime(clock, out)
	}
}
