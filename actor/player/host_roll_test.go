package player

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/ops"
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

// TestNamesInEveryWorld checks that a name reaches a player of another world only where a command asks for it, that
// the runner's own world comes first, and that selectors stay in their world.
func TestNamesInEveryWorld(t *testing.T) {
	s, worlds := twoWorlds(maxConnections)
	here, there := &Player{uuid: uuid.New(), name: "Here"}, &Player{uuid: uuid.New(), name: "There", xuid: "7"}
	for i, p := range []*Player{here, there} {
		worlds[i].global = newGlobal(nil)
		defer worlds[i].global.close()
		p.s = worlds[i]
		if _, ok := s.admit(worlds[i], p); !ok {
			t.Fatal("not let in")
		}
		worlds[i].global.list.Store(&[]*Player{p})
	}
	for _, c := range []struct {
		sel  command.Selector
		want []command.Target
	}{
		{command.Selector{Name: "there"}, nil},
		{command.Selector{Name: "there", AnyWorld: true}, []command.Target{there}},
		{command.Selector{Name: "here", AnyWorld: true}, []command.Target{here}},
		{command.Selector{Name: "nobody", AnyWorld: true}, nil},
	} {
		if got := worlds[0].Console().Targets(c.sel); !slices.Equal(got, c.want) {
			t.Errorf("%+v found %v, want %v", c.sel, got, c.want)
		}
	}
	if got := worlds[0].selectorCandidates(nil, command.Selector{Kind: command.SelectAll, AnyWorld: true}); len(got) != 1 || got[0].p != here {
		t.Errorf("@a chooses from %d players, want the one of its world", len(got))
	}
	if p, ok := s.FindXUID("7"); !ok || p != there {
		t.Error("the Xbox user ID of a player of the other world was not found")
	}
}

// TestOperatorsOfEveryWorld checks that a changed operator list reaches the players of every world.
func TestOperatorsOfEveryWorld(t *testing.T) {
	list := ops.New(ops.Config{Trusted: true})
	s := NewServer(ServerConfig{MaxPlayers: maxConnections, Operators: list})
	var players [2]*Player
	for i := range players {
		h := (&Host{}).putOn(s)
		p := &Player{uuid: uuid.New(), s: h}
		if _, ok := s.admit(h, p); !ok {
			t.Fatal("not let in")
		}
		players[i] = p
	}
	s.operatorsChanged()
	for i, p := range players {
		if len(p.runs.in) != 1 {
			t.Errorf("the player of world %d has %d changes waiting, want 1", i, len(p.runs.in))
		}
	}
}

// TestBanWhileJoining has the allowlist stop admitting a player and kicks it while it joins: each is refused, or found
// by the kick.
func TestBanWhileJoining(t *testing.T) {
	list := allowlist.New(allowlist.Config{Trusted: true})
	s := NewServer(ServerConfig{MaxPlayers: maxConnections, Allowlist: list})
	h := (&Host{}).putOn(s)
	for i := range 2000 {
		p := &Player{uuid: uuid.New(), name: "banned"}
		if err := list.SetOn(false); err != nil {
			t.Fatal(err)
		}
		var in, kicked bool
		var wg sync.WaitGroup
		wg.Go(func() { _, in = s.admit(h, p) })
		wg.Go(func() {
			if err := list.SetOn(true); err != nil {
				t.Error(err)
			}
			_, kicked = s.FindName(p.name)
		})
		wg.Wait()
		if in != kicked {
			t.Fatalf("round %d: let in %v, found by the kick %v", i, in, kicked)
		}
		s.leave(p)
	}
}
