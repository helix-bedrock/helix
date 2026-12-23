// Package mobevent holds the world's mob events, which /mobevent turns off and on: what may
// happen on its own with the ender dragon, pillager patrols and the wandering trader.
package mobevent

import (
	"fmt"
	"sync"

	"github.com/helix-bedrock/protocol/nbt"
)

// Event is one of the world's mob events, by the name commands and the saved world use.
type Event string

// The mob events, in the order BDS lists them.
const (
	// PillagerPatrols lets patrols of pillagers appear.
	PillagerPatrols Event = "minecraft:pillager_patrols_event"
	// WanderingTrader lets wandering traders appear.
	WanderingTrader Event = "minecraft:wandering_trader_event"
	// EnderDragon lets the dragon fight spawn its dragon.
	EnderDragon Event = "minecraft:ender_dragon_event"
)

// All are the mob events, in the order BDS lists them.
func All() []Event { return []Event{PillagerPatrols, WanderingTrader, EnderDragon} }

// enabledTag is the saved name of the switch over all events.
const enabledTag = "events_enabled"

// Events are the switches of a world's mob events. Safe from any goroutine.
type Events struct {
	mu sync.Mutex
	// disabled is the switch over all of them, off the ones turned off one by one. Both hold
	// what differs from a new world, where everything is on.
	disabled bool
	off      map[Event]bool
	dirty    bool
}

// Load reads the switches as BDS saves them; an empty value is a new world's, all on. With an
// error the events returned are all on.
func Load(value []byte) (*Events, error) {
	e := &Events{off: map[Event]bool{}}
	if len(value) == 0 {
		return e, nil
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(value, &m, nbt.LittleEndian); err != nil {
		return e, fmt.Errorf("mobevent: read: %w", err)
	}
	off := func(name string) bool {
		v, ok := m[name].(uint8)
		return ok && v == 0
	}
	e.disabled = off(enabledTag)
	for _, ev := range All() {
		if off(string(ev)) {
			e.off[ev] = true
		}
	}
	return e, nil
}

// Save encodes the switches as BDS saves them, and marks them saved.
func (e *Events) Save() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := map[string]any{enabledTag: flag(!e.disabled)}
	for _, ev := range All() {
		m[string(ev)] = flag(!e.off[ev])
	}
	v, err := nbt.MarshalEncoding(m, nbt.LittleEndian)
	if err != nil {
		return nil, fmt.Errorf("mobevent: write: %w", err)
	}
	e.dirty = false
	return v, nil
}

// flag is a switch as NBT keeps it.
func flag(on bool) uint8 {
	if on {
		return 1
	}
	return 0
}

// Unsaved marks the switches as changed again, for a caller whose store did not take what
// Save returned.
func (e *Events) Unsaved() {
	e.mu.Lock()
	e.dirty = true
	e.mu.Unlock()
}

// Dirty reports whether a switch changed since the events were loaded or last saved.
func (e *Events) Dirty() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dirty
}

// Enabled is the switch over all events.
func (e *Events) Enabled() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.disabled
}

// SetEnabled turns the switch over all events; each event keeps its own.
func (e *Events) SetEnabled(on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.disabled, e.dirty = !on, true
}

// On is the event's own switch, whatever the one over all events says.
func (e *Events) On(ev Event) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.off[ev]
}

// Set turns the event's own switch.
func (e *Events) Set(ev Event, on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.off[ev], e.dirty = !on, true
}

// Allowed is whether the event may happen: its own switch and the one over all are on.
func (e *Events) Allowed(ev Event) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.disabled && !e.off[ev]
}
