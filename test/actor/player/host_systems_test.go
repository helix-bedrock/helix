package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
)

// TestSystemsMiddlePlugin checks a plugin in the middle of others that wrap it steps out.
func TestSystemsMiddlePlugin(t *testing.T) {
	var owners *plugin.Owners
	var vanilla int32
	w := playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		owners = s.Owners()
		vanilla = s.Systems().ItemLifetime
		s.Systems().MoveCost = func(*player.Player, *player.MoveInfo) float32 { return 1 }
		for name, add := range map[string]float32{"a": 10, "b": 100, "c": 1000} {
			sys := s.As(name).Systems()
			next := sys.MoveCost
			sys.MoveCost = func(p *player.Player, m *player.MoveInfo) float32 { return next(p, m) + add }
			sys.ItemLifetime = int32(add)
		}
	}})
	sys := w.HostIn.Systems()
	// lifetime is how long an item dropped now stays.
	lifetime := func() (ticks int32) {
		w.Run(func(*world.Region) {
			i := w.Host.SpawnItem(w.Dim, player.ItemStack{Name: itemname.Stick, Count: 1}, w.Player.Position(), mgl32.Vec3{})
			ticks = i.TicksLeft()
			i.Remove()
		})
		return ticks
	}
	want := func(v float32) {
		t.Helper()
		if got := sys.MoveCost(nil, nil); got != v {
			t.Fatalf("got %v, want %v", got, v)
		}
	}
	want(1111)
	owners.SetEnabled("b", false)
	want(1011)
	owners.SetEnabled("a", false)
	owners.SetEnabled("c", false)
	want(1)
	if v := lifetime(); v != vanilla {
		t.Fatalf("items vanish at %d", v)
	}
	owners.SetEnabled("b", true)
	want(101)
	if v := lifetime(); v != 100 {
		t.Fatalf("items vanish at %d", v)
	}
	if n := testing.AllocsPerRun(100, func() { sys.MoveCost(nil, nil) }); n != 0 {
		t.Fatalf("%v allocations a call", n)
	}
}
