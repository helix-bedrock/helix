package player

import (
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// SetClock sets the clock players are told of. Call it before any player joins.
func (s *Host) SetClock(c *daytime.Clock) { s.clock = c }

// Clock is the world's clock, nil if it has none. Runs: anywhere.
func (s *Host) Clock() *daytime.Clock { return s.clock }

// SetTime changes the time and tells everyone online. Runs: anywhere.
func (s *Host) SetTime(time int32) {
	if s.clock == nil {
		return
	}
	s.clock.Set(time)
	s.SyncClocks()
}

// clockRegistry is what BDS's join tells p of its clocks: all of them, with their markers, the
// overworld's showing the time p sees.
func (s *Host) clockRegistry(p *Player) *packet.SyncWorldClocks {
	markers := make([]protocol.TimeMarkerData, len(daytime.Markers))
	for i, m := range daytime.Markers {
		markers[i] = protocol.TimeMarkerData{ID: m.ID, Name: m.Name, Time: m.Time, Period: protocol.Option(int32(daytime.MarkerPeriod))}
	}
	time, paused := p.seenClock()
	return &packet.SyncWorldClocks{
		PayloadType: protocol.ClockPayloadTypeInitializeRegistry,
		Clocks: []protocol.WorldClockData{{
			ID: daytime.OverworldClockID, Name: daytime.OverworldClockName, Time: time, Paused: paused, TimeMarkers: markers,
		}},
	}
}

// SyncClocks tells everyone online the time, which BDS does every 256 ticks, a player with a
// time of its own that time. Clients run their clocks themselves between these. Waits for
// nothing. Runs: anywhere.
func (s *Host) SyncClocks() {
	if s.clock == nil {
		return
	}
	g := s.global
	g.run(func() {
		var world *packet.SyncWorldClocks
		for _, p := range g.order {
			if p.personalTime.Load() != nil {
				p.sendNow(clockSync(p.seenClock()))
				continue
			}
			if world == nil {
				world = clockSync(s.clock.Time(), s.clockPaused())
			}
			p.sendNow(world)
		}
	})
}
