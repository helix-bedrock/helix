package sim_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// onPlayer runs fn with the bot's player on the player's own region, in whichever dimension it
// is, at its next tick, and waits for it.
func onPlayer(ctx context.Context, t *testing.T, w *sim.World, b *sim.Bot, fn func(p *player.Player)) {
	t.Helper()
	p, ok := w.Host.FindName(b.Name)
	if !ok {
		t.Fatalf("%s is not online", b.Name)
	}
	ran := make(chan struct{})
	if !p.Run(func(p *player.Player) {
		defer close(ran)
		fn(p)
	}) {
		t.Fatalf("%s has too many calls queued", b.Name)
	}
	select {
	case <-ran:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

// last is the newest packet with id the bot recorded, nil for none.
func last(b *sim.Bot, id uint32) packet.Packet {
	got := b.Received(id)
	if len(got) == 0 {
		return nil
	}
	return got[len(got)-1]
}

// attributeSent reports whether the bot's last UpdateAttributes about itself sets name to
// value with the maximum top (top 0: any maximum).
func attributeSent(b *sim.Bot, name string, value, top float32) bool {
	for _, pk := range b.Received(packet.IDUpdateAttributes) {
		u, ok := pk.(*packet.UpdateAttributes)
		if !ok || u.EntityRuntimeID != b.RuntimeID {
			continue
		}
		for _, a := range u.Attributes {
			if a.Name == name && a.Value == value && (top == 0 || a.Max == top) {
				return true
			}
		}
	}
	return false
}

// baseLayer is the base ability layer of the bot's last UpdateAbilities.
func baseLayer(b *sim.Bot) (protocol.AbilityLayer, bool) {
	u, ok := last(b, packet.IDUpdateAbilities).(*packet.UpdateAbilities)
	if !ok {
		return protocol.AbilityLayer{}, false
	}
	for _, l := range u.AbilityData.Layers {
		if l.Type == protocol.AbilityLayerTypeBase {
			return l, true
		}
	}
	return protocol.AbilityLayer{}, false
}

// What a plugin reads about a player matches the client, and every change reaches it: the
// look, flight, speeds, health, absorption, experience, a transfer and a kick.
func TestPlayerData(t *testing.T) {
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
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDMovePlayer, packet.IDUpdateAbilities,
		packet.IDUpdateAttributes, packet.IDTransfer, packet.IDDisconnect)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player online", func() bool { _, ok := w.Host.FindName("alpha"); return ok })

	// What the client said at login, read from anywhere.
	p, _ := w.Host.FindName("alpha")
	if p.Locale() != "en_US" || p.DeviceOS() != 7 || p.ClientVersion() != protocol.CurrentVersion || p.Protocol() == 0 || p.Address() == nil {
		t.Errorf("session data: locale %q os %v version %q protocol %d address %v", p.Locale(), p.DeviceOS(), p.ClientVersion(), p.Protocol(), p.Address())
	}
	if p.Ping() < 0 {
		t.Errorf("ping %v", p.Ping())
	}

	// Where the player is, on its region and from anywhere.
	feet := b.Feet()
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		loc := p.Location()
		if loc.Position.Sub(feet).Len() > 1e-3 || loc.Dimension == nil || loc.Dimension != p.Dimension() {
			t.Errorf("Location %+v, want feet %v in %p", loc, feet, p.Dimension())
		}
		if got := p.EyePosition().Sub(p.Position()); got.Sub(mgl32.Vec3{0, player.StandEyeHeight, 0}).Len() > 1e-4 {
			t.Errorf("eyes %v above the feet", got)
		}
		if p.BlockPos() != world.BlockAt(feet) || p.EyeLocation().Position != p.EyePosition() {
			t.Errorf("BlockPos %v, eye location %v", p.BlockPos(), p.EyeLocation())
		}
		if st := p.State().Location(); st.Dimension != loc.Dimension || st.Position.Sub(loc.Position).Len() > 1e-3 {
			t.Errorf("State().Location() %+v, Location %+v", st, loc)
		}
		p.SetGameMode(player.GameModeDefault)
		if world := p.GameMode(); world != player.GameModeCreative {
			t.Errorf("game mode %d, want the world's creative", world)
		}
		p.SetGameMode(player.GameModeSurvival)
		if p.GameMode() != player.GameModeSurvival {
			t.Errorf("game mode %d, want survival", p.GameMode())
		}
		if p.Sneaking() || p.Sprinting() || p.Swimming() || p.Crawling() || p.InWater() || p.Climbing() {
			t.Error("a still player reads as moving")
		}
	})

	// Turning keeps the fall distance and tells the client; LookAt faces a point.
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		p.SetFallDistance(3)
		if !p.SetRotation(world.Rotation{Yaw: 90, Pitch: 10, HeadYaw: 90}) {
			t.Error("SetRotation refused")
		}
		if r := p.Rotation(); r.Yaw != 90 || r.Pitch != 10 || p.Facing().String() != "west" {
			t.Errorf("rotation %+v facing %v", r, p.Facing())
		}
		if p.FallDistance() != 3 {
			t.Errorf("fall distance %v after turning, want 3", p.FallDistance())
		}
	})
	eventually(t, "the turn sent", func() bool {
		mv, ok := last(b, packet.IDMovePlayer).(*packet.MovePlayer)
		return ok && mv.EntityRuntimeID == b.RuntimeID && mv.Yaw == 90 && mv.Pitch == 10
	})
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		eyes := p.EyePosition()
		if !p.LookAt(eyes.Add(mgl32.Vec3{3, -3, 0})) {
			t.Error("LookAt refused")
		}
		if r := p.Rotation(); math.Abs(float64(r.Yaw+90)) > 1e-3 || math.Abs(float64(r.Pitch-45)) > 1e-3 {
			t.Errorf("looking east and down: %+v, want yaw -90 pitch 45", r)
		}
		if d := p.Direction(); d.Sub(mgl32.Vec3{1, -1, 0}.Normalize()).Len() > 1e-3 {
			t.Errorf("direction %v", d)
		}
	})

	// Flight: refused until allowed, then on, then off with the permission.
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		if p.AllowFlight() || p.SetFlying(true) || p.Flying() {
			t.Error("a survival player flies")
		}
		p.SetAllowFlight(true)
		if !p.SetFlying(true) || !p.Flying() {
			t.Error("an allowed player does not fly")
		}
		p.SetFlySpeed(0.2)
	})
	eventually(t, "flight sent", func() bool {
		l, ok := baseLayer(b)
		return ok && l.Values&protocol.AbilityMayFly != 0 && l.Values&protocol.AbilityFlying != 0 && l.FlySpeed == 0.2
	})
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		if p.FlySpeed() != 0.2 {
			t.Errorf("fly speed %v", p.FlySpeed())
		}
		p.SetAllowFlight(false)
		if p.AllowFlight() || p.Flying() {
			t.Error("still flying without the permission")
		}
	})
	eventually(t, "flight taken away", func() bool {
		l, ok := baseLayer(b)
		return ok && l.Values&protocol.AbilityMayFly == 0 && l.Values&protocol.AbilityFlying == 0
	})

	// Numbers: movement speed, maximum health, absorption, experience.
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		p.SetMovementSpeed(0.25)
		p.SetMaxHealth(30)
		p.SetAbsorption(4)
		p.SetTotalExperience(100)
		if p.MovementSpeed() != 0.25 || p.MaxHealth() != 30 || p.Absorption() != 4 {
			t.Errorf("speed %v max health %v absorption %v", p.MovementSpeed(), p.MaxHealth(), p.Absorption())
		}
		if p.TotalExperience() != 100 || p.Level() != 7 {
			t.Errorf("total experience %d level %d, want 100 and 7", p.TotalExperience(), p.Level())
		}
	})
	eventually(t, "speed, health and absorption sent", func() bool {
		return attributeSent(b, "minecraft:movement", 0.25, 0) && attributeSent(b, "minecraft:health", 20, 30) &&
			attributeSent(b, "minecraft:absorption", 4, 0) && attributeSent(b, "minecraft:player.level", 7, 0)
	})
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		p.SetMaxHealth(10)
		if p.Health() != 10 || p.MaxHealth() != 10 {
			t.Errorf("health %v of %v after lowering the maximum to 10", p.Health(), p.MaxHealth())
		}
	})

	// A transfer goes to the client; a kick shows its message and the player leaves.
	if !p.Transfer("play.example.org", 19133) {
		t.Error("Transfer failed")
	}
	eventually(t, "the transfer", func() bool {
		tr, ok := last(b, packet.IDTransfer).(*packet.Transfer)
		return ok && tr.Address == "play.example.org" && tr.Port == 19133
	})
	p.Kick("Come back later")
	eventually(t, "the kick", func() bool {
		d, ok := last(b, packet.IDDisconnect).(*packet.Disconnect)
		return ok && d.Message == "Come back later" && d.Reason == packet.DisconnectReasonKicked
	})
	eventually(t, "the player gone", func() bool { _, ok := w.Host.FindName("alpha"); return !ok })
}
