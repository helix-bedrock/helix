package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/eventname"
)

// gameEventSitChange is the game event the camel posts when it sits or stands. Not
// confirmed by name against BDS (its table reads as entity_damage, entity_act is the other
// candidate); refine at the end.
const gameEventSitChange = "entity_act"

// camelSitTick runs the camel's sitting events when it sits down, gets up or grows. Runs: think.
func (m *Mob) camelSitTick() {
	s := &m.steer
	var st int8
	if m.flags.Has(behavior.FlagSitting) {
		st = 1
	}
	if m.flags.Has(behavior.FlagBaby) {
		st += 2
	}
	if st == s.sitState {
		return
	}
	s.sitState = st
	if st&1 != 0 {
		m.Event(eventname.StartSitting, behavior.NoID)
	} else {
		m.Event(eventname.StopSitting, behavior.NoID)
	}
	m.postGameEvent(gameEventSitChange, m.bodyCentre())
}
