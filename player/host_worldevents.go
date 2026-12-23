package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/world"
)

// LightningCause is what made lightning strike.
type LightningCause int

// The lightning causes.
const (
	// LightningWeather is a thunderstorm's strike.
	LightningWeather LightningCause = iota
	// LightningTrident is a Channeling trident's: on what it hit, or on a lightning rod.
	LightningTrident
)

// LightningStrikeEvent fires when lightning is about to strike, before its bolt is made. Pos,
// where it strikes, may be changed. Cancelled, nothing comes of it: no bolt, no fire, no one
// hurt. Host.Strike fires none. Runs: the region it strikes in.
type LightningStrikeEvent struct {
	Cancellable
	Region *world.Region
	Pos    mgl32.Vec3
	Cause  LightningCause
}

// OnLightningStrike listens to lightning striking.
func OnLightningStrike(s *Setup, fn func(e *LightningStrikeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.lightningEv, fn, p, opts...)
}

// StrikeFor is Strike for cause, after its LightningStrikeEvent: nil if a listener refused it.
// The world's thunderstorms strike through it. Runs: owner of r.
func (s *Host) StrikeFor(r *world.Region, pos mgl32.Vec3, cause LightningCause) *LightningBolt {
	if s.game != nil && s.game.lightningEv.Has() {
		ev := &s.game.lightningEv
		e := LightningStrikeEvent{Region: r, Pos: pos, Cause: cause}
		ev.fire(&e)
		if e.Cancelled() {
			return nil
		}
		pos = e.Pos
	}
	return s.Strike(r, pos)
}

// TimeSkipEvent fires when the time is about to jump forward because enough players slept
// through the night. Skip, how many ticks it jumps, may be changed. Cancelled, the time goes
// on as it was; the sleepers wake all the same. Runs: the global owner.
type TimeSkipEvent struct {
	Cancellable
	// From is the time before the jump.
	From int32
	Skip int32
}

// OnTimeSkip listens to the time jumping.
func OnTimeSkip(s *Setup, fn func(e *TimeSkipEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.timeSkipEv, fn, p, opts...)
}

// skipNight moves the clock to the next morning, as sleeping through the night does, unless a
// TimeSkipEvent listener refuses it. Global owner only.
func (s *Host) skipNight() {
	t := s.clock.Time()
	e := TimeSkipEvent{From: t, Skip: dayTicks*((t+dayTicks)/dayTicks) - t}
	if s.game != nil && s.game.timeSkipEv.Has() {
		s.game.timeSkipEv.fire(&e)
		if e.Cancelled() || e.Skip == 0 {
			return
		}
	}
	s.clock.Set(t + e.Skip)
	s.SyncClocks()
}

// WeatherCause is what changes the weather.
type WeatherCause = weather.Cause

// The weather causes.
const (
	// WeatherCycle is rain and thunder coming and going on their own.
	WeatherCycle = weather.CauseCycle
	// WeatherCommand is /weather or /toggledownfall.
	WeatherCommand = weather.CauseCommand
	// WeatherSleep is the weather clearing after a night slept through.
	WeatherSleep = weather.CauseSleep
)

// WeatherChangeEvent fires when rain is about to start or stop. Cancelled, it does not: the
// weather keeps on as it was (its timer is drawn again all the same). Runs: the goroutine
// changing the weather: the global owner for its cycle and sleep, a command's for a command.
type WeatherChangeEvent struct {
	Cancellable
	// Raining is whether rain starts.
	Raining bool
	Cause   WeatherCause
}

// OnWeatherChange listens to rain starting and stopping.
func OnWeatherChange(s *Setup, fn func(e *WeatherChangeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.weatherEv, fn, p, opts...)
}

// ThunderChangeEvent fires when thunder is about to start or stop. Cancelled, it does not.
// Runs: as WeatherChangeEvent.
type ThunderChangeEvent struct {
	Cancellable
	// Thundering is whether thunder starts.
	Thundering bool
	Cause      WeatherCause
}

// OnThunderChange listens to thunder starting and stopping.
func OnThunderChange(s *Setup, fn func(e *ThunderChangeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.thunderEv, fn, p, opts...)
}

// weatherGuard is the weather's guard: the change's WeatherChangeEvent or ThunderChangeEvent.
func (s *Host) weatherGuard(c weather.Change) bool {
	if s.game == nil {
		return true
	}
	if c.Thunder {
		ev := &s.game.thunderEv
		if !ev.Has() {
			return true
		}
		e := ThunderChangeEvent{Thundering: c.On, Cause: c.Cause}
		ev.fire(&e)
		return !e.Cancelled()
	}
	ev := &s.game.weatherEv
	if !ev.Has() {
		return true
	}
	e := WeatherChangeEvent{Raining: c.On, Cause: c.Cause}
	ev.fire(&e)
	return !e.Cancelled()
}
