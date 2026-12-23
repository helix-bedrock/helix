package sim_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// TestSelectorArguments runs /testfor with the arguments a selector filters by, over two
// players, a cow and an armour stand in a live world, and checks how many it finds.
func TestSelectorArguments(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	join := func(name string) *sim.Bot {
		t.Helper()
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, packet.IDCommandOutput)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha := join("alpha")
	join("bravo")
	eventually(t, "both players online", func() bool { return len(w.Server.Players()) == 2 })
	pa, _ := w.Host.FindName("alpha")
	var stand mgl32.Vec3
	done := make(chan bool)
	pa.Run(func(p *player.Player) {
		p.SetPermission(player.PermissionOperator)
		stick, _ := p.Host().NewItem("stick", 5, 0)
		p.Inventory().SetItem(0, stick)
		stand = p.State().Position.Add(mgl32.Vec3{3, 0, 0})
		_, cow := p.Host().SpawnMob(p.Dimension(), "minecraft:cow", p.State().Position.Add(mgl32.Vec3{0, 0, 3}), 0)
		_, armour := p.Host().SpawnMob(p.Dimension(), "minecraft:armor_stand", stand, 0)
		done <- cow && armour
	})
	if !<-done {
		t.Fatal("no cow or armour stand")
	}
	at := fmt.Sprintf("x=%.2f,y=%.2f,z=%.2f", stand[0]-0.5, stand[1], stand[2]-0.5)
	for i, c := range []struct {
		args string
		want int
	}{
		{"family=player", 2}, {"family=!player", 2}, {"family=cow", 1}, {"family=Cow", 0}, {"family=mob", 2},
		{"family=mob,family=!cow", 1}, {"family=nosuch", 0}, {"type=armor_stand," + at + ",dx=0", 1},
		{"type=armor_stand," + at + ",dx=0,dy=-5", 1}, {"type=armor_stand,x=0,y=300,z=0,dx=5", 0},
		{"rx=90,rxm=-90,ry=180,rym=-180", 4}, {"rym=180", 0}, {"family=mob,c=1", 1},
		{"hasitem={item=stick}", 1}, {"hasitem={item=stick,quantity=5,location=slot.hotbar,slot=0}", 1},
		{"hasitem={item=stick,quantity=0}", 3}, {"hasitem=[{item=stick},{item=apple}]", 0},
		{"has_property={minecraft:climate_variant=\"temperate\"}", 1}, {"has_property={property=!minecraft:climate_variant}", 3},
		{"haspermission={camera=enabled}", 2}, {"haspermission={camera=disabled}", 0},
	} {
		time.Sleep(250 * time.Millisecond) // a player earns a command every 4 ticks
		line := "testfor @e[" + c.args + "]"
		if err := alpha.Send(&packet.CommandRequest{CommandLine: line}); err != nil {
			t.Fatal(err)
		}
		var o *packet.CommandOutput
		eventually(t, "the answer to "+line, func() bool {
			got := alpha.Received(packet.IDCommandOutput)
			if len(got) <= i {
				return false
			}
			o, _ = got[i].(*packet.CommandOutput)
			return o != nil
		})
		got := 0
		if m := o.OutputMessages[0]; m.Success && len(m.Parameters) == 1 {
			got = len(strings.Split(m.Parameters[0], ", "))
		}
		if got != c.want {
			t.Errorf("%s: found %d, want %d (%+v)", line, got, c.want, o.OutputMessages)
		}
	}
}
