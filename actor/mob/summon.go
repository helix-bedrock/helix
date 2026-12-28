package mob

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/protocol"
)

// The evoker's spells (summon_entity) and the vexes they bring, matching BDS 1.26.60.

// SummonHooks is what an engine that runs summon_entity implements on its Hooks: the mob
// summoned an entity. It runs in the mob's Apply.
type SummonHooks interface {
	Summon(m *Mob, s behavior.Summon)
}

var (
	_ behavior.Summoner          = (*Mob)(nil)
	_ behavior.OwnerTargetCopier = (*Mob)(nil)
	_ behavior.Bounder           = (*Mob)(nil)
)

// The priorities of the goals a vex has from its class.
const (
	vexTargetPriority = 2
	vexMovePriority   = 8
)

// The follow_flock goal cod and salmon have from their class: its priority and how fast in
// blocks a tick their flock pulls them.
const (
	flockPriority    = 2
	riverPriority    = 3
	codFlockSpeed    = 0.09
	salmonFlockSpeed = 0.12
)

// classGoal is a goal a mob has from its class: the JSON a file would have named it with.
type classGoal struct {
	name     string
	Priority int `json:"priority"`
	// SpeedMultiplier is the goal's speed; 0 keeps the goal's own default.
	SpeedMultiplier float32 `json:"speed_multiplier,omitempty"`
}

// followsFlock is follow_flock at the given speed, for a class's goals.
func followsFlock(speed float32) classGoal {
	return classGoal{name: componentname.BehaviorFollowFlock, Priority: flockPriority, SpeedMultiplier: speed}
}

// addClassGoals gives a definition the goals BDS adds to the type in code; the definition's own win.
func addClassGoals(typ string, def *definition.Definition) error {
	if def.Components == nil {
		return nil
	}
	for _, g := range classOf(typ).goals {
		if _, has := def.Components[g.name]; has {
			continue
		}
		raw, err := json.Marshal(g)
		if err != nil {
			return fmt.Errorf("mob: goal %s of %s: %w", g.name, typ, err)
		}
		def.Components[g.name] = raw
	}
	return nil
}

// classGoalsLast is order with the goals of the mob's class at the end, in the class's order: BDS
// adds them once the file's goals are there, and goals of equal priority start in this order.
func (m *Mob) classGoalsLast(order []string) []string {
	goals := classOf(m.typ).goals
	if len(goals) == 0 {
		return order
	}
	out := make([]string, 0, len(order))
	for _, name := range order {
		if !slices.ContainsFunc(goals, func(g classGoal) bool { return g.name == name }) {
			out = append(out, name)
		}
	}
	for _, g := range goals {
		out = append(out, g.name)
	}
	return out
}

// CountEntities implements behavior.Summoner.
func (m *Mob) CountEntities(entityType string, b behavior.Box) int {
	n, typ := 0, ns(entityType)
	for _, a := range m.rt.Env.Entities(m.v.r, nil, m.id, b) {
		if a.Type() == typ {
			n++
		}
	}
	return n
}

// Summon implements behavior.Summoner.
func (m *Mob) Summon(s behavior.Summon) { m.do(op{kind: opSummon, summon: &s}) }

// BoundOrigin implements behavior.Bounder: no mob is bound to a spot, as nothing in vanilla
// binds a vex.
func (m *Mob) BoundOrigin() (behavior.Pos, bool) { return behavior.Pos{}, false }

// IgnoresCannotBeAttacked implements behavior.OwnerTargetCopier: no vanilla copier has the
// component.
func (m *Mob) IgnoresCannotBeAttacked(behavior.Actor) bool { return false }

// SetLifespan gives the mob a limited lifetime: it leaves without dying after ticks; 0 or
// less changes nothing. Runs: the mob's region, outside its think.
func (m *Mob) SetLifespan(ticks int32) {
	if ticks <= 0 {
		return
	}
	m.life = ticks
	m.setData(protocol.EntityDataKeyDataLifetimeTicks, ticks)
}

// Lifespan is the ticks left of a limited lifetime, 0 without one.
func (m *Mob) Lifespan() int32 { return m.life }

// lifeTick is one tick of a limited lifetime; true when it is over.
func (m *Mob) lifeTick() bool {
	if m.life <= 0 {
		return false
	}
	if m.life == 1 {
		m.despawned = true
		return true
	}
	m.life--
	m.setData(protocol.EntityDataKeyDataLifetimeTicks, m.life)
	return false
}
