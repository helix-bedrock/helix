package player

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/helix-bedrock/protocol/packet"
)

// twoWorlds is a server for limit players with two worlds.
func twoWorlds(limit int) (*Server, [2]*Host) {
	s := NewServer(ServerConfig{MaxPlayers: limit})
	return s, [2]*Host{(&Host{}).putOn(s), (&Host{}).putOn(s)}
}

// admitAll asks for a place for each player at the same moment, every second one in the other world, and returns how
// many got one and what the others were told.
func admitAll(s *Server, worlds [2]*Host, players []*Player) (in int32, told map[int32]int) {
	var wg sync.WaitGroup
	var got atomic.Int32
	var mu sync.Mutex
	told = map[int32]int{}
	start := make(chan struct{})
	for i, p := range players {
		wg.Go(func() {
			<-start
			reason, ok := s.admit(worlds[i%len(worlds)], p)
			if ok {
				got.Add(1)
				return
			}
			mu.Lock()
			told[reason]++
			mu.Unlock()
		})
	}
	close(start)
	wg.Wait()
	return got.Load(), told
}

// TestLastPlacesOfTwoWorlds checks that worlds letting players in at the same moment give away no more places than
// the server has, and that a place given back is free in both.
func TestLastPlacesOfTwoWorlds(t *testing.T) {
	const places, asking = 10, 50
	s, worlds := twoWorlds(places)
	players := make([]*Player, asking)
	for i := range players {
		players[i] = &Player{uuid: uuid.New()}
	}
	in, told := admitAll(s, worlds, players)
	if in != places || told[packet.DisconnectReasonServerFull] != asking-places || len(s.Online()) != places {
		t.Fatalf("%d let in, %d online, others told %v", in, len(s.Online()), told)
	}
	if set, bound := s.setMaxPlayers(1); set != places || bound != -1 {
		t.Fatalf("limit %d, bound %d with %d online", set, bound, places)
	}
	s.leave(s.Online()[0])
	for _, w := range worlds {
		p := &Player{uuid: uuid.New()}
		if _, ok := s.admit(w, p); !ok {
			t.Fatal("the free place was refused")
		}
		s.leave(p)
	}
}

// TestOneAccountOneWorld checks that an account that joins two worlds at the same moment gets into one, and that
// only its own leaving frees it.
func TestOneAccountOneWorld(t *testing.T) {
	s, worlds := twoWorlds(maxConnections)
	id := uuid.New()
	players := make([]*Player, 8)
	for i := range players {
		players[i] = &Player{uuid: id}
	}
	in, told := admitAll(s, worlds, players)
	if in != 1 || told[packet.DisconnectReasonServerIdConflict] != len(players)-1 {
		t.Fatalf("%d let in, others told %v", in, told)
	}
	first, _ := s.Find(id)
	for _, p := range players {
		if p != first {
			s.leave(p)
		}
	}
	if p, ok := s.Find(id); !ok || p != first {
		t.Fatal("one that was refused took the place away")
	}
}

// TestClosedWorldLetsNobodyIn checks that a closing world refuses while the other goes on, until the server stops.
func TestClosedWorldLetsNobodyIn(t *testing.T) {
	s, worlds := twoWorlds(maxConnections)
	worlds[0].global = newGlobal(nil)
	s.close(worlds[0])
	worlds[0].global.close()
	if reason, ok := s.admit(worlds[0], &Player{uuid: uuid.New()}); ok || reason != packet.DisconnectReasonShutdown {
		t.Fatalf("a closed world let a player in: %v, reason %d", ok, reason)
	}
	p := &Player{uuid: uuid.New()}
	if _, ok := s.admit(worlds[1], p); !ok {
		t.Fatal("the other world let nobody in")
	}
	s.leave(p)
	s.Shut(packet.DisconnectReasonShutdown)
	if _, ok := s.admit(worlds[1], &Player{uuid: uuid.New()}); ok {
		t.Fatal("a stopped server let a player in")
	}
}

// TestWorldsOfAServer checks that what goes to every world goes to the open ones, in the order they opened.
func TestWorldsOfAServer(t *testing.T) {
	s, worlds := twoWorlds(maxConnections)
	for _, h := range worlds {
		h.global = newGlobal(nil)
		s.open(h)
	}
	if got := s.Worlds(); !slices.Equal(got, worlds[:]) {
		t.Fatalf("%d worlds open, want both in order", len(got))
	}
	s.close(worlds[0])
	if got := s.Worlds(); !slices.Equal(got, worlds[1:]) {
		t.Fatalf("%d worlds open after one closed, want the other", len(got))
	}
	for _, h := range worlds {
		h.global.close()
	}
}
