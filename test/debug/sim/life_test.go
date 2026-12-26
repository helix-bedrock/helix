package sim_test

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// lifePlugin decides players' deaths, respawns and game modes as the test tells it.
type lifePlugin struct {
	helix.Plugin
	// message is the death message to give, "" for none; nil leaves BDS's.
	message atomic.Pointer[string]
	keep    atomic.Bool
	// respawn is where players come back; nil leaves vanilla's place.
	respawn atomic.Pointer[world.Location]

	deaths, modes atomic.Int64
	cause         atomic.Int32
}

func (*lifePlugin) Info() helix.Info {
	return helix.Info{Name: "Life", Description: "Decides deaths, respawns and game modes."}
}

func (l *lifePlugin) Setup(s *helix.Setup) error {
	err := player.OnDeath(s.Player, func(e *player.DeathEvent) {
		l.deaths.Add(1)
		l.cause.Store(int32(e.Source.Cause))
		if m := l.message.Load(); m != nil {
			e.Message, e.Params = *m, []string{"custom", e.Player.Name()}
		}
		e.KeepInventory = l.keep.Load()
	}, player.Normal)
	if err == nil {
		err = player.OnRespawn(s.Player, func(e *player.RespawnEvent) {
			if at := l.respawn.Load(); at != nil {
				e.Location = *at
			}
		}, player.Normal)
	}
	if err == nil {
		err = player.OnGameMode(s.Player, func(e *player.GameModeEvent) {
			l.modes.Add(1)
			switch e.Mode {
			case player.GameModeCreative:
				e.Cancel()
			case player.GameModeAdventure:
				e.Mode = player.GameModeSpectator
			}
		}, player.Normal)
	}
	return err
}

// deathInfos are the death screens the bot was sent.
func deathInfos(b *sim.Bot) []*packet.DeathInfo {
	var out []*packet.DeathInfo
	for _, pk := range b.Received(packet.IDDeathInfo) {
		if d, ok := pk.(*packet.DeathInfo); ok {
			out = append(out, d)
		}
	}
	return out
}

// textsOf are the translated texts the bot was sent with the key.
func textsOf(b *sim.Bot, key string) []packet.Text {
	var out []packet.Text
	for _, tx := range b.Texts() {
		if tx.Message == key || tx.TextType == packet.TextTypeObject && strings.Contains(tx.Message, `"translate":"`+key+`"`) {
			out = append(out, tx)
		}
	}
	return out
}

// readyAt are the places the bot was told it can respawn at, eye positions.
func readyAt(b *sim.Bot) []mgl32.Vec3 { return respawnsAt(b, packet.RespawnStateReadyToSpawn) }

// respawnsAt are the places of the Respawn packets with a state the bot got.
func respawnsAt(b *sim.Bot, state byte) []mgl32.Vec3 {
	var out []mgl32.Vec3
	for _, pk := range b.Received(packet.IDRespawn) {
		if r, ok := pk.(*packet.Respawn); ok && r.State == state {
			out = append(out, r.Position)
		}
	}
	return out
}

// answered reports whether the bot was answered key with params, success or not, in its
// command's output.
func answered(b *sim.Bot, success bool, key string, params ...string) bool {
	for _, pk := range b.Received(packet.IDCommandOutput) {
		o, ok := pk.(*packet.CommandOutput)
		if !ok {
			continue
		}
		for _, m := range o.OutputMessages {
			if m.Success == success && m.Message == key && slices.Equal(m.Parameters, params) {
				return true
			}
		}
	}
	return false
}

