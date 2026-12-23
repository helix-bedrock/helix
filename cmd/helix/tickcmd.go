package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/helix-bedrock/helix-data/commandword"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// tickCommand is the operators' command for the world's ticks: their rate, freezing,
// stepping and sprinting. Helix's own; BDS has no such command.
const tickCommand = "tick"

const (
	// tickTicksPerSecond is how many ticks a time of one second ("1s") is.
	tickTicksPerSecond = 20
	// tickTicksPerDay is how many ticks a time of one day ("1d") is.
	tickTicksPerDay = 24000
)

// tickUsage is the answer to a /tick that cannot be read.
const tickUsage = "Use: /tick query, /tick rate <1-10000>, /tick freeze, /tick unfreeze, /tick step [time|stop], /tick sprint <time|stop>. A time is ticks (20 or 20t), seconds (5s) or days (1d)."

// tickForms are the forms of /tick, each word offered once.
func tickForms() []testForm {
	return []testForm{
		form(command.Lit(commandword.Query)),
		form(command.Lit(wordRate), decimal("rate")),
		form(command.Lit(wordFreeze)),
		form(command.Lit(wordUnfreeze)),
		form(command.Lit(wordStep), command.Lit(commandword.Stop)),
		form(command.Lit(wordStep), command.Opt("time", "")),
		form(command.Lit(wordSprint), command.Lit(commandword.Stop)),
		form(command.Lit(wordSprint), word("time")),
	}
}

// parseTickTime reads a time as ticks: a bare number or one ending in t is ticks, s seconds
// (20 ticks each), d days (24000 ticks each); decimals are allowed ("0.5d") and the result
// is rounded. False for anything else, and for times below one tick or over
// world.MaxTickRun.
func parseTickTime(text string) (int64, bool) {
	scale := 1.0
	switch {
	case strings.HasSuffix(text, "t"):
		text = strings.TrimSuffix(text, "t")
	case strings.HasSuffix(text, "s"):
		text, scale = strings.TrimSuffix(text, "s"), tickTicksPerSecond
	case strings.HasSuffix(text, "d"):
		text, scale = strings.TrimSuffix(text, "d"), tickTicksPerDay
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	ticks := math.Round(v * scale)
	if ticks < 1 || ticks > world.MaxTickRun {
		return 0, false
	}
	return int64(ticks), true
}

// tickMillis writes a duration as milliseconds with two decimals, such as "3.25".
func tickMillis(d time.Duration) string {
	return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 2, 64)
}

// tickStateSays is the state line of /tick query: what the ticks are doing, with the ticks
// left of a step or sprint.
func tickStateSays(st world.TickState) string {
	switch st.Mode {
	case world.TickFrozen:
		return ticksFrozen
	case world.TickStepping:
		return fmt.Sprintf("frozen, stepping (%d ticks left)", st.Left)
	case world.TickSprinting:
		return fmt.Sprintf("sprinting (%d ticks left, then %s)", st.Left, st.Resume)
	}
	return ticksRunning
}

// tickQuery is the answer of /tick query: the target rate and state, then the measured tick
// times against the target.
func tickQuery(h *player.Host) string {
	st, times := h.TickState(), h.TickTimes()
	var b strings.Builder
	fmt.Fprintf(&b, "Target rate: %g ticks a second (%s ms a tick). State: %s.", h.TickRate(), tickMillis(st.Length), tickStateSays(st))
	if times.Samples == 0 {
		b.WriteString("\nNo tick has been measured yet.")
		return b.String()
	}
	fmt.Fprintf(&b, "\nAverage %s ms a tick; P50 %s, P95 %s, P99 %s ms (last %d region ticks).",
		tickMillis(times.Mean), tickMillis(times.P50), tickMillis(times.P95), tickMillis(times.P99), times.Samples)
	switch {
	case st.Mode == world.TickSprinting:
		b.WriteString("\nSprinting: ticks run as fast as they can.")
	case times.Mean <= st.Length:
		b.WriteString("\nThe server keeps up with the target.")
	default:
		fmt.Fprintf(&b, "\n§cThe server does not keep up: a tick takes %s ms longer than the target.", tickMillis(times.Mean-st.Length))
	}
	return b.String()
}

// tickSprintSays is the report of a sprint that ended.
func tickSprintSays(r world.SprintResult) string {
	after := ticksRunning
	if r.Frozen {
		after = ticksFrozen
	}
	how := "Sprint done"
	if !r.Complete {
		how = "Sprint ended early"
	}
	return fmt.Sprintf("%s: %d of %d ticks in %s ms, %.0f ticks a second, %s ms a tick. The world is %s again.",
		how, r.Ran, r.Ticks, tickMillis(r.Took), r.TPS(), tickMillis(r.PerTick()), after)
}

