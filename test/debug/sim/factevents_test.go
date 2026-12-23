package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// TestFactEvents checks what a client is told of a cow and a wither its player kills and of the
// player's own death: the facts it counts achievements from, once each.
func TestFactEvents(t *testing.T) {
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
	bot, err := sim.NewBot(ctx, w.Memory, "first", 1, &lat, packet.IDEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bot.Close() }()
	var self, cow, wither int64
	onPlayer(ctx, t, w, bot, func(p *player.Player) {
		self = p.Entity().UniqueID()
		hit := player.DamageSource{Cause: player.DamageEntityAttack, Attacker: p}
		c, ok := p.Host().SpawnMob(p.Dimension(), entityname.Cow, p.Position().Add(mgl32.Vec3{2, 0, 0}), 0)
		if !ok {
			t.Error("no cow")
			return
		}
		b, ok := p.Host().SpawnMob(p.Dimension(), entityname.Wither, p.Position().Add(mgl32.Vec3{0, 4, 10}), 0)
		if !ok {
			t.Error("no wither")
			return
		}
		cow, wither = c.Entity().UniqueID(), b.Entity().UniqueID()
		go func() {
			for ctx.Err() == nil {
				// The mobs' first ticks come first.
				time.Sleep(200 * time.Millisecond)
				p.Run(func(p *player.Player) {
					if !c.Dead() {
						c.TakeDamage(1000, hit)
					} else if !b.Dead() {
						b.TakeDamage(1000, hit)
					}
				})
			}
		}()
	})
	facts := func() (kills []*protocol.MobKilledEvent, bosses []*protocol.BossKilledEvent, deaths []*protocol.PlayerDiedEvent) {
		for _, pk := range bot.Received(packet.IDEvent) {
			e, ok := pk.(*packet.Event)
			if !ok || e.EntityRuntimeID != self || !e.UsePlayerID {
				t.Errorf("event %+v is not about the player", pk)
				continue
			}
			switch ev := e.Event.(type) {
			case *protocol.MobKilledEvent:
				kills = append(kills, ev)
			case *protocol.BossKilledEvent:
				bosses = append(bosses, ev)
			case *protocol.PlayerDiedEvent:
				deaths = append(deaths, ev)
			}
		}
		return kills, bosses, deaths
	}
	eventually(t, "the cow's and the wither's death told", func() bool {
		kills, bosses, _ := facts()
		return len(kills) > 0 && len(bosses) > 0
	})
	onPlayer(ctx, t, w, bot, func(p *player.Player) {
		// The world is creative, where nothing hurts.
		p.SetGameMode(player.GameModeSurvival)
		p.TakeDamage(1000, player.DamageSource{Cause: player.DamageFall, IgnoreHurtTime: true})
	})
	eventually(t, "the player's death told", func() bool { _, _, deaths := facts(); return len(deaths) > 0 })
	kills, bosses, deaths := facts()
	if want := (protocol.MobKilledEvent{KillerEntityUniqueID: self, VictimEntityUniqueID: cow, KillerEntityType: 1, EntityDamageCause: int32(player.DamageEntityAttack), VillagerTradeTier: -1}); len(kills) != 1 || *kills[0] != want {
		t.Errorf("kills told: %+v, want one %+v", kills, want)
	}
	if want := (protocol.BossKilledEvent{BossEntityUniqueID: wither, PlayerPartySize: 1, InteractionEntityType: 52}); len(bosses) != 1 || *bosses[0] != want {
		t.Errorf("bosses told: %+v, want one %+v", bosses, want)
	}
	if want := (protocol.PlayerDiedEvent{AttackerEntityID: 1, AttackerVariant: -1, EntityDamageCause: int32(player.DamageFall)}); len(deaths) != 1 || *deaths[0] != want {
		t.Errorf("deaths told: %+v, want one %+v", deaths, want)
	}
}
