package player

import (
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// SetWeather sets the world's weather and what says where it rains. Call it before any player
// joins; without it there is no weather.
func (s *Host) SetWeather(w *weather.Weather, chunks *weather.Ticker) {
	if w != nil {
		w.SetGuard(s.weatherGuard)
	}
	s.weather.Store(w)
	s.chunkWeather.Store(chunks)
}

// Weather returns the world's weather, nil for none. Safe from any goroutine.
func (s *Host) Weather() *weather.Weather { return s.weather.Load() }

// BroadcastLevelEvent sends a level event to every player online, as BDS's level-wide events
// (weather) go; the weather's pass by a player with weather of its own. Safe from any
// goroutine.
func (s *Host) BroadcastLevelEvent(event, data int32) {
	pk := &packet.LevelEvent{EventType: event, EventData: data}
	if !weatherEvent(event) {
		s.Broadcast(pk)
		return
	}
	for _, p := range s.global.online() {
		p.weatherMu.Lock()
		if p.personalWeather.Load() == 0 {
			p.sendNow(pk)
		}
		p.weatherMu.Unlock()
	}
}

// inRain matches BDS: it rains on the block at top, the top of the entity's box.
// Runs: owner of the region.
func (s *Host) inRain(r *world.Region, top mgl32.Vec3) bool {
	c := s.chunkWeather.Load()
	if c == nil {
		return false
	}
	pos := world.BlockAt(top)
	return c.RainingAt(r, pos)
}

// globalTick is what the global owner runs each tick: sleeping, plugin tasks, the
// weather, then the functions that are due, the wandering trader and what aim assist aims at. While the world's
// ticks are frozen (FreezeTicks) sleeping and the weather stand still; plugin tasks run on. During a sprint the ticks the global loop owes run here in one
// go, since the loop itself keeps the tick rate.
func (s *Host) globalTick() {
	s.globalTicks++
	s.global.skins.turn(s.global, time.Now())
	if s.globalTicks%mapSaveTicks == 0 {
		s.maps.Save()
		s.saveVillages()
		s.savePOIs()
	}
	sim := s.globalSimulates()
	if sim {
		s.sleepTick()
	}
	if s.onTick != nil {
		s.onTick()
	}
	if !sim {
		return
	}
	s.weatherTick()
	s.functionTick()
	s.traderTick()
	if pk := s.aimAssist.Changes(); pk != nil {
		s.Broadcast(pk)
	}
	for sched := s.ticks.sched.Load(); sched != nil && sched.Sprinting() && s.globalSimulates(); {
		s.sleepTick()
		s.weatherTick()
		s.functionTick()
		s.traderTick()
	}
}

// weatherTick runs one tick of the weather's cycle, if the world has weather.
func (s *Host) weatherTick() {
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
	if k, own := p.PersonalWeather(); own {
		// Given its own as it joined: it sees that.
		p.send(weatherPackets(kindLevels(k))...)
		return
	}
	if event, data, ok := w.JoinEvent(); ok {
		p.send(&packet.LevelEvent{EventType: event, EventData: data})
	}
}
