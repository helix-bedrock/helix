package player

import (
	"math"
	"slices"

	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/weather"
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

// SetTimePaused stops the world's clock where it is, or lets it go on, and tells everyone online.
// The dodaylightcycle game rule stays as it is: a clock that is not paused still stands without it.
// The world keeps it. Runs: anywhere.
func (s *Host) SetTimePaused(paused bool) {
	if s.clock == nil {
		return
	}
	s.clock.SetPaused(paused)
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
func (s *Host) SyncClocks() { s.Apart(s.syncClocks) }

// syncClocks is SyncClocks once nothing copies the world.
func (s *Host) syncClocks() {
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

// personalTime is a player's own time of day: time ticks on from the world's clock and running
// with it when relative, else standing still at time.
type personalTime struct {
	time     int32
	relative bool
}

// SetPersonalTime gives the player a time of day of its own, as Paper's setPlayerTime does:
// relative, its clock runs time ticks ahead of the world's (behind for a negative time) and
// goes on with it; else it stands still at time. Only what the player sees changes: the
// world's day, its mobs and its daylight sensors keep the world's clock. Without a world
// clock nothing is sent. Runs: anywhere.
func (p *Player) SetPersonalTime(time int32, relative bool) {
	p.personalTime.Store(&personalTime{time: time, relative: relative})
	p.s.syncClockOf(p)
}

// ResetPersonalTime puts the player back on the world's clock. Runs: anywhere.
func (p *Player) ResetPersonalTime() {
	if p.personalTime.Swap(nil) != nil {
		p.s.syncClockOf(p)
	}
}

// PersonalTime is what the last SetPersonalTime gave the player: ok is false while it is on
// the world's clock. Runs: anywhere.
func (p *Player) PersonalTime() (time int32, relative, ok bool) {
	t := p.personalTime.Load()
	if t == nil {
		return 0, false, false
	}
	return t.time, t.relative, true
}

// SeenTime is the time of day the player sees: the world's clock's, unless it has a time of
// its own. 0 without a world clock. Runs: anywhere.
func (p *Player) SeenTime() int32 {
	t, _ := p.seenClock()
	return t
}

// seenClock is the time the player's clock shows, and whether it stands still for the
// player's own sake. A stopped world clock is left to the dodaylightcycle game rule, as for
// everyone.
func (p *Player) seenClock() (time int32, paused bool) {
	c := p.s.clock
	if c == nil {
		return 0, false
	}
	t := p.personalTime.Load()
	switch {
	case t == nil:
		// Frozen ticks stop the time of day: the client's own clock must stop too.
		return c.Time(), p.s.clockPaused()
	case t.relative:
		return int32(min(max(int64(c.Time())+int64(t.time), 0), math.MaxInt32)), p.s.clockPaused() //nolint:gosec // kept in range
	}
	return t.time, true
}

// clockSync is the time sync a client gets: its overworld clock shows time, standing still
// when paused.
func clockSync(time int32, paused bool) *packet.SyncWorldClocks {
	return &packet.SyncWorldClocks{
		PayloadType: protocol.ClockPayloadTypeSyncState,
		SyncStates:  []protocol.SyncWorldClockStateData{{ClockID: daytime.OverworldClockID, Time: time, Paused: paused}},
	}
}

// syncClockOf tells p the time it sees, on the global owner in turn with SyncClocks, so what
// it was told last is right. A player not yet on the list hears it as it joins. Waits for
// nothing. Runs: anywhere.
func (s *Host) syncClockOf(p *Player) {
	if s.clock == nil {
		return
	}
	g := s.global
	g.run(func() {
		if slices.Contains(g.order, p) {
			p.sendNow(clockSync(p.seenClock()))
		}
	})
}

// SetPersonalWeather gives the player weather of its own, as Paper's setPlayerWeather does: it
// sees k whatever the world's weather does, until ResetPersonalWeather. Only what the player
// sees changes: rain still puts out fires, fills cauldrons and lets lightning strike by the
// world's weather. Runs: anywhere.
func (p *Player) SetPersonalWeather(k weather.Kind) {
	p.weatherMu.Lock()
	defer p.weatherMu.Unlock()
	p.personalWeather.Store(int32(k) + 1)
	p.sendNow(weatherPackets(kindLevels(k))...)
}

// kindLevels is weather k's rain and thunder at their fullest.
func kindLevels(k weather.Kind) (rain, thunder float32) {
	switch k {
	case weather.Thundering:
		return 1, 1
	case weather.Raining:
		return 1, 0
	}
	return 0, 0
}

// ResetPersonalWeather puts the player back under the world's weather. Runs: anywhere.
func (p *Player) ResetPersonalWeather() {
	p.weatherMu.Lock()
	defer p.weatherMu.Unlock()
	if p.personalWeather.Swap(0) == 0 {
		return
	}
	rain, thunder := float32(0), float32(0)
	if w := p.s.weather.Load(); w != nil {
		l := w.Saved()
		rain, thunder = l.Rain, l.Thunder
	}
	p.sendNow(weatherPackets(rain, thunder)...)
}

// PersonalWeather is the weather the player was given: ok is false while it sees the world's.
// Runs: anywhere.
func (p *Player) PersonalWeather() (k weather.Kind, ok bool) {
	n := p.personalWeather.Load()
	if n == 0 {
		return weather.Clear, false
	}
	return weather.Kind(n - 1), true //nolint:gosec // stored from a Kind
}

// weatherPackets show rain and thunder at these levels, each started or stopped.
func weatherPackets(rain, thunder float32) []packet.Packet {
	pk := []packet.Packet{
		&packet.LevelEvent{EventType: packet.LevelEventStopRaining},
		&packet.LevelEvent{EventType: packet.LevelEventStopThunderstorm},
	}
	if rain > 0 {
		pk[0] = &packet.LevelEvent{EventType: packet.LevelEventStartRaining, EventData: weather.EventData(rain)}
	}
	if thunder > 0 {
		pk[1] = &packet.LevelEvent{EventType: packet.LevelEventStartThunderstorm, EventData: weather.EventData(thunder)}
	}
	return pk
}

// weatherEvent reports whether event is one of the level events the world's weather sends.
func weatherEvent(event int32) bool {
	switch event {
	case packet.LevelEventStartRaining, packet.LevelEventStopRaining,
		packet.LevelEventStartThunderstorm, packet.LevelEventStopThunderstorm:
		return true
	}
	return false
}
