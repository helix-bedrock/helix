package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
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
	if cause == LightningWeather {
		s.rollHorseTrap(r, pos)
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
	e := TimeSkipEvent{From: t, Skip: dayTicks - t%dayTicks}
	if s.game != nil && s.game.timeSkipEv.Has() {
		s.game.timeSkipEv.fire(&e)
		if e.Cancelled() || e.Skip == 0 {
			return
		}
	}
	s.clock.Set(daytime.Added(t, e.Skip))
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

// SetDifficulty changes the level's difficulty, 0 peaceful to 3 hard, as BDS's /difficulty
// does: every system reads the new one from its next use, every player online is sent it, and
// level.dat keeps it at the next save. Peaceful removes the monsters, each with its next tick. Fire spread follows it too. Safe from any goroutine.
func (s *Host) SetDifficulty(d int32) {
	d = min(max(d, DifficultyPeaceful), DifficultyHard)
	s.difficulty.Store(d)
	if s.fire != nil {
		s.fire.EditRules(func(r *fire.Rules) { r.Difficulty = d })
	}
	s.Broadcast(&packet.SetDifficulty{Difficulty: uint32(d)}) //nolint:gosec // 0 to 3
}

// ChunkLoadEvent is a chunk loaded into the world whole, as the players' simulation distance
// and the dimensions' tickets hold it: read from the world's save, or just generated (New).
// Its blocks, block entities and entities are there to read and change. A chunk loaded only
// because a dispenser at the border of that distance reaches it gets its saved entities when it
// first ticks. Runs: the chunk's region.
type ChunkLoadEvent struct {
	Region *world.Region
	Pos    mcdb.ChunkPos
	// New is true for a chunk generated now, never saved before.
	New bool
}

// OnChunkLoad listens to chunks loading.
func OnChunkLoad(s *Setup, fn func(e *ChunkLoadEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.chunkLoadEv, fn, p, opts...)
}

// ChunkUnloadEvent is a chunk about to unload, nothing holding it any more: what changes in it
// now is saved with it. Runs: the chunk's region.
type ChunkUnloadEvent struct {
	Region *world.Region
	Pos    mcdb.ChunkPos
}

// OnChunkUnload listens to chunks unloading.
func OnChunkUnload(s *Setup, fn func(e *ChunkUnloadEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.chunkUnloadEv, fn, p, opts...)
}

// chunkHooks hears the dimensions' chunks load and unload for the points of interest and the
// events.
func (h *Host) chunkHooks() *world.ChunkHooks {
	return &world.ChunkHooks{
		Loaded: func(r *world.Region, pos mcdb.ChunkPos, generated bool) {
			h.poiChunkLoaded(r, pos)
			if g := h.game; g != nil && g.chunkLoadEv.Has() {
				g.chunkLoadEv.fire(&ChunkLoadEvent{Region: r, Pos: pos, New: generated})
			}
		},
		Unloading: func(r *world.Region, pos mcdb.ChunkPos) {
			if g := h.game; g != nil && g.chunkUnloadEv.Has() {
				g.chunkUnloadEv.fire(&ChunkUnloadEvent{Region: r, Pos: pos})
			}
		},
	}
}

// chunkCorner is the north-west corner of the chunk at pos, at y 0.
func chunkCorner(pos mcdb.ChunkPos) cube.Pos { return cube.Pos{int(pos[0]) << 4, 0, int(pos[1]) << 4} }
