package mob

import (
	"encoding/json"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix-data/entityname"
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

// addVexGoals gives a vex's definition the goals BDS adds in code; the definition's own win.
func addVexGoals(typ string, def *definition.Definition) {
	if typ != entityname.Vex || def.Components == nil {
		return
	}
	for name, raw := range map[string]string{
		"minecraft:behavior.vex_random_move":       `{"priority":8}`,
		"minecraft:behavior.vex_copy_owner_target": `{"priority":2}`,
	} {
		if _, has := def.Components[name]; !has {
			def.Components[name] = json.RawMessage(raw)
		}
	}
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