// A plugin changes a death's message and keeps the dead player's items, or shows no message
// and lets them drop; brings a respawning player back where it chooses, facing its way; and
// refuses or changes game modes, which /gamemode answers as BDS does for what was given.
func TestLifeEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	lp := &lifePlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{lp}}, 0)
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
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, packet.IDDeathInfo, packet.IDRespawn, packet.IDMovePlayer,
			packet.IDCommandOutput, packet.IDUpdatePlayerGameType)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha, bravo := join("alpha"), join("bravo")
	// The world is creative, where nothing hurts.
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		if !p.SetGameMode(player.GameModeSurvival) {
			t.Error("survival refused")
		}
	})
	die := func() {
		t.Helper()
		onPlayer(ctx, t, w, alpha, func(p *player.Player) {
			p.TakeDamage(1000, player.DamageSource{Cause: player.DamageFall, IgnoreHurtTime: true})
			if !p.Dead() {
				t.Error("alpha lived through 1000 damage")
			}
		})
	}
	respawn := func(n int) {
		t.Helper()
		if err := alpha.Send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: alpha.RuntimeID}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the respawn place", func() bool { return len(readyAt(alpha)) == n })
		if err := alpha.Send(&packet.PlayerAction{ActionType: protocol.PlayerActionRespawn, EntityRuntimeID: alpha.RuntimeID}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "alpha alive", func() bool {
			alive := false
			onPlayer(ctx, t, w, alpha, func(p *player.Player) { alive = !p.Dead() })
			return alive
		})
	}
	emeralds := func() int {
		n := 0
		onPlayer(ctx, t, w, alpha, func(p *player.Player) { n = int(p.Inventory().Item(0).Count) })
		return n
	}

	// A death with the plugin's message, the items kept.
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		it, ok := p.Host().NewItem("emerald", 5, 0)
		if !ok {
			t.Fatal("no emerald")
		}
		p.Inventory().SetItem(0, it)
	})
	custom := "helix.test.death"
	lp.message.Store(&custom)
	lp.keep.Store(true)
	die()
	eventually(t, "alpha's death screen", func() bool { return len(deathInfos(alpha)) == 1 })
	if d := deathInfos(alpha)[0]; d.Cause != custom || !slices.Equal(d.Messages, []string{"custom", "alpha"}) {
		t.Errorf("death screen %q %q, want the plugin's", d.Cause, d.Messages)
	}
	for _, b := range []*sim.Bot{alpha, bravo} {
		eventually(t, b.Name+" told of the death", func() bool { return len(textsOf(b, custom)) == 1 })
	}
	if n, cause := lp.deaths.Load(), lp.cause.Load(); n != 1 || player.DamageCause(cause) != player.DamageFall {
		t.Errorf("%d deaths, cause %d: want 1 by a fall", n, cause)
	}
	if n := emeralds(); n != 5 {
		t.Errorf("alpha kept %d emeralds, want 5", n)
	}

	// Back where the plugin chose, facing its way: the client is shown it at once.
	var at world.Location
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		// Off the middle of a block, where vanilla's random place, always in the middle, never is.
		at = world.Location{Dimension: p.Dimension(), Position: p.State().Position.Add(mgl32.Vec3{3.25, 0, 4.25}), Rotation: world.Rotation{Yaw: 90, HeadYaw: 90}}
	})
	lp.respawn.Store(&at)
	respawn(1)
	if got, want := readyAt(alpha)[0], at.Position.Add(mgl32.Vec3{0, player.StandEyeHeight, 0}); got.Sub(want).Len() > 1e-3 {
		t.Errorf("alpha told it respawns at %v, want %v", got, want)
	}
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		if s := p.State(); s.Position.Sub(at.Position).Len() > 1e-3 || s.Rotation.Yaw != 90 {
			t.Errorf("alpha came back at %v facing %v, want %v facing 90", s.Position, s.Rotation.Yaw, at.Position)
		}
	})
	eventually(t, "alpha turned the plugin's way", func() bool {
		for _, pk := range alpha.Received(packet.IDMovePlayer) {
			if mv, ok := pk.(*packet.MovePlayer); ok && mv.EntityRuntimeID == alpha.RuntimeID && mv.Yaw == 90 {
				return true
			}
		}
		return false
	})

	// No message: no death screen line nor text, and the items drop. Vanilla's place.
	none := ""
	lp.message.Store(&none)
	lp.keep.Store(false)
	lp.respawn.Store(nil)
	die()
	eventually(t, "the second death", func() bool { return lp.deaths.Load() == 2 })
	if n := emeralds(); n != 0 {
		t.Errorf("alpha kept %d emeralds with KeepInventory off", n)
	}
	respawn(2)
	if got := readyAt(alpha)[1]; got.Sub(at.Position.Add(mgl32.Vec3{0, player.StandEyeHeight, 0})).Len() < 1e-3 {
		t.Error("alpha came back at the plugin's place with none set")
	}
	time.Sleep(300 * time.Millisecond)
	if n, m := len(deathInfos(alpha)), len(textsOf(bravo, custom)); n != 1 || m != 1 {
		t.Errorf("a death with no message gave %d death screens and %d texts", n-1, m-1)
	}

	// Game modes: a plugin's change is refused...
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		p.SetPermission(player.PermissionOperator)
		if p.SetGameMode(player.GameModeCreative) || p.GameMode() != player.GameModeSurvival {
			t.Errorf("creative not refused: game mode %d", p.GameMode())
		}
	})
	updates := len(alpha.Received(packet.IDUpdatePlayerGameType))
	command := func(line string) {
		t.Helper()
		time.Sleep(300 * time.Millisecond) // a player earns a command every 4 ticks
		if err := alpha.Send(&packet.CommandRequest{CommandLine: line}); err != nil {
			t.Fatal(err)
		}
	}
	// ... and /gamemode's, which then answers nothing; another mode given is named.
	command("/gamemode c")
	command("/gamemode a")
	spectator := "%createWorldScreen.gameMode.spectator"
	eventually(t, "the answer of /gamemode a", func() bool { return answered(alpha, true, "commands.gamemode.success.self", spectator) })
	if n := len(alpha.Received(packet.IDCommandOutput)); n != 1 {
		t.Errorf("%d answers to /gamemode c and a, want only a's", n)
	}
	eventually(t, "alpha told of its game mode", func() bool {
		texts := textsOf(alpha, "gameMode.changed")
		return len(texts) == 1 && strings.Contains(texts[0].Message, spectator)
	})
	if got := alpha.Received(packet.IDUpdatePlayerGameType); len(got) != updates+1 {
		t.Errorf("alpha sent %d game type updates, want 1", len(got)-updates)
	} else if u, ok := got[updates].(*packet.UpdatePlayerGameType); !ok || u.GameType != player.GameModeSpectator {
		t.Errorf("alpha's game type update %+v, want spectator", got[updates])
	}
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		if p.GameMode() != player.GameModeSpectator {
			t.Errorf("alpha's game mode %d, want spectator", p.GameMode())
		}
	})

	// Another player, by number; a number for no game mode is refused.
	// Answered in the output, or told once done when bravo is on another region.
	command("/gamemode 5 bravo")
	other := []string{"%createWorldScreen.gameMode.serverDefault", "bravo"}
	eventually(t, "the answer for bravo", func() bool {
		texts := textsOf(alpha, "commands.gamemode.success.other")
		return answered(alpha, true, "commands.gamemode.success.other", other...) ||
			len(texts) == 1 && slices.Equal(texts[0].Parameters, other)
	})
	eventually(t, "bravo told of its game mode", func() bool { return len(textsOf(bravo, "gameMode.changed")) == 1 })
	command("/gamemode 6")
	eventually(t, "the refusal of 6", func() bool { return answered(alpha, false, "commands.gamemode.fail.invalid", "6") })
	// Survival, creative refused twice, adventure, bravo's default.
	if n := lp.modes.Load(); n != 5 {
		t.Errorf("%d game mode events, want 5", n)
	}
}
