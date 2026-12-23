package sim_test

import (
	"context"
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
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/world/nbtkey"
)

// signPlugin shouts what players write on signs and refuses "nope".
type signPlugin struct {
	helix.Plugin
	edits atomic.Int64
}

func (*signPlugin) Info() helix.Info {
	return helix.Info{Name: "Signs", Description: "Shouts sign text."}
}

func (sp *signPlugin) Setup(s *helix.Setup) error {
	return player.OnSignEdit(s.Player, func(e *player.SignEditEvent) {
		sp.edits.Add(1)
		if e.Front.Text == "nope" {
			e.Cancel()
			return
		}
		e.Front.Text = strings.ToUpper(e.Front.Text)
	}, player.Normal)
}

// actorData is the newest actor data the bot was sent about the entity id with key, and
// whether there was any.
func actorData(b *sim.Bot, id uint64, key uint32) (any, bool) {
	got := b.Received(packet.IDSetActorData)
	for i := len(got) - 1; i >= 0; i-- {
		if d, ok := got[i].(*packet.SetActorData); ok && d.EntityRuntimeID == id {
			if v, has := d.EntityMetadata[key]; has {
				return v, true
			}
		}
	}
	return nil, false
}

// addedPlayer is the AddPlayer the bot was sent about name, nil for none.
func addedPlayer(b *sim.Bot, name string) *packet.AddPlayer {
	for _, pk := range b.Received(packet.IDAddPlayer) {
		if a, ok := pk.(*packet.AddPlayer); ok && a.Username == name {
			return a
		}
	}
	return nil
}

