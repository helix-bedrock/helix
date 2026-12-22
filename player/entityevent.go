package player

import (
	"encoding/json"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/command"
)

// RunEvent runs the event of the mob's own file on it, as /event entity does: its groups are
// removed and added and its triggers run. It reports false when the mob's file has no such
// event, the event is already running on the mob, or a listener vetoed it; an event whose
// own filter fails still ran and reports true. Runs: the mob's region.
func (m *Mob) RunEvent(event string) bool {
	if event == "" {
		return false
	}
	return m.m.RunEvent(event)
}

// RunEntityEvent runs the event on a target as BDS's /event entity does and gives the
// target's entity type, such as minecraft:cow, which the command's messages list. Mobs run
// their entity file's event. A player reports true for an event of the player's entity file
// (its raid omen events) and is not changed, as Helix has no raids yet; other entities have
// no events and report false. A mob of another region runs it at its next tick, and is answered
// for by whether its file has the event.
func RunEntityEvent(t command.Target, event string) (entityType string, ran bool) {
	switch t := t.(type) {
	case *Player:
		_, ok := t.s.playerEvents[event]
		return entityname.Player, ok
	case EntityTarget:
		if d := t.detail(); d != nil {
			ran = d.def != nil && d.def.Events[event] != nil
			if ran {
				RunOnTarget(t, func(t command.Target) { RunEntityEvent(t, event) })
			}
			return d.typ, ran
		}
		if m, ok := t.e.Owner().(*Mob); ok {
			return m.Type(), m.RunEvent(event)
		}
		return t.entityType(), false
	}
	return "", false
}

// definitionEvents reads the names of the events in an entity file, nil when it has none or
// cannot be read.
func definitionEvents(def json.RawMessage) map[string]struct{} {
	var f struct {
		Entity struct {
			Events map[string]json.RawMessage `json:"events"`
		} `json:"minecraft:entity"`
	}
	if len(def) == 0 || json.Unmarshal(def, &f) != nil || len(f.Entity.Events) == 0 {
		return nil
	}
	events := make(map[string]struct{}, len(f.Entity.Events))
	for name := range f.Entity.Events {
		events[name] = struct{}{}
	}
	return events
}