// tickError is what the player is told when a tick state call fails.
func tickError(err error) string {
	switch {
	case errors.Is(err, player.ErrTickStateCancelled):
		return "§cA plugin refused the change."
	case errors.Is(err, world.ErrNotFrozen):
		return "§cThe world is not frozen: /tick step only works after /tick freeze."
	case errors.Is(err, world.ErrSprinting):
		return "§cA sprint is running; /tick sprint stop ends it."
	case errors.Is(err, world.ErrTickCount):
		return fmt.Sprintf("§cThe time must be 1 to %d ticks.", world.MaxTickRun)
	}
	return "§c" + err.Error()
}

// tickTold answers the runner with text and shows it to the other operators online.
func tickTold(p *player.Player, text string) string {
	p.Host().TellOperators(p.Name(), p, text)
	return text
}

// tickRun is /tick: query, rate <rate>, freeze, unfreeze, step [time|stop] and sprint
// <time|stop>. Every change is answered to the runner and shown to the operators online.
func tickRun(p *player.Player, args []string) string {
	if len(args) == 0 {
		return tickUsage
	}
	h := p.Host()
	switch args[0] {
	case commandword.Query:
		return tickQuery(h)
	case wordRate:
		if len(args) < 2 {
			return tickUsage
		}
		v, err := strconv.ParseFloat(args[1], 64)
		if err != nil || v < player.MinTickRate || v > player.MaxTickRate {
			return fmt.Sprintf("§cThe rate must be %g to %g ticks a second.", player.MinTickRate, player.MaxTickRate)
		}
		return tickTold(p, tickRateSays(h.SetTickRate(v)))
	case wordFreeze:
		changed, err := h.FreezeTicks()
		switch {
		case err != nil:
			return tickError(err)
		case h.TickState().Mode == world.TickSprinting:
			return tickTold(p, "The world will be frozen when the sprint ends.")
		case !changed:
			return "The world is frozen already."
		}
		return tickTold(p, "The world is frozen: mobs, items, projectiles, block ticks, redstone, liquids, the time of day and the weather stand still. Players and what they ride are not frozen. Clients are not told of a freeze by the game, so a thing in motion may slide a little before it stops.")
	case wordUnfreeze:
		changed, err := h.UnfreezeTicks()
		switch {
		case err != nil:
			return tickError(err)
		case h.TickState().Mode == world.TickSprinting:
			return tickTold(p, "The world will run normally when the sprint ends.")
		case !changed:
			return "The world is not frozen."
		}
		return tickTold(p, "The world runs again.")
	case wordStep:
		return tickStep(p, h, args[1:])
	case wordSprint:
		return tickSprint(p, h, args[1:])
	}
	return tickUsage
}

// tickRateSays is the answer to a rate that was set.
func tickRateSays(rate float64) string {
	text := fmt.Sprintf("The world now aims for %g ticks a second (%gx normal).", rate, rate/world.MaxTPS)
	if rate > 1000 {
		text += " Above about 1000 the system's timers and the regions' own work decide what is reached; /tick query shows it."
	}
	return text
}

// tickStep is /tick step [time|stop] (args from after "step").
func tickStep(p *player.Player, h *player.Host, args []string) string {
	if len(args) > 0 && args[0] == commandword.Stop {
		stopped, err := h.StopStepTicks()
		switch {
		case err != nil:
			return tickError(err)
		case !stopped:
			return "No step is running."
		}
		return tickTold(p, "The step was stopped; the world is frozen.")
	}
	n := int64(1)
	if len(args) > 0 && args[0] != "" {
		var ok bool
		if n, ok = parseTickTime(args[0]); !ok {
			return tickError(world.ErrTickCount) + " " + tickUsage
		}
	}
	if err := h.StepTicks(n); err != nil {
		return tickError(err)
	}
	return tickTold(p, fmt.Sprintf("Stepping %d ticks, then the world is frozen again.", n))
}

// tickSprint is /tick sprint <time|stop> (args from after "sprint"). The report of the
// sprint's end goes to the runner and the operators when it ends.
func tickSprint(p *player.Player, h *player.Host, args []string) string {
	if len(args) == 0 {
		return tickUsage
	}
	if args[0] == commandword.Stop {
		stopped, err := h.StopSprintTicks()
		switch {
		case err != nil:
			return tickError(err)
		case !stopped:
			return "No sprint is running."
		}
		// The sprint's own report follows.
		return ""
	}
	n, ok := parseTickTime(args[0])
	if !ok {
		return tickError(world.ErrTickCount) + " " + tickUsage
	}
	replaced := h.TickState().Mode == world.TickSprinting
	name := p.Name()
	err := h.SprintTicks(n, func(r world.SprintResult) {
		text := tickSprintSays(r)
		h.TellOperators(name, p, text)
		p.Run(func(p *player.Player) { p.Message(text) })
	})
	if err != nil {
		return tickError(err)
	}
	if replaced {
		return tickTold(p, fmt.Sprintf("Sprinting %d ticks in place of the sprint that was running.", n))
	}
	return tickTold(p, fmt.Sprintf("Sprinting %d ticks as fast as the server can.", n))
}
