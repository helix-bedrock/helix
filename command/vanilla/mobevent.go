package vanilla

import (
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
)

// mobEventSpec is /mobevent.
var mobEventSpec = command.Spec{
	Name: "mobevent", Description: "commands.mobevent.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{mobEvent{}},
}

// eventsEnabled is the word of the switch over all mob events.
const eventsEnabled = "events_enabled"

// mobEventName is BDS's MobEvent list.
type mobEventName string

// Type is the list's name in BDS.
func (mobEventName) Type() string { return "MobEvent" }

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
	gamerule.PillagerPatrols: "%entity.pillager.name",
	gamerule.WanderingTrader: "%entity.wandering_trader.name",
	gamerule.EnderDragon:     "%entity.ender_dragon.name",
}

// Run turns a mob event, or all of them, on or off, or tells whether it is on.
func (c mobEvent) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	events, verb := h.MobEvents(), "Is"
	if c.Value.Set {
		verb = "SetTo"
	}
	if c.Event == eventsEnabled {
		if c.Value.Set {
			events.SetEnabled(c.Value.Value)
		}
		out.Success("commands.mobevent.eventsEnabled" + verb + trueOrFalse(events.Enabled()))
		return
	}
	e := gamerule.MobEvent(c.Event)
	if c.Value.Set {
		events.Set(e, c.Value.Value)
	}
	key := "commands.mobevent.event" + verb + trueOrFalse(events.On(e))
	if events.On(e) && !events.Enabled() {
		key += "ButEventsDisabled"
	}
	out.Success(key, eventMobs[e], string(e))
}

// trueOrFalse is how the message keys end.
func trueOrFalse(on bool) string {
	if on {
		return "True"
	}
	return "False"
}
