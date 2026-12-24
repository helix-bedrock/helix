package vanilla

import (
	"strconv"
	"strings"
	"time"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/function"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// scheduleSpec is /schedule as BDS 1.26.70 has it: functions run some time from now, or once an area is
// loaded. Both are saved with the world.
var scheduleSpec = command.Spec{
	Name: commandname.Schedule, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		schDelay[schTicks]{}, schDelay[schLetterTicks]{}, schDelay[schSeconds]{}, schDelay[schDays]{}, schDelayClear{}, schClear{},
		schAreaBox{}, schAreaCircle{}, schAreaTicking{}, schAreaClearTicking{}, schAreaClearFunction{},
	},
}

type (
	schDelayKind        struct{}
	schDelayModeKind    struct{}
	schAreaKind         struct{}
	schAddKind          struct{}
	schRemoveKind       struct{}
	schClearKind        struct{}
	schCircleKind       struct{}
	schTickingKind      struct{}
	schClearTickingKind struct{}
	schClearFuncKind    struct{}
)

func (schDelayKind) enum() string        { return commandenum.ScheduleActionDelay }
func (schDelayModeKind) enum() string    { return commandenum.DelayMode }
func (schAreaKind) enum() string         { return commandenum.ScheduleActionOnAreaLoaded }
func (schAddKind) enum() string          { return commandenum.RequestActionAdd }
func (schRemoveKind) enum() string       { return commandenum.RequestActionClear }
func (schClearKind) enum() string        { return commandenum.ScheduleActionClear }
func (schCircleKind) enum() string       { return commandenum.CircleArea }
func (schTickingKind) enum() string      { return commandenum.TickingArea }
func (schClearTickingKind) enum() string { return commandenum.TickingAreaName }
func (schClearFuncKind) enum() string    { return commandenum.FunctionName }

// schTime is a time as /schedule takes it, one type for each letter it may end in.
type schTime interface {
	~int32
	// ticks is how many game ticks it is.
	ticks() int64
}

type (
	// schTicks is a time in ticks without a letter.
	schTicks int32
	// schLetterTicks, schSeconds and schDays are times written 5t, 5s and 5d.
	schLetterTicks int32
	schSeconds     int32
	schDays        int32
)

// Suffix is the letter for ticks.
func (schLetterTicks) Suffix() string { return "t" }

// Suffix is the letter for seconds.
func (schSeconds) Suffix() string { return "s" }

// Suffix is the letter for days.
func (schDays) Suffix() string { return "d" }

func (t schTicks) ticks() int64       { return int64(t) }
func (t schLetterTicks) ticks() int64 { return int64(t) }
func (t schSeconds) ticks() int64     { return int64(t) * int64(time.Second/world.TickDuration) }
func (t schDays) ticks() int64        { return int64(t) * daytime.DayLength }

// schDelay is /schedule delay add <function> <time> [replace|append].
type schDelay[T schTime] struct {
	Delay    fixedWord[schDelayKind]                       `cmd:"mode"`
	Add      fixedWord[schAddKind]                         `cmd:"condition"`
	Function functionPath                                  `cmd:"function"`
	Time     T                                             `cmd:"time"`
	Mode     command.Optional[fixedWord[schDelayModeKind]] `cmd:"DelayMode"`
}

// Run sets the function to run; one set to run at once is not told of here.
func (c schDelay[T]) Run(src command.Source, out *command.Output) {
	h, f, ok := c.Function.find(src, out)
	if !ok {
		return
	}
	ticks := c.Time.ticks()
	if ticks < 0 {
		out.Fail(messagekey.CommandsScheduleDelayNegativeTime)
		return
	}
	at := h.ScheduleFunction(f, ticks, c.Mode.Value != commandword.Append)
	if ticks > 0 {
		out.Success(messagekey.CommandsScheduleDelayFunctionQueued, f.Name, strconv.FormatInt(ticks, 10), strconv.FormatInt(at, 10))
	}
}

// schDelayClear is /schedule delay clear <function>.
type schDelayClear struct {
	Delay    fixedWord[schDelayKind]  `cmd:"mode"`
	Clear    fixedWord[schRemoveKind] `cmd:"condition"`
	Function functionPath             `cmd:"function"`
}

// Run takes the function's times away, and as on BDS the areas it waits for too.
func (c schDelayClear) Run(src command.Source, out *command.Output) {
	schClear{Function: c.Function}.Run(src, out)
}

// schClear is /schedule clear <function>.
type schClear struct {
	Clear    fixedWord[schClearKind] `cmd:"mode"`
	Function functionPath            `cmd:"function"`
}

// Run takes away all the function was set to run at and for.
func (c schClear) Run(src command.Source, out *command.Output) {
	h, f, ok := c.Function.find(src, out)
	if !ok {
		return
	}
	schCleared(out, h.FunctionSchedule().Clear(f.Name), f.Name)
}

// schCleared answers how often a function was taken away.
func schCleared(out *command.Output, n int, name string) {
	if n == 0 {
		out.Fail(messagekey.CommandsScheduleClearFailure, name)
		return
	}
	out.Success(messagekey.CommandsScheduleClearSuccess, strconv.Itoa(n), name)
}

// schAreaBox is /schedule on_area_loaded add <from> <to> <function>.
type schAreaBox struct {
	Area     fixedWord[schAreaKind] `cmd:"mode"`
	Add      fixedWord[schAddKind]  `cmd:"condition"`
	From     command.BlockPosition  `cmd:"from"`
	To       command.BlockPosition  `cmd:"to"`
	Function functionPath           `cmd:"function"`
}

