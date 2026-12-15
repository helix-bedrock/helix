package player

import (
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
// target's entity type, such as minecraft:cow, which the command's messages list. Only mobs
// have an entity file with events in Helix, so players and other entities report false.
// A player target is not touched; an EntityTarget must be on the caller's region, as
// selectors hand them out.
func RunEntityEvent(t command.Target, event string) (entityType string, ran bool) {
	switch t := t.(type) {
	case *Player:
		return entityname.Player, false
	case EntityTarget:
		if m, ok := t.e.Owner().(*Mob); ok {
			return m.Type(), m.RunEvent(event)
		}
		return t.entityType(), false
	}
	return "", false
}
