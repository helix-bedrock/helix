package gamerule

import (
	"fmt"
	"sync"

	"github.com/helix-bedrock/protocol/nbt"
)

// The world's mob events, which /mobevent turns off and on: what may
// happen on its own with the ender dragon, pillager patrols and the wandering trader.

// MobEvent is one of the world's mob events, by the name commands and the saved world use.
type MobEvent string

// The mob events, in the order BDS lists them.
const (
	// PillagerPatrols lets patrols of pillagers appear.
	PillagerPatrols MobEvent = "minecraft:pillager_patrols_event"
	// WanderingTrader lets wandering traders appear.
	WanderingTrader MobEvent = "minecraft:wandering_trader_event"
	// EnderDragon lets the dragon fight spawn its dragon.
	EnderDragon MobEvent = "minecraft:ender_dragon_event"
)

// AllMobEvents are the mob events, in the order BDS lists them.
func AllMobEvents() []MobEvent { return []MobEvent{PillagerPatrols, WanderingTrader, EnderDragon} }

// enabledTag is the saved name of the switch over all events.
const enabledTag = "events_enabled"

// MobEvents are the switches of a world's mob events. Safe from any goroutine.
type MobEvents struct {
	mu sync.Mutex
	// disabled is the switch over all of them, off the ones turned off one by one. Both hold
	// what differs from a new world, where everything is on.
	disabled bool
	off      map[MobEvent]bool
	dirty    bool
}

// LoadMobEvents reads the switches as BDS saves them; an empty value is a new world's, all on. With an
// error the events returned are all on.
func LoadMobEvents(value []byte) (*MobEvents, error) {
	e := &MobEvents{off: map[MobEvent]bool{}}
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
	for _, ev := range AllMobEvents() {
		if off(string(ev)) {
			e.off[ev] = true
		}
	}
	return e, nil
}

// Save encodes the switches as BDS saves them, and marks them saved.
func (e *MobEvents) Save() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := map[string]any{enabledTag: flag(!e.disabled)}
	for _, ev := range AllMobEvents() {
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
func (e *MobEvents) Unsaved() {
	e.mu.Lock()
	e.dirty = true
	e.mu.Unlock()
}

// Dirty reports whether a switch changed since the events were loaded or last saved.
func (e *MobEvents) Dirty() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dirty
}

// Enabled is the switch over all events.
func (e *MobEvents) Enabled() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.disabled
}

// SetEnabled turns the switch over all events; each event keeps its own.
func (e *MobEvents) SetEnabled(on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.disabled, e.dirty = !on, true
}

// On is the event's own switch, whatever the one over all events says.
func (e *MobEvents) On(ev MobEvent) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.off[ev]
}

// Set turns the event's own switch.
func (e *MobEvents) Set(ev MobEvent, on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.off[ev], e.dirty = !on, true
}

// Allowed is whether the event may happen: its own switch and the one over all are on.
func (e *MobEvents) Allowed(ev MobEvent) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.disabled && !e.off[ev]
}
