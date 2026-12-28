package mob

import (
	"github.com/helix-bedrock/entity/sensor"
	"github.com/helix-bedrock/entity/state"
)

// SavedClocks is what the components that count something had left when the mob was saved. Without
// it each would start over every time the mob's chunk is loaded. A nil field is a component the mob
// did not have.
type SavedClocks struct {
	// Timer is minecraft:timer.
	Timer *sensor.TimerProgress
	// Spawns are minecraft:spawn_entity's entries.
	Spawns []state.SpawnProgress
	// Doubles is the tick from which an allay doubles again, 0 for any other mob.
	Doubles uint64
	// Temper is minecraft:tamemount's temper.
	Temper *int32
	// Bribe is how many ticks minecraft:bribeable's bribe still lasts.
	Bribe *int32
	// Crops is how many more crops minecraft:grows_crop grows.
	Crops *int32
	// Drying is minecraft:drying_out_timer.
	Drying *SavedDrying
	// Fuse is minecraft:explode, only while its fuse has ticks left.
	Fuse *SavedFuse
}

// SavedDrying is how far a mob out of the water has dried.
type SavedDrying struct {
	// Left is the ticks until it has dried out, State one of the state package's drying states.
	Left, State int32
}

// SavedFuse is an exploding mob's fuse.
type SavedFuse struct {
	// Left is its ticks left.
	Left int32
	// Lit is set while it burns.
	Lit bool
}

// saveClocks is what the mob's counting components have left now.
func (m *Mob) saveClocks() SavedClocks {
	var c SavedClocks
	if m.sensors != nil && m.sensors.Timer != nil {
		p := m.sensors.Timer.Progress()
		c.Timer = &p
	}
	c.Doubles = m.allay.doubles
	s := m.states
	if s.SpawnEntity != nil {
		c.Spawns = s.SpawnEntity.Progress()
	}
	if s.Tamemount != nil {
		v := s.Tamemount.Temper()
		c.Temper = &v
	}
	if s.Bribeable != nil {
		v := s.Bribeable.Time()
		c.Bribe = &v
	}
	if s.GrowsCrop != nil {
		v := s.GrowsCrop.Charges()
		c.Crops = &v
	}
	if d := s.DryingOutTimer; d != nil {
		c.Drying = &SavedDrying{Left: d.Left(), State: int32(d.State())} //nolint:gosec // one of three states
	}
	if e := s.Explode; e != nil && e.Fuse() > 0 {
		c.Fuse = &SavedFuse{Left: e.Fuse(), Lit: e.Lit()}
	}
	return c
}

// applyClocks gives the components just built what they had left. The timer's waits for the sensors.
func (m *Mob) applyClocks(c SavedClocks) {
	m.savedTimer = c.Timer
	m.allay.doubles = c.Doubles
	s := m.states
	if s.SpawnEntity != nil {
		s.SpawnEntity.SetProgress(c.Spawns)
	}
	if s.Tamemount != nil && c.Temper != nil {
		s.Tamemount.SetTemper(*c.Temper)
	}
	if s.Bribeable != nil && c.Bribe != nil {
		s.Bribeable.SetTime(*c.Bribe)
	}
	if s.GrowsCrop != nil && c.Crops != nil {
		s.GrowsCrop.SetCharges(*c.Crops)
	}
	if s.DryingOutTimer != nil && c.Drying != nil {
		s.DryingOutTimer.SetProgress(c.Drying.Left, int(c.Drying.State))
	}
	if s.Explode != nil && c.Fuse != nil {
		s.Explode.SetFuse(c.Fuse.Left, c.Fuse.Lit)
	}
}
