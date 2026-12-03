package player

import (
	"fmt"
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// hookSetup is a Setup whose vanilla packet handler and movement count their calls.
func hookSetup(t testing.TB) (s *Setup, vanilla *int) {
	s, vanilla = newSetup(nil), new(int)
	if err := Handle(s, func(*Player, *packet.Text) { *vanilla++ }); err != nil {
		t.Fatal(err)
	}
	if err := s.Movement(func(*Player, world.Movement) { *vanilla++ }); err != nil {
		t.Fatal(err)
	}
	return s, vanilla
}

// A plugin's wraps and replacements run while it is on; off, what they wrapped runs alone.
func TestHooksOff(t *testing.T) {
	s, vanilla := hookSetup(t)
	var replaced, wrapped, moved, thought int
	a, b := s.As("a"), s.As("b")
	err := Handle(a, func(*Player, *packet.Text) { replaced++ })
	if err == nil {
		err = WrapHandle(b, func(p *Player, pk *packet.Text, next PacketHandler[*packet.Text]) { wrapped++; next(p, pk) })
	}
	if err == nil {
		err = b.WrapMovement(func(p *Player, m world.Movement, next MovementHandler) { moved++; next(p, m) })
	}
	if err == nil {
		err = b.Think(func(*Player, []packet.Packet) { thought++ })
	}
	if err != nil {
		t.Fatal(err)
	}
	h := s.freeze()
	p := &Player{s: &Host{handlers: h}}
	run := func() {
		replaced, wrapped, moved, thought, *vanilla = 0, 0, 0, 0, 0
		h.handler((&packet.Text{}).ID())(p, &packet.Text{})
		h.movement(p, world.Movement{})
		p.think(nil)
	}
	check := func(what string, want ...int) {
		t.Helper()
		run()
		if got := fmt.Sprint([]int{replaced, wrapped, moved, thought, *vanilla}); got != fmt.Sprint(want) {
			t.Errorf("%s: replaced, wrapped, moved, thought, vanilla %v, want %v", what, got, want)
		}
	}
	check("both on", 1, 1, 1, 1, 1)
	s.Owners().SetEnabled("a", false)
	check("a off", 0, 1, 1, 1, 2)
	s.Owners().SetEnabled("b", false)
	check("both off", 0, 0, 0, 0, 2)
	s.Owners().SetEnabled("a", true)
	s.Owners().SetEnabled("b", true)
	check("on again", 1, 1, 1, 1, 1)
}

// A plugin's panic is counted and the player goes on; a panic in vanilla under a plugin's wrap
// is not the plugin's and passes through.
func TestHookPanics(t *testing.T) {
	s, vanilla := hookSetup(t)
	if err := WrapHandle(s.As("a"), func(*Player, *packet.Text, PacketHandler[*packet.Text]) { panic("plugin") }); err != nil {
		t.Fatal(err)
	}
	err := s.As("b").WrapMovement(func(p *Player, m world.Movement, next MovementHandler) { next(p, m) })
	if err != nil {
		t.Fatal(err)
	}
	h, p := s.freeze(), &Player{}
	h.handler((&packet.Text{}).ID())(p, &packet.Text{})
	if n := s.Owners().Get("a").Stats().Panics; n != 1 || *vanilla != 0 {
		t.Errorf("%d panics and %d vanilla calls, want 1 and 0", n, *vanilla)
	}

	s, _ = hookSetup(t)
	if err := s.Movement(func(*Player, world.Movement) { panic("vanilla") }); err != nil {
		t.Fatal(err)
	}
	if err := s.As("b").WrapMovement(func(p *Player, m world.Movement, next MovementHandler) { next(p, m) }); err != nil {
		t.Fatal(err)
	}
	h = s.freeze()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("vanilla's panic was kept from the engine")
			}
		}()
		h.movement(p, world.Movement{})
	}()
	if n := s.Owners().Get("b").Stats().Panics; n != 0 {
		t.Errorf("vanilla's panic counted for the plugin %d times", n)
	}
}

// BenchmarkMovementWraps is a movement through 50 plugins wrapping it: 0 allocs/op.
func BenchmarkMovementWraps(b *testing.B) {
	s, _ := hookSetup(b)
	for i := range 50 {
		err := s.As(fmt.Sprint(i)).WrapMovement(func(p *Player, m world.Movement, next MovementHandler) { next(p, m) })
		if err != nil {
			b.Fatal(err)
		}
	}
	h, p := s.freeze(), &Player{}
	b.ReportAllocs()
	for b.Loop() {
		h.movement(p, world.Movement{})
	}
}

// BenchmarkPacketWraps is a packet through 50 plugins wrapping its handler: 0 allocs/op.
func BenchmarkPacketWraps(b *testing.B) {
	s, _ := hookSetup(b)
	for i := range 50 {
		err := WrapHandle(s.As(fmt.Sprint(i)), func(p *Player, pk *packet.Text, next PacketHandler[*packet.Text]) { next(p, pk) })
		if err != nil {
			b.Fatal(err)
		}
	}
	h, p, pk := s.freeze(), &Player{}, &packet.Text{}
	fn := h.handler(pk.ID())
	b.ReportAllocs()
	for b.Loop() {
		fn(p, pk)
	}
}