// Run has the function run once the chunks between the two blocks are loaded.
func (c schAreaBox) Run(src command.Source, out *command.Output) {
	from, to := c.From.Resolve(src), c.To.Resolve(src)
	lo, _ := player.ChunkSquare(min(from[0], to[0]), min(from[2], to[2]), 0)
	hi, _ := player.ChunkSquare(max(from[0], to[0]), max(from[2], to[2]), 0)
	runWhenLoaded(src, out, c.Function, function.Area{Kind: function.Box, Lo: lo, Hi: hi})
}

// schAreaCircle is /schedule on_area_loaded add circle <center> <radius> <function>.
type schAreaCircle struct {
	Area     fixedWord[schAreaKind]   `cmd:"mode"`
	Add      fixedWord[schAddKind]    `cmd:"condition"`
	Circle   fixedWord[schCircleKind] `cmd:"type"`
	Center   command.BlockPosition    `cmd:"center"`
	Radius   int32                    `cmd:"radius"`
	Function functionPath             `cmd:"function"`
}

// Run has the function run once the chunks within the radius are loaded.
func (c schAreaCircle) Run(src command.Source, out *command.Output) {
	area := function.Area{Kind: function.Circle}
	if c.Radius >= 0 {
		at := c.Center.Resolve(src)
		area.Lo, area.Hi = player.ChunkSquare(at[0], at[2], c.Radius)
	} else if _, _, ok := c.Function.find(src, out); ok {
		out.Fail(command.KeyRadiusNegative)
		return
	} else {
		return
	}
	runWhenLoaded(src, out, c.Function, area)
}

// schAreaTicking is /schedule on_area_loaded add tickingarea <name> <function>.
type schAreaTicking struct {
	Area     fixedWord[schAreaKind]    `cmd:"mode"`
	Add      fixedWord[schAddKind]     `cmd:"condition"`
	Ticking  fixedWord[schTickingKind] `cmd:"type"`
	Name     string                    `cmd:"name"`
	Function functionPath              `cmd:"function"`
}

// Run has the function run once the ticking area is loaded, which need not be there yet.
func (c schAreaTicking) Run(src command.Source, out *command.Output) {
	runWhenLoaded(src, out, c.Function, function.Area{Kind: function.TickingArea, Name: c.Name})
}

// runWhenLoaded has a function run once an area is loaded, and answers unless that is now.
func runWhenLoaded(src command.Source, out *command.Output, name functionPath, area function.Area) {
	if h, f, ok := name.find(src, out); ok && !h.RunWhenLoaded(src, f, area) {
		out.Success(messagekey.CommandsScheduleFunctionQueued)
	}
}

// schAreaClearTicking is /schedule on_area_loaded clear tickingarea <name> [function].
type schAreaClearTicking struct {
	Area     fixedWord[schAreaKind]         `cmd:"mode"`
	Clear    fixedWord[schRemoveKind]       `cmd:"condition"`
	Ticking  fixedWord[schClearTickingKind] `cmd:"cleartype"`
	Name     string                         `cmd:"name"`
	Function command.Optional[functionPath] `cmd:"function"`
}

// Run takes away what waits for a ticking area of that name in the source's dimension, or one function
// of it.
func (c schAreaClearTicking) Run(src command.Source, out *command.Output) {
	h, d, ok := tickingAreaHost(src, out)
	if !ok {
		return
	}
	if c.Function.Set {
		if _, _, ok := c.Function.Value.find(src, out); !ok {
			return
		}
	}
	name := string(c.Function.Value)
	n := h.FunctionSchedule().ClearWaiting(func(w function.Waiting) bool {
		return c.waitsFor(w, d.ID()) && (!c.Function.Set || w.Function == name)
	})
	switch {
	case c.Function.Set && n == 0:
		out.Fail(messagekey.CommandsScheduleTickingareaFuncClearFailure, c.Name, name)
	case c.Function.Set:
		out.Success(messagekey.CommandsScheduleTickingareaFuncClearSuccess, strconv.Itoa(n), c.Name, name)
	case n == 0:
		out.Fail(messagekey.CommandsScheduleTickingareaClearFailure, c.Name)
	default:
		out.Success(messagekey.CommandsScheduleTickingareaClearSuccess, strconv.Itoa(n), c.Name)
	}
}

// waitsFor reports whether a function waits for the ticking area named, in dimension dim.
func (c schAreaClearTicking) waitsFor(w function.Waiting, dim mcdb.Dimension) bool {
	return w.Dimension == dim && w.Area.Kind == function.TickingArea && strings.EqualFold(w.Area.Name, c.Name)
}

// schAreaClearFunction is /schedule on_area_loaded clear function <function>.
type schAreaClearFunction struct {
	Area     fixedWord[schAreaKind]      `cmd:"mode"`
	Clear    fixedWord[schRemoveKind]    `cmd:"condition"`
	Kind     fixedWord[schClearFuncKind] `cmd:"cleartype"`
	Function functionPath                `cmd:"function"`
}

// Run takes away every area the function waits for.
func (c schAreaClearFunction) Run(src command.Source, out *command.Output) {
	h, f, ok := c.Function.find(src, out)
	if !ok {
		return
	}
	n := h.FunctionSchedule().ClearWaiting(func(w function.Waiting) bool { return w.Function == f.Name })
	schCleared(out, n, f.Name)
}
