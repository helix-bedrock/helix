package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
)

// helpReach is how far from a killed mob the mobs that help its killer are looked for: farther
// than any mob keeps after a target that has minecraft:combat_regeneration.
const helpReach = 32

// HelpKiller gives killer, which just killed the mob, the buff of every mob with
// minecraft:combat_regeneration that was after it (axolotls help a player with regeneration), as
// BDS. It returns how many helped. Run it in the mob's death.
func (m *Mob) HelpKiller(r *world.Region, killer behavior.Actor) int {
	g := behavior.Vec3{X: helpReach, Y: helpReach, Z: helpReach}
	b := m.Box()
	helped := 0
	for _, a := range m.rt.Env.Entities(r, nil, m.id, behavior.Box{Min: sub3(b.Min, g), Max: add3(b.Max, g)}) {
		o := m.rt.Env.Mob(r, a.ID())
		if o == nil || o.states == nil || o.states.CombatRegeneration == nil || o.stateEnv.Self == nil || o.Dead() {
			continue
		}
		if o.states.CombatRegeneration.TargetKilled(&o.stateEnv, stateActions{o}, m.id, killer) {
			helped++
		}
	}
	return helped
}

// CelebrateKill starts the killer's minecraft:celebrate_hunt, as BDS 1.26.60's mob death
// does: the victim must pass celebration_targets (the victim is the filter's self), one roll
// picks the special celebration, and with broadcast every mob of the killer's type whose box
// touches the killer's box grown by radius celebrates too. Run it in the victim's death.
func (m *Mob) CelebrateKill(r *world.Region, victim behavior.Actor) {
	if r == nil || victim == nil || m.states == nil || m.states.CelebrateHunt == nil || m.stateEnv.Self == nil {
		return
	}
	c := m.states.CelebrateHunt
	cfg := c.Config()
	if cfg.Targets != nil && !cfg.Targets.Eval(tester{m: m, self: victim}) {
		return
	}
	special := c.RollSpecial(&m.stateEnv)
	c.Start(&m.stateEnv, special)
	if !cfg.Broadcast {
		return
	}
	g := behavior.Vec3{X: cfg.Radius, Y: cfg.Radius, Z: cfg.Radius}
	b := m.Box()
	near := m.rt.Env.Entities(r, nil, m.id, behavior.Box{Min: sub3(b.Min, g), Max: add3(b.Max, g)})
	for _, a := range near {
		if a.Type() != m.typ {
			continue
		}
		o := m.rt.Env.Mob(r, a.ID())
		if o == nil || o.states == nil || o.states.CelebrateHunt == nil || o.stateEnv.Self == nil {
			continue
		}
		o.states.CelebrateHunt.Start(&o.stateEnv, special)
	}
}

func sub3(a, b behavior.Vec3) behavior.Vec3 {
	return behavior.Vec3{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z}
}

func add3(a, b behavior.Vec3) behavior.Vec3 {
	return behavior.Vec3{X: a.X + b.X, Y: a.Y + b.Y, Z: a.Z + b.Z}
}

// FireworkColours are the dyes of the one star in a villager's firework, by their numbers in
// the game's order of dyes (0 is black).
type FireworkColours struct {
	// Colour is what the star bursts in and Fade what it fades to.
	Colour, Fade uint8
}

// FireworkHooks is what an engine that lets villagers celebrate a won raid implements on its
// Hooks.
type FireworkHooks interface {
	// SetOffFirework starts a rocket with one star of the colours at at, straight up.
	SetOffFirework(m *Mob, at behavior.Vec3, c FireworkColours)
}

// LaunchFirework implements behavior.FireworkLauncher: the rocket starts at Apply.
func (m *Mob) LaunchFirework(p behavior.Vec3, colour, fade int32) {
	m.do(op{kind: opLaunchFirework, at: p, firework: FireworkColours{Colour: uint8(colour), Fade: uint8(fade)}}) //nolint:gosec // dyes, 0 to 15
}
