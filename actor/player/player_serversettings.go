package player

import (
	"errors"
	"sync"
	"time"

	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/protocol/packet"
)

// maxConnections is the most players BDS lets /setmaxplayers allow.
const maxConnections = 40

// ErrSaveHeld is what WorldSaver.Hold returns when the world is held already.
var ErrSaveHeld = errors.New("player: the world is held already")

// WorldSaver holds the world's saved files still, so they can be copied while the server runs:
// what /save works on. Its methods may be called from anywhere and never wait for the disk.
type WorldSaver interface {
	// Hold saves everything as it is now and starts to make files that stay as they are until
	// Resume. ErrSaveHeld when that was done already.
	Hold() error
	// Files are the held files, as path:size with the path relative to the worlds folder; ok is
	// false while they are not ready or nothing is held. An error means holding failed, after
	// which nothing is held.
	Files() (files []string, ok bool, err error)
	// Resume lets go of the held files; false when none are ready.
	Resume() bool
}

// Saves is what holds the world's files still for a backup; nil when the server has nothing
// that does. Runs: anywhere.
func (h *Host) Saves() WorldSaver { return h.saves }

// StopServer shuts the server down as it does normally: everyone is disconnected and the world
// saved. It does not wait for that; false when the server cannot be stopped from here. Runs:
// anywhere.
func (h *Host) StopServer() bool {
	if h.stopServer == nil {
		return false
	}
	h.stopServer()
	return true
}

// Cheats is whether players may run cheat commands. Runs: anywhere.
func (h *Host) Cheats() bool { return !h.noCheats.Load() }

// SetCheats turns the world's cheats on or off, as BDS's /changesetting allow-cheats: every
// player's client is told. level.dat keeps it, but the server's configuration decides again at the
// next start. Runs: anywhere.
func (h *Host) SetCheats(on bool) {
	h.noCheats.Store(!on)
	h.Broadcast(&packet.SetCommandsEnabled{Enabled: on})
}

// SetMaxPlayers changes how many players may be online at once until the server stops, as BDS's
// /setmaxplayers: never below the players online now, never above BDS's 40 (or the server's own
// setting when that is higher). It returns the number set, and which bound changed it: -1 the
// players online, 1 the most allowed, 0 neither. Runs: anywhere.
func (h *Host) SetMaxPlayers(n int) (set, bound int) {
	online := len(h.Online())
	switch {
	case n < online || n < 0:
		n, bound = online, -1
	case n > h.maxPlayersCap:
		n, bound = h.maxPlayersCap, 1
	}
	h.maxPlayers.Store(int32(n)) //nolint:gosec // at most maxPlayersCap
	if h.onMaxPlayers != nil {
		h.onMaxPlayers()
	}
	return n, bound
}

// leftCheckEvery is how often SaveAll looks whether a player it waits for has left.
const leftCheckEvery = 50 * time.Millisecond

// SaveAll saves every player online, each on its own region, and the maps and villages, and
// returns once they are in the stores or quit closes. A player who leaves meanwhile is saved by
// leaving. Runs: anywhere but a region's tick, which it would wait for.
func (h *Host) SaveAll(quit <-chan struct{}) {
	var wg sync.WaitGroup
	for _, p := range h.Online() {
		done := make(chan struct{})
		if !p.Run(func(p *Player) {
			defer close(done)
			if p.entity != nil && p.moving == nil {
				p.saveNow()
			}
		}) {
			continue
		}
		wg.Go(func() {
			t := time.NewTicker(leftCheckEvery)
			defer t.Stop()
			for !p.Left() {
				select {
				case <-done:
					return
				case <-quit:
					return
				case <-t.C:
				}
			}
		})
	}
	wg.Wait()
	h.maps.Save()
	h.saveVillages()
	h.savePOIs()
}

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
