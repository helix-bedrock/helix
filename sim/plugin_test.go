package sim

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// botPlugin hears of what a player in the world does and runs tasks for it.
type botPlugin struct {
	helix.Plugin
	name string

	moves, inputs, thinks atomic.Int64
	tasks, regions        atomic.Int64
}

func (p *botPlugin) Info() helix.Info {
	return helix.Info{Name: p.name, Description: "Counts what players do."}
}

func (p *botPlugin) Setup(s *helix.Setup) error {
	err := s.Player.WrapMovement(func(pl *player.Player, m world.Movement, next player.MovementHandler) {
		p.moves.Add(1)
		next(pl, m)
	})
	if err == nil {
		err = player.WrapHandle(s.Player, func(pl *player.Player, pk *packet.PlayerAuthInput, next player.PacketHandler[*packet.PlayerAuthInput]) {
			p.inputs.Add(1)
			next(pl, pk)
		})
	}
	if err == nil {
		err = s.Player.Think(func(*player.Player, []packet.Packet) { p.thinks.Add(1) })
	}
	return err
}

func (p *botPlugin) counts() [5]int64 {
	return [5]int64{p.moves.Load(), p.inputs.Load(), p.thinks.Load(), p.tasks.Load(), p.regions.Load()}
}

// Plugins hear of a real player's packets and movement and run tasks where it is, while they
// are on; its tasks end when the player leaves.
func TestPluginsWithPlayer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	list := make([]helix.AnyPlugin, 0, 10)
	for i := range 10 {
		list = append(list, &botPlugin{name: "Bot" + strconv.Itoa(i)})
	}
	w, err := Start(ctx, Config{Plugins: list}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	p, ok := list[0].(*botPlugin)
	last, ok2 := list[len(list)-1].(*botPlugin)
	if !ok || !ok2 {
		t.Fatal("not the plugins given")
	}
	bots, err := w.joinBots(ctx, 1, player.GameModeSurvival)
	if err != nil {
		t.Fatal(err)
	}
	bots.drive(w, walker)
	pl := w.Server.Players()[0]
	start := func() {
		p.ForPlayer(pl).Every(50*time.Millisecond, func(got *player.Player) {
			if got == pl {
				p.tasks.Add(1)
			}
		})
		p.ForRegion(w.Dim, cube.Pos{}).Every(50*time.Millisecond, func(*world.Region) { p.regions.Add(1) })
	}
	start()
	eventually(t, "every kind of call", func() bool {
		for _, n := range p.counts() {
			if n == 0 {
				return false
			}
		}
		return last.moves.Load() > 0 && last.inputs.Load() > 0 && last.thinks.Load() > 0
	})

	if err := w.Server.Plugins().Disable(p.name); err != nil {
		t.Fatal(err)
	}
	// A tick under way may finish with the plugin still in it.
	time.Sleep(500 * time.Millisecond)
	off, others := p.counts(), last.moves.Load()
	eventually(t, "the other plugin", func() bool { return last.moves.Load() > others+5 })
	if got := p.counts(); got != off {
		t.Errorf("a plugin that is off went from %v to %v calls", off, got)
	}
	if err := w.Server.Plugins().Enable(p.name); err != nil {
		t.Fatal(err)
	}
	eventually(t, "packets after turning on", func() bool { return p.inputs.Load() > off[1] && p.moves.Load() > off[0] })
	if got := p.tasks.Load(); got != off[3] {
		t.Error("a task came back with the plugin")
	}

	task := p.ForPlayer(pl).Every(50*time.Millisecond, func(*player.Player) {})
	bots.close()
	eventually(t, "the player's task to end", task.Over)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}