// A plugin shows a name and a score line over a player's head, a block only one player sees,
// hides parts of the HUD, shakes the camera, runs commands as a player, opens a sign's
// editor and changes or refuses what is written, and stops a player picking up items.
func TestPlayerLooks(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sp := &signPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{sp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	join := func(name string, record ...uint32) *sim.Bot {
		t.Helper()
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, record...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha := join("alpha", packet.IDSetActorData, packet.IDUpdateBlock, packet.IDSetHud, packet.IDCameraShake, packet.IDOpenSign, packet.IDTakeItemActor)
	bravo := join("bravo", packet.IDSetActorData, packet.IDAddPlayer)
	on := func(b *sim.Bot, fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, b, fn) }
	eventually(t, "bravo to see alpha", func() bool { return addedPlayer(bravo, "alpha") != nil })

	// Name and score tags, to those who see the player and itself, and to one who joins later.
	on(alpha, func(p *player.Player) {
		if p.NameTag() != "alpha" || p.ScoreTag() != "" {
			t.Errorf("tags %q %q before any were set", p.NameTag(), p.ScoreTag())
		}
		p.SetNameTag("§aAlpha the Great")
		p.SetScoreTag("12 kills")
		if p.NameTag() != "§aAlpha the Great" || p.ScoreTag() != "12 kills" || p.Name() != "alpha" {
			t.Errorf("tags %q %q, name %q", p.NameTag(), p.ScoreTag(), p.Name())
		}
	})
	for _, b := range []*sim.Bot{alpha, bravo} {
		eventually(t, b.Name+" told the tags", func() bool {
			name, _ := actorData(b, alpha.RuntimeID, protocol.EntityDataKeyName)
			score, _ := actorData(b, alpha.RuntimeID, protocol.EntityDataKeyScore)
			return name == "§aAlpha the Great" && score == "12 kills"
		})
	}
	charlie := join("charlie", packet.IDAddPlayer)
	eventually(t, "charlie to see alpha", func() bool { return addedPlayer(charlie, "alpha") != nil })
	if a := addedPlayer(charlie, "alpha"); a.EntityMetadata[protocol.EntityDataKeyName] != "§aAlpha the Great" || a.EntityMetadata[protocol.EntityDataKeyScore] != "12 kills" || a.Username != "alpha" {
		t.Errorf("charlie shown alpha as %q, %q (%s)", a.EntityMetadata[protocol.EntityDataKeyName], a.EntityMetadata[protocol.EntityDataKeyScore], a.Username)
	}
	if a := addedPlayer(charlie, "bravo"); a == nil {
		t.Error("charlie does not see bravo")
	} else if _, has := a.EntityMetadata[protocol.EntityDataKeyScore]; has {
		t.Error("bravo, with no score tag, shown with one")
	}
	on(alpha, func(p *player.Player) { p.SetNameTag("") })
	eventually(t, "the name back", func() bool {
		name, _ := actorData(bravo, alpha.RuntimeID, protocol.EntityDataKeyName)
		return name == "alpha"
	})

	// A block alpha alone sees, then the real one again.
	at := world.BlockAt(alpha.Feet()).Add(cube.Pos{3, 1, 0})
	blocks := w.Server.Registry().Blocks
	gold, _ := blocks.Block(blockname.GoldBlock)
	var real uint32
	on(alpha, func(p *player.Player) {
		real, _ = p.Entity().Region().Block(at, 0)
		p.SendBlock(at, gold)
	})
	shown := func(want uint32) func() bool {
		return func() bool {
			u, ok := last(alpha, packet.IDUpdateBlock).(*packet.UpdateBlock)
			return ok && u.Position == protocol.BlockPos{int32(at[0]), int32(at[1]), int32(at[2])} && u.NewBlockRuntimeID == blocks.Hash(want) && u.Layer == 0
		}
	}
	eventually(t, "the gold block shown", shown(gold))
	on(alpha, func(p *player.Player) {
		if b, _ := p.Entity().Region().Block(at, 0); b != real {
			t.Error("SendBlock changed the world")
		}
		if !p.ResetBlock(at) {
			t.Error("ResetBlock refused")
		}
	})
	eventually(t, "the real block shown again", func() bool {
		ups := alpha.Received(packet.IDUpdateBlock)
		for _, pk := range ups {
			if u := pk.(*packet.UpdateBlock); u.Layer == 0 && u.NewBlockRuntimeID == blocks.Hash(real) && u.Position == (protocol.BlockPos{int32(at[0]), int32(at[1]), int32(at[2])}) {
				return true
			}
		}
		return false
	})

	// The HUD and the camera.
	on(alpha, func(p *player.Player) {
		p.HideHUD(player.HUDHunger, player.HUDHealth)
		p.ShowHUD()
		p.ShowHUD(player.HUDHealth)
		p.ShakeCamera(10, 2, true)
		p.ShakeCamera(-1, -1, false)
		p.StopCameraShake()
	})
	eventually(t, "the HUD and shakes", func() bool {
		return len(alpha.Received(packet.IDSetHud)) == 2 && len(alpha.Received(packet.IDCameraShake)) == 3
	})
	huds := alpha.Received(packet.IDSetHud)
	if h := huds[0].(*packet.SetHud); h.Visibility != packet.HudVisibilityHide || len(h.Elements) != 2 || h.Elements[0] != packet.HudElementHunger || h.Elements[1] != packet.HudElementHealth {
		t.Errorf("hidden %+v", h)
	}
	if h := huds[1].(*packet.SetHud); h.Visibility != packet.HudVisibilityReset || len(h.Elements) != 1 || h.Elements[0] != packet.HudElementHealth {
		t.Errorf("shown %+v", h)
	}
	shakes := alpha.Received(packet.IDCameraShake)
	if s := shakes[0].(*packet.CameraShake); s.Intensity != 4 || s.Duration != 2 || s.Type != packet.CameraShakeTypeRotational || s.Action != packet.CameraShakeActionAdd {
		t.Errorf("shake %+v: intensity past 4 is 4", s)
	}
	if s := shakes[1].(*packet.CameraShake); s.Intensity != 0 || s.Duration != 0 || s.Type != packet.CameraShakeTypePositional {
		t.Errorf("shake %+v: nothing below 0", s)
	}
	if s := shakes[2].(*packet.CameraShake); s.Action != packet.CameraShakeActionStop {
		t.Errorf("stop %+v", s)
	}

	// Commands run as the player, answered in chat.
	on(alpha, func(p *player.Player) {
		p.SetPermission(player.PermissionOperator)
		if out := p.ExecuteCommand("gamemode a"); out.Failed() || p.GameMode() != player.GameModeAdventure {
			t.Errorf("gamemode a: %+v, mode %d", out.Messages(), p.GameMode())
		}
		if out := p.ExecuteCommand("/nosuch thing"); !out.Failed() {
			t.Errorf("an unknown command: %+v", out.Messages())
		}
	})
	eventually(t, "the commands' lines", func() bool {
		return len(textsOf(alpha, "commands.gamemode.success.self")) == 1 && len(textsOf(alpha, "§c%commands.generic.syntax")) == 1
	})
	if tx := textsOf(alpha, "§c%commands.generic.syntax")[0]; len(tx.Parameters) != 3 || tx.Parameters[1] != "nosuch" || tx.TextType != packet.TextTypeTranslation {
		t.Errorf("unknown command told as %+v", tx)
	}

	// A sign's editor, opened by the plugin; an edit shouted, then one refused.
	sign := world.BlockAt(alpha.Feet()).Add(cube.Pos{1, 0, 2})
	signBlock, ok := blocks.Block(blockname.StandingSign)
	if !ok {
		t.Fatal("no sign")
	}
	on(alpha, func(p *player.Player) {
		p.Entity().Region().SetBlock(sign, 0, signBlock)
		if p.OpenSign(sign.Add(cube.Pos{0, 5, 0}), true) {
			t.Error("a sign's editor opened on air")
		}
		if !p.OpenSign(sign, true) {
			t.Error("the sign's editor did not open")
		}
	})
	eventually(t, "the editor opened", func() bool {
		o, ok := last(alpha, packet.IDOpenSign).(*packet.OpenSign)
		return ok && o.FrontSide && o.Position == protocol.BlockPos{int32(sign[0]), int32(sign[1]), int32(sign[2])}
	})
	on(bravo, func(p *player.Player) {
		if p.OpenSign(sign, false) {
			t.Error("bravo opened a sign alpha edits")
		}
	})
	write := func(text string) {
		t.Helper()
		before := sp.edits.Load()
		if err := alpha.Send(&packet.BlockActorData{Position: protocol.BlockPos{int32(sign[0]), int32(sign[1]), int32(sign[2])}, NBTData: map[string]any{
			nbtkey.FrontText: map[string]any{"Text": text}, nbtkey.BackText: map[string]any{"Text": ""},
		}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the edit's event", func() bool { return sp.edits.Load() > before })
	}
	text := func() (front string) {
		on(alpha, func(p *player.Player) {
			s, _ := player.SignAt(p.Entity().Region(), sign)
			front = s.Front.Text
		})
		return front
	}
	write("hello")
	if got := text(); got != "HELLO" {
		t.Errorf("sign says %q, want the plugin's HELLO", got)
	}
	on(alpha, func(p *player.Player) { p.OpenSign(sign, true) })
	write("nope")
	if got := text(); got != "HELLO" {
		t.Errorf("sign says %q after a refused edit", got)
	}

	// Picking up turned off and on; the others, standing at the same spawn, pick up nothing.
	for _, b := range []*sim.Bot{bravo, charlie} {
		on(b, func(p *player.Player) { p.SetCanPickUp(false) })
	}
	var feet mgl32.Vec3
	on(alpha, func(p *player.Player) {
		if !p.CanPickUp() {
			t.Error("a player that joined does not pick up")
		}
		p.SetCanPickUp(false)
		feet = p.Position()
		p.Host().SpawnItem(p.Dimension(), player.ItemStack{Name: itemname.Stick, Count: 1}, feet.Add(mgl32.Vec3{0, 0.2, 0}), mgl32.Vec3{})
	})
	time.Sleep(time.Second)
	if n := len(alpha.Received(packet.IDTakeItemActor)); n != 0 {
		t.Errorf("%d items picked up with pickups off", n)
	}
	on(alpha, func(p *player.Player) { p.SetCanPickUp(true) })
	eventually(t, "the stick picked up", func() bool { return len(alpha.Received(packet.IDTakeItemActor)) == 1 })
	if tk, _ := last(alpha, packet.IDTakeItemActor).(*packet.TakeItemActor); tk.TakerEntityRuntimeID != alpha.RuntimeID {
		t.Errorf("the stick taken by %d, not alpha", tk.TakerEntityRuntimeID)
	}
}
