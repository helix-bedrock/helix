package player

import (
	"errors"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// Freezing, stepping and sprinting the world's ticks (Helix's own; BDS has none of it). The
// work is the scheduler's (world/tickstate.go); the Host adds the event plugins can refuse a
// change with, keeps its own global loop (sleeping, weather) in step and tells the clients
// their clocks stand still.

// ErrTickStateCancelled is the error of a tick state call a TickStateEvent listener refused.
var ErrTickStateCancelled = errors.New("player: tick state change cancelled")

// TickStateEvent fires before the world's ticks are frozen, unfrozen, stepped or sprinted.
// Cancelled, the change does not happen. A step or sprint ending on its own fires nothing.
// Runs: the goroutine that asked for the change.
type TickStateEvent struct {
	Cancellable
	// From is what the ticks are doing now.
	From world.TickMode
	// To is what they are about to do: world.TickFrozen for a freeze, world.TickRunning for
	// an unfreeze, world.TickStepping for a step, world.TickSprinting for a sprint.
	To world.TickMode
	// Ticks is how many ticks the step or sprint runs; 0 for a freeze or unfreeze.
	Ticks int64
}

// OnTickState listens to the world's ticks being frozen, unfrozen, stepped and sprinted.
func OnTickState(s *Setup, fn func(e *TickStateEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.tickStateEv, fn, p, opts...)
}

// tickGate is the Host's part in the world's ticks.
type tickGate struct {
	// sched is the scheduler whose ticks the Host's calls change, nil until
	// SetTickScheduler.
	sched atomic.Pointer[world.Scheduler]
	// gate is the global loop's place in the world's ticks.
	gate world.SimGate
}

// SetTickScheduler gives the Host the scheduler its dimensions tick on, so its tick state
// calls work and its global loop (sleeping, weather) freezes with the regions. Call it once,
// before players join.
func (s *Host) SetTickScheduler(sched *world.Scheduler) {
	if sched == nil || !s.ticks.sched.CompareAndSwap(nil, sched) {
		return
	}
	sched.Register(&s.ticks.gate)
}

// globalSimulates reports whether the global loop simulates now, counting one of its ticks:
// false while the world's ticks are frozen. Global owner only.
func (s *Host) globalSimulates() bool {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return true
	}
	_, run := sched.Advance(&s.ticks.gate)
	return run
}

// clockPaused reports whether clients are told the clock stands still: while it is paused, or the
// world's ticks are frozen or stepped. Runs: anywhere.
func (s *Host) clockPaused() bool {
	if s.clock != nil && s.clock.Paused() {
		return true
	}
	sched := s.ticks.sched.Load()
	return sched != nil && sched.Frozen() && !sched.Sprinting()
}

// TickState reads what the world's ticks are doing. Runs: anywhere.
func (s *Host) TickState() world.TickState {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return world.TickState{Length: world.TickDuration}
	}
	return sched.TickState()
}

// tickStateAllowed fires the TickStateEvent of a change to mode and reports whether no
// listener refused it.
func (s *Host) tickStateAllowed(sched *world.Scheduler, to world.TickMode, ticks int64) bool {
	if s.game == nil || !s.game.tickStateEv.Has() {
		return true
	}
	e := TickStateEvent{From: sched.TickState().Mode, To: to, Ticks: ticks}
	s.game.tickStateEv.fire(&e)
	return !e.Cancelled()
}

// FreezeTicks stops the world's simulation: mobs and every other entity that is not a
// player, block ticks, random ticks, block entities, liquids, fire, crops, redstone,
// spawning, the time of day and the weather stand still. Players are never frozen: they
// move, chat, run commands, break and place, and what they ride (with everyone riding
// along) keeps ticking. During a sprint it only sets what the world goes back to. It reports
// whether that changed anything (false when frozen already). Errors: ErrTickStateCancelled.
// Runs: anywhere.
func (s *Host) FreezeTicks() (bool, error) {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return false, nil
	}
	if !s.tickStateAllowed(sched, world.TickFrozen, 0) {
		return false, ErrTickStateCancelled
	}
	changed := sched.Freeze()
	s.SyncClocks()
	return changed, nil
}

// UnfreezeTicks lets the world's simulation run again, ending a step; during a sprint it
// only sets what the world goes back to. It reports whether that changed anything. Errors:
// ErrTickStateCancelled. Runs: anywhere.
func (s *Host) UnfreezeTicks() (bool, error) {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return false, nil
	}
	if !s.tickStateAllowed(sched, world.TickRunning, 0) {
		return false, ErrTickStateCancelled
	}
	changed := sched.Unfreeze()
	s.SyncClocks()
	return changed, nil
}

// StepTicks runs n ticks of a frozen world at the tick rate, then it is frozen again; every
// region runs exactly n. Errors: ErrTickStateCancelled, world.ErrNotFrozen,
// world.ErrSprinting, world.ErrTickCount (n outside 1 to world.MaxTickRun). Runs: anywhere.
func (s *Host) StepTicks(n int64) error {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return world.ErrNotFrozen
	}
	if !s.tickStateAllowed(sched, world.TickStepping, n) {
		return ErrTickStateCancelled
	}
	return sched.Step(n)
}

