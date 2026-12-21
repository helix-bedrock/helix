package player

import (
	"errors"
	"sync"
	"time"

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

// toldCheats is whether clients are told the world has cheats: never while players can earn
// achievements, which clients refuse in a world with cheats.
func (h *Host) toldCheats() bool { return h.Cheats() && !h.achievementsOn() }

// SetCheats turns the world's cheats on or off, as BDS's /changesetting allow-cheats: every
// player's client is told. level.dat keeps it, but the server's configuration decides again at the
// next start. Runs: anywhere.
func (h *Host) SetCheats(on bool) {
	h.noCheats.Store(!on)
	h.Broadcast(&packet.SetCommandsEnabled{Enabled: h.toldCheats()})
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
				p.save(p.entity.Position(), p.entity.Rotation())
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
	h.saveMaps()
	h.saveVillages()
}
