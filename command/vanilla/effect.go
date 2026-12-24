package vanilla

import (
	"strconv"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// BDS 1.26.60's /effect: effect <player> clear [effect],
// effect <player> <effect> [seconds] [amplifier] [hideParticles], and effect <player>
// <effect> infinite [amplifier] [hideParticles]. Read from BDS: the three overloads and
// their argument names. The defaults (30 seconds, level I) and limits are vanilla's
// documented ones, not read from the execute code yet. Like BDS, the target may be any
// entity: a mob takes the effect, any other entity fails with notAMob.

const (
	// effectSeconds is how long an effect lasts when no seconds are given.
	effectSeconds = 30
	// effectMaxSeconds and effectMaxAmplifier are the most the arguments take.
	effectMaxSeconds   = 1000000
	effectMaxAmplifier = 255
	ticksPerSecond     = 20
)

var effectSpec = command.Spec{
	Name: commandname.Effect, Permission: command.GameDirectors,
	Overloads: []command.Runnable{effectClear{}, effectGive{}, effectInfinite{}},
}

// effectClear is /effect <player> clear [effect].
type effectClear struct {
	Player command.Targets
	Clear  command.Literal `cmd:"clear"`
	Effect command.Optional[command.Effect]
}

// effectGive is /effect <player> <effect> [seconds] [amplifier] [hideParticles].
type effectGive struct {
	Player        command.Targets
	Effect        command.Effect
	Seconds       command.Optional[int32]
	Amplifier     command.Optional[int32]
	HideParticles command.Optional[bool] `cmd:"hideParticles"`
}

// effectInfinite is /effect <player> <effect> infinite [amplifier] [hideParticles].
type effectInfinite struct {
	Player        command.Targets
	Effect        command.Effect
	Infinite      command.Literal `cmd:"infinite"`
	Amplifier     command.Optional[int32]
	HideParticles command.Optional[bool] `cmd:"hideParticles"`
}

// Run takes the effect, or every effect, from each target.
func (c effectClear) Run(src command.Source, out *command.Output) {
	var id int32
	var desc string
	if c.Effect.Set {
		e, ok := effectOf(src, string(c.Effect.Value), out)
		if !ok {
			return
		}
		id, desc = e.ID, "%"+e.Description
	}
	onEachHolder(src, out, c.Player.List, func(h effectHolder) (string, []string, bool) {
		if id == 0 {
			if len(h.Effects()) == 0 {
				return messagekey.CommandsEffectFailureNotActiveAll, []string{h.Name()}, false
			}
			h.ClearEffects()
			return messagekey.CommandsEffectSuccessRemovedAll, []string{h.Name()}, true
		}
		if _, ok := h.Effect(id); !ok {
			return messagekey.CommandsEffectFailureNotActive, []string{desc, h.Name()}, false
		}
		h.RemoveEffect(id)
		return messagekey.CommandsEffectSuccessRemoved, []string{desc, h.Name()}, true
	})
}

// Run gives each target the effect for the seconds.
func (c effectGive) Run(src command.Source, out *command.Output) {
	seconds := int32(effectSeconds)
	if c.Seconds.Set {
		seconds = c.Seconds.Value
	}
	if !inRange(out, seconds, 0, effectMaxSeconds) {
		return
	}
	giveEffect(src, out, c.Player, string(c.Effect), seconds*ticksPerSecond, c.Amplifier, c.HideParticles, messagekey.CommandsEffectSuccess, strconv.Itoa(int(seconds)))
}

// Run gives each target the effect for good.
func (c effectInfinite) Run(src command.Source, out *command.Output) {
	giveEffect(src, out, c.Player, string(c.Effect), player.EffectInfinite, c.Amplifier, c.HideParticles, messagekey.CommandsEffectSuccessInfinite, "")
}

// giveEffect is the work of both giving overloads. Seconds of 0 takes the effect away, as
// vanilla's /effect does.
func giveEffect(src command.Source, out *command.Output, targets command.Targets, name string, ticks int32,
	amplifier command.Optional[int32], hide command.Optional[bool], key, seconds string) {
	amp := int32(0)
	if amplifier.Set {
		amp = amplifier.Value
	}
	if !inRange(out, amp, 0, effectMaxAmplifier) {
		return
	}
	e, ok := effectOf(src, name, out)
	if !ok {
		return
	}
	desc, level := "%"+e.Description, strconv.Itoa(int(amp))
	onEachHolder(src, out, targets.List, func(h effectHolder) (string, []string, bool) {
		if ticks == 0 {
			if _, ok := h.Effect(e.ID); !ok {
				return messagekey.CommandsEffectFailureNotActive, []string{desc, h.Name()}, false
			}
			h.RemoveEffect(e.ID)
			return messagekey.CommandsEffectSuccessRemoved, []string{desc, h.Name()}, true
		}
		h.GiveEffect(player.ActiveEffect{ID: e.ID, Amplifier: amp, Duration: ticks, Hidden: hide.Set && hide.Value})
		params := []string{desc, level, h.Name()}
		if seconds != "" {
			params = append(params, seconds)
		}
		return key, params, true
	})
}

// effectOf finds the effect by its enum name through the source's host.
func effectOf(src command.Source, name string, out *command.Output) (player.Effect, bool) {
	if h, ok := player.SourceHost(src); ok {
		if e, ok := h.EffectNamed(name); ok {
			return e, true
		}
	}
	out.Fail(messagekey.CommandsEffectNotFound, name)
	return player.Effect{}, false
}

// effectHolder is a player or a picked entity /effect works on.
type effectHolder interface {
	// Name is the target's name in the command's lines.
	Name() string
	// Effect is the amplifier of the effect with the ID, false when it is not active.
	Effect(id int32) (int32, bool)
	// Effects are the active effects.
	Effects() []player.ActiveEffect
	// GiveEffect gives the effect.
	GiveEffect(e player.ActiveEffect)
	// RemoveEffect takes the effect with the ID away.
	RemoveEffect(id int32)
	// ClearEffects takes every effect away.
	ClearEffects()
}

// onEachHolder runs fn on every target as BDS's /effect does: players through onEach, a
// picked mob at once or, on another region, at its next tick, and any other entity fails with
// commands.effect.failure.notAMob.
func onEachHolder(src command.Source, out *command.Output, targets []command.Target, fn func(h effectHolder) (key string, params []string, ok bool)) {
	if len(targets) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	for _, t := range targets {
		et, ok := t.(player.EntityTarget)
		if !ok {
			continue
		}
		if !et.IsMob() {
			out.Fail(messagekey.CommandsEffectFailureNotAMob, et.Name())
			continue
		}
		if !player.OnSource(src, et) {
			runner, isPlayer := player.SourceReader(src)
			runLater(out, et, func(t command.Target) {
				if key, params, ok := fn(t.(player.EntityTarget)); key != "" && isPlayer && (!ok || runner.Host().GameRules().SendCommandFeedback) {
					runner.Run(func(r *player.Player) { r.MessageTranslated(key, params...) })
				}
			})
			continue
		}
		switch key, params, ok := fn(et); {
		case key == "":
		case ok:
			out.Success(key, params...)
		default:
			out.Fail(key, params...)
		}
	}
	if ps := players(targets); len(ps) > 0 {
		onEach(src, out, ps, func(p *player.Player) (string, []string, bool) { return fn(p) })
	}
}
