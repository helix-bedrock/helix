package sim_test

import (
	"context"
	"errors"
	"math"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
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
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	list := make([]helix.AnyPlugin, 0, 10)
	for i := range 10 {
		list = append(list, &botPlugin{name: "Bot" + strconv.Itoa(i)})
	}
	w, err := sim.Start(ctx, sim.Config{Plugins: list}, 0)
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
	bots, err := w.JoinBots(ctx, 1, player.GameModeSurvival)
	if err != nil {
		t.Fatal(err)
	}
	bots.Drive(w, sim.Walker)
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
	bots.Close()
	eventually(t, "the player's task to end", task.Over)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(testwait.Limit); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}

// passTicks waits until n ticks of the world have gone by.
func passTicks(t *testing.T, w *sim.World, n int64) {
	t.Helper()
	clock := w.Dim.Scheduler()
	end := clock.CurrentTick() + n
	eventually(t, "the ticks to go by", func() bool { return clock.CurrentTick() >= end })
}

// movePlugin refuses moves while told to.
type movePlugin struct {
	helix.Plugin
	refuse, far atomic.Bool
	moves       atomic.Int64
}

func (*movePlugin) Info() helix.Info {
	return helix.Info{Name: "Mover", Description: "Decides where players go."}
}

func (p *movePlugin) Setup(s *helix.Setup) error {
	return player.OnMove(s.Player, func(e *player.MoveEvent) {
		p.moves.Add(1)
		if p.refuse.Load() && e.Moved() {
			e.Cancel()
		}
		if p.far.Swap(false) {
			e.To = e.From.Add(mgl32.Vec3{0, 5, 0})
		}
	}, player.Normal)
}

// A plugin hears of a player's moves, and can refuse them or send the player elsewhere.
func TestMoveEvent(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	p := &movePlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{p}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	bots, err := w.JoinBots(ctx, 1, player.GameModeSurvival)
	if err != nil {
		t.Fatal(err)
	}
	defer bots.Close()
	pl := w.Server.Players()[0]
	bots.Drive(w, sim.Walker)
	at := func() mgl32.Vec3 { return pl.State().Position }
	start := at()
	eventually(t, "a move", func() bool { return p.moves.Load() > 0 && at() != start })
	p.refuse.Store(true)
	time.Sleep(500 * time.Millisecond)
	held, heard := at(), p.moves.Load()
	// Bots do not answer teleports, so their moves come through again only after a while.
	eventually(t, "a refused move", func() bool { return p.moves.Load() > heard })
	if got := at(); got != held {
		t.Errorf("the player went from %v to %v though its moves are refused", held, got)
	}
	p.far.Store(true)
	p.refuse.Store(false)
	eventually(t, "the player to be moved up", func() bool { return at()[1] > held[1]+4 })
}

// statePlugin hears of players' movement states.
type statePlugin struct {
	helix.Plugin
	refuse                          atomic.Bool
	sneaks, jumps, flies, teleports atomic.Int64
}

func (*statePlugin) Info() helix.Info {
	return helix.Info{Name: "States", Description: "Decides how players move."}
}

func (p *statePlugin) Setup(s *helix.Setup) error {
	return errors.Join(
		player.OnMoveFlag(s.Player, func(e *player.MoveFlagEvent) {
			if e.Flag == player.MoveSneaking && e.Start {
				p.sneaks.Add(1)
				if p.refuse.Load() {
					e.Cancel()
				}
			}
		}, player.Normal),
		player.OnJump(s.Player, func(*player.JumpEvent) { p.jumps.Add(1) }, player.Normal),
		player.OnFly(s.Player, func(e *player.FlyEvent) {
			p.flies.Add(1)
			if p.refuse.Load() {
				e.Cancel()
			}
		}, player.Normal),
		player.OnTeleport(s.Player, func(e *player.TeleportEvent) {
			p.teleports.Add(1)
			if p.refuse.Load() {
				e.Cancel()
			}
			e.To[1]++
		}, player.Normal),
	)
}

