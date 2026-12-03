package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/weather"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// SetWeather sets the world's weather and what says where it rains. Call it before any player
// joins; without it there is no weather.
func (s *Host) SetWeather(w *weather.Weather, chunks *weather.Ticker) {
	s.weather.Store(w)
	s.chunkWeather.Store(chunks)
}

// Weather returns the world's weather, nil for none. Safe from any goroutine.
func (s *Host) Weather() *weather.Weather { return s.weather.Load() }

// BroadcastLevelEvent sends a level event to every player online, as BDS's level-wide events
// (weather) go. Safe from any goroutine.
func (s *Host) BroadcastLevelEvent(event, data int32) {
	s.Broadcast(&packet.LevelEvent{EventType: event, EventData: data})
}

// inRain is BDS's code: it rains on the block at top, the top of the entity's box.
// Runs: owner of the region.
func (s *Host) inRain(r *world.Region, top mgl32.Vec3) bool {
	c := s.chunkWeather.Load()
	if c == nil {
		return false
	}
	pos := cube.Pos{int(math.Floor(float64(top[0]))), int(math.Floor(float64(top[1]))), int(math.Floor(float64(top[2])))}
	return c.RainingAt(r, pos)
}

// globalTick is what the global owner runs each tick: sleeping, then the weather.
func (s *Host) globalTick() {
	s.globalTicks++
	if s.globalTicks%mapSaveTicks == 0 {
		s.saveMaps()
		s.saveVillages()
	}
	s.sleepTick()
	if s.onTick != nil {
		s.onTick()
	}
	if w := s.weather.Load(); w != nil {
		w.Tick()
	}
}

// sendWeather sends a joining player the weather as BDS does: thunder at its level, else rain
// at its level.
func (p *Player) sendWeather() {
	if len(p.fogs) > 0 {
		p.sendFogs()
	}
	w := p.s.weather.Load()
	if w == nil {
		return
	}
	if event, data, ok := w.JoinEvent(); ok {
		p.send(&packet.LevelEvent{EventType: event, EventData: data})
	}
}
