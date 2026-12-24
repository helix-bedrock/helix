package vanilla

import (
	"slices"
	"strings"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// BDS 1.26.70's /event entity <target> <eventName>: runs an event of each target's own entity
// file on it. With no target matched it fails with the generic message; an empty event name
// fails with commands.event.error.empty. Each target's entity type goes on a success or a
// failure list (each without repeats, in the order met; a type can be on both), then
// commands.event.success names the event and the types that ran it and
// commands.event.error.failed the types that could not (no such event in their file, a
// loop, or a vetoed event), both printed when both lists have types. The event name is any
// word, as BDS's soft enum of event names does not limit it.

var eventSpec = command.Spec{
	Name: commandname.Event, Permission: command.GameDirectors,
	Overloads: []command.Runnable{EventEntity{}},
}

// EventEntity is /event entity <target> <eventName>.
type EventEntity struct {
	// Entity is the fixed word "entity", the command's only action.
	Entity command.Literal `cmd:"entity"`
	// Target is who the event runs on: players and any other entity.
	Target command.Targets `cmd:"target"`
	// EventName is the event's name in the entity file, such as minecraft:ageable_grow_up.
	EventName entityEvent `cmd:"eventName"`
}

// Run runs the event on every target and reports which entity types ran it.
func (c EventEntity) Run(_ command.Source, out *command.Output) {
	event := string(c.EventName)
	if len(c.Target.List) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	if event == "" {
		out.Fail(messagekey.CommandsEventErrorEmpty)
		return
	}
	var ran, failed []string
	for _, t := range c.Target.List {
		typ, ok := player.RunEntityEvent(t, event)
		switch {
		case ok && !slices.Contains(ran, typ):
			ran = append(ran, typ)
		case !ok && !slices.Contains(failed, typ):
			failed = append(failed, typ)
		}
	}
	if len(ran) > 0 {
		out.Success(messagekey.CommandsEventSuccess, event, strings.Join(ran, ", "))
	}
	if len(failed) > 0 {
		out.Fail(messagekey.CommandsEventErrorFailed, event, strings.Join(failed, ", "))
	}
}

// entityEvent is an event of an entity type's definition; one no list has may be typed.
type entityEvent string

// Type is BDS's name of the list.
func (entityEvent) Type() string { return command.EnumEntityEvents }

// Dynamic marks the list as one that changes.
func (entityEvent) Dynamic() {}
