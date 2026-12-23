package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
)

// mobEventSpec is /mobevent.
var mobEventSpec = command.Spec{
	Name: commandname.Mobevent, Permission: command.GameDirectors,
	Overloads: []command.Runnable{mobEvent{}},
}

// eventsEnabled is the word of the switch over all mob events.
const eventsEnabled = commandword.EventsEnabled

// mobEventName is BDS's MobEvent list.
type mobEventName string

// Type is the list's name in BDS.
func (mobEventName) Type() string { return commandenum.MobEvent }

// Options are the mob events and the switch over all of them.
func (mobEventName) Options(command.Source) []string {
	var out []string
	for _, e := range gamerule.AllMobEvents() {
		out = append(out, string(e))
	}
	return append(out, eventsEnabled)
}

// mobEvent is /mobevent <event> [true|false].
type mobEvent struct {
	Event mobEventName
	Value command.Optional[bool]
}

// eventMobs are the names BDS tells the mob events by.
var eventMobs = map[gamerule.MobEvent]string{
	gamerule.PillagerPatrols: entityShown(entityname.Pillager),
	gamerule.WanderingTrader: entityShown(entityname.WanderingTrader),
	gamerule.EnderDragon:     entityShown(entityname.EnderDragon),
}

// The key of an entity type's name in the client's language is its short name between these.
const (
	entityKeyStart = "entity."
	entityKeyEnd   = ".name"
)

// entityShown is an entity type's name for a message, shown in the client's language.
func entityShown(typ string) string {
	return clientText + entityKeyStart + identifier.Short(typ) + entityKeyEnd
}

// Run turns a mob event, or all of them, on or off, or tells whether it is on.
func (c mobEvent) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	events := h.MobEvents()
	if c.Event == eventsEnabled {
		if c.Value.Set {
			events.SetEnabled(c.Value.Value)
		}
		out.Success(allEventsLines.line(c.Value.Set, events.Enabled(), false))
		return
	}
	e := gamerule.MobEvent(c.Event)
	if c.Value.Set {
		events.Set(e, c.Value.Value)
	}
	out.Success(oneEventLines.line(c.Value.Set, events.On(e), !events.Enabled()), eventMobs[e], string(e))
}

// mobEventLines are the answers of /mobevent: told is on a question, set after a change. The
// silenced ones are for an event that is on while all of them are switched off.
type mobEventLines struct {
	toldOn, toldOff, toldSilenced string
	setOn, setOff, setSilenced    string
}

// The answers for one event and for the switch over all of them, which nothing silences.
var (
	oneEventLines = mobEventLines{
		toldOn: messagekey.CommandsMobeventEventIsTrue, toldOff: messagekey.CommandsMobeventEventIsFalse,
		toldSilenced: messagekey.CommandsMobeventEventIsTrueButEventsDisabled,
		setOn:        messagekey.CommandsMobeventEventSetToTrue, setOff: messagekey.CommandsMobeventEventSetToFalse,
		setSilenced: messagekey.CommandsMobeventEventSetToTrueButEventsDisabled,
	}
	allEventsLines = mobEventLines{
		toldOn: messagekey.CommandsMobeventEventsEnabledIsTrue, toldOff: messagekey.CommandsMobeventEventsEnabledIsFalse,
		setOn: messagekey.CommandsMobeventEventsEnabledSetToTrue, setOff: messagekey.CommandsMobeventEventsEnabledSetToFalse,
	}
)

// line is the key of the answer after a change (set) or a question, for what is now on or off.
func (l mobEventLines) line(set, on, silenced bool) string {
	switch {
	case set && on && silenced:
		return l.setSilenced
	case set && on:
		return l.setOn
	case set:
		return l.setOff
	case on && silenced:
		return l.toldSilenced
	case on:
		return l.toldOn
	}
	return l.toldOff
}
