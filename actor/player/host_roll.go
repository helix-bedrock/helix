package player

import (
	"slices"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/helix-bedrock/protocol/packet"
)

// roll is who is on the server, whichever world they are in. Each world has a list of its own players
// besides (global); an account has its place here from before it is on one until it is off.
//
// Everything that decides who may come in holds mu, so two worlds that let players in at the same moment cannot both
// give away the last place, nor let the same account in twice.
type roll struct {
	mu sync.Mutex
	// players are those with a place, by account, and order the same in the order they came.
	players map[uuid.UUID]*Player
	order   []*Player
	// shut is set once the server lets nobody in any more.
	shut bool
	// list is a copy of order, made after every change.
	list atomic.Pointer[[]*Player]
}

// Server is what h shares with the other worlds of its server. Runs: anywhere.
func (h *Host) Server() *Server { return h.server }

// Online returns the players online in every world of the server; Host.Online has those of one world.
// Runs: anywhere.
func (s *Server) Online() []*Player {
	if l := s.roll.list.Load(); l != nil {
		return *l
	}
	return nil
}

// Find returns the player with the identity UUID id, whichever world they are in. Runs: anywhere.
func (s *Server) Find(id uuid.UUID) (*Player, bool) { return findPlayer(s.Online(), id) }

// FindName is the player with a name, any case, whichever world they are in. One who is being let in at this moment
// is found or refused: whoever takes a name off the allowlist and then kicks it leaves nobody behind. Runs: anywhere.
func (s *Server) FindName(name string) (*Player, bool) {
	return namedPlayer(s.settled(), name)
}

// FindXUID is FindName for an Xbox user ID. Runs: anywhere.
func (s *Server) FindXUID(xuid string) (*Player, bool) {
	return playerWhere(s.settled(), func(p *Player) bool { return p.xuid == xuid })
}

// settled is Online once everybody being let in now has a place or was refused.
func (s *Server) settled() []*Player {
	s.roll.mu.Lock()
	defer s.roll.mu.Unlock()
	return s.Online()
}

// findPlayer is the player of list with the identity UUID id.
func findPlayer(list []*Player, id uuid.UUID) (*Player, bool) {
	return playerWhere(list, func(p *Player) bool { return p.uuid == id })
}

// playerWhere is the first player of list that is the one meant.
func playerWhere(list []*Player, meant func(p *Player) bool) (*Player, bool) {
	i := slices.IndexFunc(list, meant)
	if i < 0 {
		return nil, false
	}
	return list[i], true
}

// Shut lets nobody in any more and disconnects everybody in every world with reason, as Host.Kick does for one world.
// Runs: anywhere.
func (s *Server) Shut(reason int32) {
	s.roll.mu.Lock()
	s.roll.shut = true
	s.roll.mu.Unlock()
	disconnect(s.Online(), reason)
}

// disconnect disconnects all of list at the same time and returns once each one was told, or its connection gave up
// waiting.
func disconnect(list []*Player, reason int32) {
	var wg sync.WaitGroup
	for _, p := range list {
		wg.Go(func() { p.s.refuse(p.conn, reason) })
	}
	wg.Wait()
}

// admit gives p a place on the server to play in h, and counts it among the players h waits for when it closes.
// If it may not come in, ok is false and reason is what it is told. Runs: h's global owner, which then puts p on h's
// own list.
func (s *Server) admit(h *Host, p *Player) (reason int32, ok bool) {
	s.roll.mu.Lock()
	defer s.roll.mu.Unlock()
	allowed, pastLimit := true, false
	if s.allowlist != nil {
		allowed, pastLimit = s.allowlist.Admits(p)
	}
	_, online := s.roll.players[p.uuid]
	switch {
	case s.roll.shut || h.closed:
		return packet.DisconnectReasonShutdown, false
	case online:
		return packet.DisconnectReasonServerIdConflict, false
	case !allowed:
		return packet.DisconnectReasonNotAllowed, false
	case len(s.roll.players) >= int(s.maxPlayers.Load()) && !pastLimit:
		return packet.DisconnectReasonServerFull, false
	}
	s.roll.add(p)
	h.wg.Add(1)
	return 0, true
}

// add gives p a place. Holds mu.
func (r *roll) add(p *Player) {
	if r.players == nil {
		r.players = map[uuid.UUID]*Player{}
	}
	r.players[p.uuid] = p
	r.order = append(r.order, p)
	r.publish()
}

// leave takes p's place back. Runs: the global owner of p's world, together with taking p off that
// world's list.
func (s *Server) leave(p *Player) {
	s.roll.mu.Lock()
	defer s.roll.mu.Unlock()
	if s.roll.players[p.uuid] != p {
		return
	}
	delete(s.roll.players, p.uuid)
	s.roll.order = slices.DeleteFunc(s.roll.order, func(o *Player) bool { return o == p })
	s.roll.publish()
}

// publish makes list again. Holds mu.
func (r *roll) publish() {
	list := slices.Clone(r.order)
	r.list.Store(&list)
}

// setMaxPlayers is Host.SetMaxPlayers without telling anyone.
func (s *Server) setMaxPlayers(n int) (set, bound int) {
	s.roll.mu.Lock()
	defer s.roll.mu.Unlock()
	online := len(s.roll.players)
	switch {
	case n < online || n < 0:
		n, bound = online, -1
	case n > s.maxPlayersCap:
		n, bound = s.maxPlayersCap, 1
	}
	s.maxPlayers.Store(int32(n)) //nolint:gosec // at most maxPlayersCap
	return n, bound
}

// close takes h off the open worlds and has the server let nobody into it any more, and returns once those let in before are on h's list.
func (s *Server) close(h *Host) {
	s.roll.mu.Lock()
	h.closed = true
	list := slices.DeleteFunc(slices.Clone(s.Worlds()), func(o *Host) bool { return o == h })
	s.worlds.Store(&list)
	s.roll.mu.Unlock()
	h.global.call(func() {})
}
