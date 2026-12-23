package player

import (
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/protocol/packet"
)

// GameRules are the game rules as they are now. Safe from any goroutine.
func (s *Host) GameRules() gamerule.Rules { return *s.rules() }

// rules are the game rules as they are now, shared: read only. Safe from any goroutine.
func (s *Host) rules() *gamerule.Rules { return s.ruleSet.Load() }

// SetGameRules changes the game rules with fn, as BDS's /gamerule does: every system reads the
// new ones from its next use, the players online are told of those that changed, and level.dat
// keeps them at the next save. Safe from any goroutine; fn must not call it again.
func (s *Host) SetGameRules(fn func(r *gamerule.Rules)) {
	s.ruleMu.Lock()
	defer s.ruleMu.Unlock()
	old := s.rules()
	next := *old
	fn(&next)
	changed := next.Changed(*old)
	if len(changed) == 0 {
		return
	}
	s.ruleSet.Store(&next)
	if s.onRules != nil {
		s.onRules(next)
	}
	s.Broadcast(&packet.GameRulesChanged{GameRules: changed})
	if next.DoDayLightCycle != old.DoDayLightCycle {
		s.SyncClocks()
	}
}

// GameRule is a true or false game rule's value by its name; ok is false if there is none.
func (s *Host) GameRule(name string) (value, ok bool) {
	u, found := gamerule.Find(name)
	if !found || u.Bool == nil {
		return false, false
	}
	return *u.Bool(s.rules()), true
}

// naturalSpawning reports whether mobs may spawn on their own.
func (s *Host) naturalSpawning() bool { return s.rules().DoMobSpawning && !s.level.NoMobSpawning }

// fallHurts reports whether the falldamage game rule lets falls hurt: landings and ender
// pearls, for players and mobs alike.
func (s *Host) fallHurts() bool { return s.rules().FallDamage }

// spares reports whether a game rule keeps damage of this cause off players, as BDS:
// drowningdamage covers suffocation, falldamage stalagmites and firedamage every fire cause.
func (s *Host) spares(cause DamageCause) bool {
	r := s.rules()
	switch {
	case cause == DamageSuffocation || cause == DamageDrowning:
		return !r.DrowningDamage
	case cause == DamageFall || cause == causeStalagmite:
		return !r.FallDamage
	case cause == DamageFreezing:
		return !r.FreezeDamage
	case cause >= 0 && cause < causeFireLimit && causesFire>>cause&1 != 0:
		return !r.FireDamage
	}
	return false
}
