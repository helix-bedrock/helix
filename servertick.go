package helix

import (
	"time"

	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/world"
)

// TPS is the server's ticks per second: the mean TPS of every region of every dimension
// (world.Region.TPS), world.MaxTPS with none. One lagging region pulls it down only by its
// share; Dimension.Regions gives each region's own. Runs: anywhere.
func (s *Server) TPS() float64 {
	sum, n := 0.0, 0
	for _, d := range []*world.Dimension{s.overworld, s.nether, s.end} {
		if d == nil {
			continue
		}
		ds, dn := d.SumTPS()
		sum, n = sum+ds, n+dn
	}
	if n == 0 {
		return world.MaxTPS
	}
	return sum / float64(n)
}

// SetTickRate runs the world at tps ticks a second, from 1 to 10000 (outside that it is
// clamped); world.MaxTPS (20, BDS's rate) is normal. The world's tick counts at the rate
// set; how often regions really tick is up to the machine (TickTimes, TPS). A test and debugging tool: everything
// that counts ticks (regions, scheduled block ticks, the time of day, weather, plugin
// tasks) speeds up or slows down together, while clients still run at their own 20. Runs:
// anywhere, after Run started.
func (s *Server) SetTickRate(tps float64) {
	if h := s.players.Load(); h != nil {
		h.SetTickRate(tps)
	}
}

// TickRate is the tick rate the world aims for: world.MaxTPS unless SetTickRate changed it.
// Runs: anywhere.
func (s *Server) TickRate() float64 {
	if s.ticker == nil {
		return world.MaxTPS
	}
	return float64(time.Second) / float64(s.ticker.TickLength())
}

// TickState reads what the world's ticks are doing: running, frozen, stepping or sprinting
// (with the ticks left), the world's tick and the tick length. Runs: anywhere.
func (s *Server) TickState() world.TickState {
	if h := s.players.Load(); h != nil {
		return h.TickState()
	}
	return world.TickState{Length: world.TickDuration}
}

// TickTimes sums up the last 100 simulated region ticks: their mean, P50, P95 and P99.
// Runs: anywhere.
func (s *Server) TickTimes() world.TickTimeStats {
	if s.ticker == nil {
		return world.TickTimeStats{}
	}
	return s.ticker.TickTimes()
}

// FreezeTicks stops the world's simulation (Helix's own; BDS has no tick freeze): mobs and
// other entities, block ticks, random ticks, block entities, liquids, fire, crops,
// redstone, spawning, the time of day and the weather stand still. Players are never
// frozen, and what a player rides keeps ticking. It reports whether that changed anything.
// A player.TickStateEvent listener can refuse it (player.ErrTickStateCancelled), as it can
// every call below. Neither this nor the tick rate is saved: a restart runs normally.
// Runs: anywhere, after Run started.
func (s *Server) FreezeTicks() (bool, error) {
	if h := s.players.Load(); h != nil {
		return h.FreezeTicks()
	}
	return false, nil
}

// UnfreezeTicks lets the world's simulation run again, ending a step; during a sprint it
// sets what the world goes back to. It reports whether that changed anything. Runs:
// anywhere, after Run started.
func (s *Server) UnfreezeTicks() (bool, error) {
	if h := s.players.Load(); h != nil {
		return h.UnfreezeTicks()
	}
	return false, nil
}

// StepTicks runs n ticks (1 to world.MaxTickRun) of a frozen world at the tick rate, after
// which it is frozen again: every region runs exactly n. world.ErrNotFrozen when the world
// is not frozen. Runs: anywhere, after Run started.
func (s *Server) StepTicks(n int64) error {
	if h := s.players.Load(); h != nil {
		return h.StepTicks(n)
	}
	return world.ErrNotFrozen
}

// StopStepTicks ends a step early, leaving the world frozen; it reports whether a step was
// running. Runs: anywhere, after Run started.
func (s *Server) StopStepTicks() (bool, error) {
	if h := s.players.Load(); h != nil {
		return h.StopStepTicks()
	}
	return false, nil
}

// SprintTicks runs n ticks (1 to world.MaxTickRun) of the world as fast as it can, frozen
// or not, then puts it back to running or frozen, whichever it was, and calls done (nil for
// none) with how it went, on a goroutine of the scheduler's. A sprint already running is
// replaced. Runs: anywhere, after Run started.
func (s *Server) SprintTicks(n int64, done func(world.SprintResult)) error {
	if h := s.players.Load(); h != nil {
		return h.SprintTicks(n, done)
	}
	return world.ErrTickCount
}

// StopSprintTicks ends a sprint early; it reports whether one was running. Runs: anywhere,
// after Run started.
func (s *Server) StopSprintTicks() (bool, error) {
	if h := s.players.Load(); h != nil {
		return h.StopSprintTicks()
	}
	return false, nil
}

// clockSyncTicks is how often BDS tells clients the time.
const clockSyncTicks = 256

// Clock returns the world clock. Valid once the world is open. Safe from any goroutine.
func (s *Server) Clock() *daytime.Clock { return s.clock }

// SetTime changes the time and tells everyone online. Safe from any goroutine.
func (s *Server) SetTime(time int32) {
	s.clock.Set(time)
	if host := s.players.Load(); host != nil {
		host.SyncClocks()
	}
}

// SetRandomTickSpeed changes the randomtickspeed game rule in every dimension from the next
// tick on. level.dat keeps its own value, so a restart goes back to it. Valid once the world is
// open. Safe from any goroutine.
func (s *Server) SetRandomTickSpeed(speed int32) {
	for _, d := range []*world.Dimension{s.overworld, s.nether, s.end} {
		if d != nil {
			d.SetRandomTickSpeed(speed)
		}
	}
}
