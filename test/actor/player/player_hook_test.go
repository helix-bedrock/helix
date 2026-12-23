package player_test

import (
	"fmt"
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// hookSetup is a Setup whose vanilla packet handler and movement count their calls.
func hookSetup(t testing.TB) (s *player.Setup, vanilla *int) {
	s, err := player.NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	vanilla = new(int)
	if err := player.Handle(s, func(*player.Player, *packet.Text) { *vanilla++ }); err != nil {
		t.Fatal(err)
	}
	if err := s.Movement(func(*player.Player, world.Movement) { *vanilla++ }); err != nil {
		t.Fatal(err)
	}
	return s, vanilla
}

// A plugin's wraps and replacements run while it is on; off, what they wrapped runs alone.
func TestHooksOff(t *testing.T) {
	s, vanilla := hookSetup(t)
	var replaced, wrapped, moved, thought int
	a, b := s.As("a"), s.As("b")
	err := player.Handle(a, func(*player.Player, *packet.Text) { replaced++ })
	if err == nil {
		err = player.WrapHandle(b, func(p *player.Player, pk *packet.Text, next player.PacketHandler[*packet.Text]) {
			wrapped++
			next(p, pk)
		})
	}
	if err == nil {
		err = b.WrapMovement(func(p *player.Player, m world.Movement, next player.MovementHandler) { moved++; next(p, m) })
	}
	if err == nil {
		err = b.Think(func(*player.Player, []packet.Packet) { thought++ })
	}
	if err != nil {
		t.Fatal(err)
	}
	h, p := playertest.Handlers(s), &player.Player{}
	run := func() {
		replaced, wrapped, moved, thought, *vanilla = 0, 0, 0, 0, 0
		h.Handler((&packet.Text{}).ID())(p, &packet.Text{})
		h.Movement(p, world.Movement{})
		h.Think()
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
	if err := player.WrapHandle(s.As("a"), func(*player.Player, *packet.Text, player.PacketHandler[*packet.Text]) { panic("plugin") }); err != nil {
		t.Fatal(err)
	}
	err := s.As("b").WrapMovement(func(p *player.Player, m world.Movement, next player.MovementHandler) { next(p, m) })
	if err != nil {
		t.Fatal(err)
	}
	h, p := playertest.Handlers(s), &player.Player{}
	h.Handler((&packet.Text{}).ID())(p, &packet.Text{})
	if n := s.Owners().Get("a").Stats().Panics; n != 1 || *vanilla != 0 {
		t.Errorf("%d panics and %d vanilla calls, want 1 and 0", n, *vanilla)
	}

	s, _ = hookSetup(t)
	if err := s.Movement(func(*player.Player, world.Movement) { panic("vanilla") }); err != nil {
		t.Fatal(err)
	}
	if err := s.As("b").WrapMovement(func(p *player.Player, m world.Movement, next player.MovementHandler) { next(p, m) }); err != nil {
		t.Fatal(err)
	}
	h = playertest.Handlers(s)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("vanilla's panic was kept from the engine")
			}
		}()
		h.Movement(p, world.Movement{})
	}()
	if n := s.Owners().Get("b").Stats().Panics; n != 0 {
		t.Errorf("vanilla's panic counted for the plugin %d times", n)
	}
}

// BenchmarkMovementWraps is a movement through 50 plugins wrapping it: 0 allocs/op.
func BenchmarkMovementWraps(b *testing.B) {
	s, _ := hookSetup(b)
	for i := range 50 {
		err := s.As(fmt.Sprint(i)).WrapMovement(func(p *player.Player, m world.Movement, next player.MovementHandler) { next(p, m) })
		if err != nil {
			b.Fatal(err)
		}
	}
	h, p := playertest.Handlers(s), &player.Player{}
	b.ReportAllocs()
	for b.Loop() {
		h.Movement(p, world.Movement{})
	}
}

// BenchmarkPacketWraps is a packet through 50 plugins wrapping its handler: 0 allocs/op.
func BenchmarkPacketWraps(b *testing.B) {
	s, _ := hookSetup(b)
	for i := range 50 {
		err := player.WrapHandle(s.As(fmt.Sprint(i)), func(p *player.Player, pk *packet.Text, next player.PacketHandler[*packet.Text]) { next(p, pk) })
		if err != nil {
			b.Fatal(err)
		}
	}
	h, p, pk := playertest.Handlers(s), &player.Player{}, &packet.Text{}
	fn := h.Handler(pk.ID())
	b.ReportAllocs()
	for b.Loop() {
		fn(p, pk)
	}
}
