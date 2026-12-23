package vanilla_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/command/vanilla"
)

// eventTestTarget is a target that is no entity Helix knows, so no event runs on it.
type eventTestTarget struct{}

// Name is the target's name in messages.
func (eventTestTarget) Name() string { return "thing" }

// TestEventMessages checks /event's messages: no target, an empty event name, and targets
// that cannot run the event, each type listed once.
func TestEventMessages(t *testing.T) {
	run := func(c vanilla.EventEntity) []command.Message {
		var out command.Output
		c.Run(nil, &out)
		return out.Messages()
	}
	key := func(m []command.Message) []string {
		keys := make([]string, 0, len(m))
		for _, msg := range m {
			keys = append(keys, msg.Text)
		}
		return keys
	}
	if got := key(run(vanilla.EventEntity{EventName: "minecraft:ageable_grow_up"})); !slices.Equal(got, []string{"commands.generic.noTargetMatch"}) {
		t.Errorf("no target: %v", got)
	}
	two := command.Targets{List: []command.Target{eventTestTarget{}, eventTestTarget{}}}
	if got := key(run(vanilla.EventEntity{Target: two})); !slices.Equal(got, []string{"commands.event.error.empty"}) {
		t.Errorf("empty event: %v", got)
	}
	m := run(vanilla.EventEntity{Target: two, EventName: "minecraft:no_such_event"})
	if len(m) != 1 || m[0].Success || m[0].Text != "commands.event.error.failed" || !slices.Equal(m[0].Params, []string{"minecraft:no_such_event", ""}) {
		t.Errorf("failed: %+v", m)
	}
}