// A plugin hears of a player sneaking, jumping, flying and being teleported, and can refuse
// all but the jump.
func TestMovementStateEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	p := &statePlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{p}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	bots, err := w.JoinBots(ctx, 1, player.GameModeCreative)
	if err != nil {
		t.Fatal(err)
	}
	defer bots.Close()
	pl := w.Server.Players()[0]
	p.refuse.Store(true)
	// The bot starts everything on one tick and stops it on the next.
	bots.Drive(w, func(_ *sim.World, b *sim.Bot, _, tick int) []protocol.PlayerBlockAction {
		b.NextInput.InputData = protocol.NewInputFlags(packet.InputFlagCount)
		if tick%2 == 0 {
			b.NextInput.InputData.Set(packet.InputFlagStartSneaking)
			b.NextInput.InputData.Set(packet.InputFlagStartJumping)
			b.NextInput.InputData.Set(packet.InputFlagStartFlying)
		} else if !p.refuse.Load() {
			b.NextInput.InputData.Set(packet.InputFlagStopSneaking)
		}
		return nil
	})
	on := func(read func(pl *player.Player) bool) bool {
		got := make(chan bool, 1)
		pl.Run(func(pl *player.Player) { got <- read(pl) })
		return <-got
	}
	flies := (*player.Player).Flying
	eventually(t, "the events", func() bool { return p.sneaks.Load() > 2 && p.jumps.Load() > 2 && p.flies.Load() > 2 })
	if on(func(pl *player.Player) bool { return pl.Moving(player.MoveSneaking) || flies(pl) }) {
		t.Error("the player sneaks or flies though it was refused")
	}
	to := mgl32.Vec3{8, 100, 8}
	if on(func(pl *player.Player) bool { return pl.Teleport(nil, to, world.Rotation{}) }) {
		t.Error("teleported though it was refused")
	}
	p.refuse.Store(false)
	eventually(t, "the player to fly", func() bool { return on(flies) })
	// Sneaking lowers the eyes to 1.27 above the feet; the position stays where it was.
	eyesOK := func(pl *player.Player) bool {
		want := float32(player.StandEyeHeight)
		if pl.Moving(player.MoveSneaking) {
			want -= 0.35
		}
		above := pl.EyePosition()[1] - pl.Position()[1]
		return math.Abs(float64(pl.EyeHeight()-want)) < 1e-5 && math.Abs(float64(above-want)) < 1e-4
	}
	eventually(t, "the lowered eyes", func() bool {
		return on(func(pl *player.Player) bool { return pl.Moving(player.MoveSneaking) && eyesOK(pl) })
	})
	eventually(t, "the standing eyes", func() bool {
		return on(func(pl *player.Player) bool { return !pl.Moving(player.MoveSneaking) && eyesOK(pl) })
	})
	high := func(pl *player.Player) bool { return pl.Teleport(nil, to, world.Rotation{}) }
	if !on(high) || p.teleports.Load() != 2 {
		t.Errorf("not teleported, after %d events", p.teleports.Load())
	}
	eventually(t, "the changed teleport", func() bool { return pl.State().Position[1] > to[1]+0.5 })
}

// A player's /time changes the time, for an operator only.
func TestTimeCommand(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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
	bots, err := w.JoinBots(ctx, 1, player.GameModeSurvival)
	if err != nil {
		t.Fatal(err)
	}
	defer bots.Close()
	run := func(line string) {
		t.Helper()
		// A player earns a command every 4 ticks.
		time.Sleep(500 * time.Millisecond)
		if err := bots.List[0].Send(&packet.CommandRequest{CommandLine: line}); err != nil {
			t.Fatal(err)
		}
	}
	near := func(tick int32) func() bool {
		return func() bool { d := w.Server.Clock().Time()%24000 - tick; return d >= 0 && d < 400 }
	}
	w.Server.SetTime(0)
	run("/time set 9000")
	time.Sleep(500 * time.Millisecond)
	if near(9000)() {
		t.Error("a player that is no operator changed the time")
	}
	pl := w.Server.Players()[0]
	done := make(chan struct{})
	pl.Run(func(pl *player.Player) { pl.SetPermission(player.PermissionOperator); close(done) })
	<-done
	for _, c := range []struct {
		line string
		time int32
	}{{"/time set 9000", 9000}, {"/time add 1000", 10000}, {"/time set midnight", 18000}, {"/time set noon", 6000}} {
		run(c.line)
		eventually(t, c.line, near(c.time))
	}
}
