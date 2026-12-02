package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
)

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