// StopStepTicks ends a step early, leaving the world frozen, and reports whether a step was
// running. Errors: ErrTickStateCancelled. Runs: anywhere.
func (s *Host) StopStepTicks() (bool, error) {
	sched := s.ticks.sched.Load()
	if sched == nil || sched.TickState().Mode != world.TickStepping {
		return false, nil
	}
	if !s.tickStateAllowed(sched, world.TickFrozen, 0) {
		return false, ErrTickStateCancelled
	}
	return sched.StopStep(), nil
}

// SprintTicks runs n ticks of the world as fast as it can, frozen or not, then puts it back
// to running or frozen, whichever it was, and calls done (which may be nil) with how the
// sprint went, on a goroutine of the scheduler's. A sprint already running is replaced (its
// done hears it was not complete). Errors: ErrTickStateCancelled, world.ErrTickCount (n
// outside 1 to world.MaxTickRun). Runs: anywhere.
func (s *Host) SprintTicks(n int64, done func(world.SprintResult)) error {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return world.ErrTickCount
	}
	if !s.tickStateAllowed(sched, world.TickSprinting, n) {
		return ErrTickStateCancelled
	}
	return sched.Sprint(n, func(r world.SprintResult) {
		// The time of day moved by the sprint's ticks, and the clock may run again.
		s.SyncClocks()
		if done != nil {
			done(r)
		}
	})
}

// StopSprintTicks ends a sprint early: the world goes back to what it was and the sprint's
// done hears how far it got. It reports whether a sprint was running. Errors:
// ErrTickStateCancelled. Runs: anywhere.
func (s *Host) StopSprintTicks() (bool, error) {
	sched := s.ticks.sched.Load()
	if sched == nil || !sched.Sprinting() {
		return false, nil
	}
	if !s.tickStateAllowed(sched, sched.TickState().Resume, 0) {
		return false, ErrTickStateCancelled
	}
	return sched.StopSprint(), nil
}

// TickTimes sums up the last 100 simulated region ticks: mean and percentiles. Runs:
// anywhere; allocates nothing.
func (s *Host) TickTimes() world.TickTimeStats {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return world.TickTimeStats{}
	}
	return sched.TickTimes()
}

// MaxTickRate is the highest tick rate SetTickRate takes, in ticks a second; MinTickRate the
// lowest.
const (
	MinTickRate = 1.0
	MaxTickRate = float64(time.Second / world.MinTickLength)
)

// SetTickRate runs the world at tps ticks a second, clamped to MinTickRate and MaxTickRate;
// world.MaxTPS (20, BDS's rate) is normal. Everything that counts ticks follows: regions,
// scheduled block ticks, the time of day, weather, plugin tasks; clients still run at their
// own 20. It returns the rate set. Not saved: a restart runs at 20. Runs: anywhere.
func (s *Host) SetTickRate(tps float64) float64 {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return world.MaxTPS
	}
	tps = min(max(tps, MinTickRate), MaxTickRate)
	sched.SetTickLength(time.Duration(float64(time.Second) / tps))
	s.SyncClocks()
	return s.TickRate()
}

// TickRate is the tick rate the world aims for: world.MaxTPS unless SetTickRate changed it.
// Runs: anywhere.
func (s *Host) TickRate() float64 {
	sched := s.ticks.sched.Load()
	if sched == nil {
		return world.MaxTPS
	}
	return float64(time.Second) / float64(sched.TickLength())
}

// TellOperators shows every operator online but except (nil for no one) the line text as
// from's doing, in BDS's style for command output: in italics, "[name: text]". Runs:
// anywhere.
func (s *Host) TellOperators(from string, except *Player, text string) {
	s.sendOperators(except, &packet.Text{TextType: packet.TextTypeRaw, Message: "§7§o[" + from + ": " + text + "]"})
}

// sendOperators sends a packet to every operator online but except, nil for no one. Runs: anywhere.
func (s *Host) sendOperators(except *Player, pk packet.Packet) {
	if s.global == nil {
		return
	}
	for _, pl := range s.global.online() {
		if pl == except {
			continue
		}
		pl.Run(func(p *Player) {
			if p.abilities.Permission == PermissionOperator {
				p.send(pk)
			}
		})
	}
}

// keepRideTicking keeps what the player rides, and everyone riding along, ticking through a
// tick in which the world's ticks are frozen, so vehicles stay usable. Runs: the player's
// region, in the player's tick.
func (p *Player) keepRideTicking(r *world.Region) {
	if p.vehicle == nil || r.Simulating() {
		return
	}
	r.KeepTicking(p.vehicle.rideEntity())
	for _, rider := range p.vehicle.riders().Riders() {
		// Only while frozen and riding, so the scan for the mob's entity is no hot path.
		if rm, ok := rider.(*mob.Mob); ok {
			if o, ok := p.s.entityByID(r, rm.ID()).(*Mob); ok {
				r.KeepTicking(o.entity)
			}
		}
	}
}

// Apart runs fn, which reads the Host or the world's settings from a goroutine of its own, such as the one saving
// level.dat, while nothing copies or puts back their memory (debug/playback), so it never sees a world that is half of
// one tick and half of another. fn must not wait for a region or the global owner, nor call Apart. Runs: anywhere but in Still.
func (h *Host) Apart(fn func()) {
	h.apart.RLock()
	defer h.apart.RUnlock()
	fn()
}

// Still runs fn while no work of Apart runs. Hold the dimensions and the clock first (HoldClock).
func (h *Host) Still(fn func()) {
	h.apart.Lock()
	defer h.apart.Unlock()
	fn()
}
