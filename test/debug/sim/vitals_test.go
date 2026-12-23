package sim_test

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/itemname"
)

// effectSeen is an effect event a plugin heard.
type effectSeen struct {
	id     int32
	action player.EffectAction
}

// vitalsPlugin watches and changes heals, effects, item wear and emotes.
type vitalsPlugin struct {
	helix.Plugin

	mu      sync.Mutex
	heals   []player.HealReason
	effects []effectSeen
	wear    []int32
	broken  []string
	emotes  []string

	refuseHeal, keepEffects, refuseWear, heavyWear, refuseEmote atomic.Bool
}

func (*vitalsPlugin) Info() helix.Info {
	return helix.Info{Name: "State", Description: "Watches heals, effects, wear and emotes."}
}

func (sp *vitalsPlugin) Setup(s *helix.Setup) error {
	ps := s.Player
	return firstErr(
		player.OnHeal(ps, func(e *player.HealEvent) {
			sp.mu.Lock()
			sp.heals = append(sp.heals, e.Reason)
			sp.mu.Unlock()
			switch {
			case sp.refuseHeal.Load():
				e.Cancel()
			case e.Reason == player.HealInstant:
				e.Amount *= 2
			}
		}, player.Normal),
		player.OnEffect(ps, func(e *player.EffectEvent) {
			sp.mu.Lock()
			sp.effects = append(sp.effects, effectSeen{e.Effect.ID, e.Action})
			sp.mu.Unlock()
			switch {
			case e.Effect.ID == player.EffectSpeed && e.Action == player.EffectAdded:
				e.Cancel()
			case e.Effect.ID == player.EffectStrength && e.Action <= player.EffectChanged:
				e.Effect.Amplifier = 2
				e.Effect.ID = player.EffectSpeed // not to be taken
			case e.Action >= player.EffectRemoved && sp.keepEffects.Load():
				e.Cancel()
			}
		}, player.Normal),
		player.OnItemDamage(ps, func(e *player.ItemDamageEvent) {
			sp.mu.Lock()
			sp.wear = append(sp.wear, e.Damage)
			sp.mu.Unlock()
			switch {
			case sp.refuseWear.Load():
				e.Cancel()
			case sp.heavyWear.Load():
				e.Damage = 5000
			}
		}, player.Normal),
		player.OnItemBreak(ps, func(e *player.ItemBreakEvent) {
			sp.mu.Lock()
			sp.broken = append(sp.broken, e.Item.Name)
			sp.mu.Unlock()
		}, player.Normal),
		player.OnEmote(ps, func(e *player.EmoteEvent) {
			sp.mu.Lock()
			sp.emotes = append(sp.emotes, e.Emote)
			sp.mu.Unlock()
			if sp.refuseEmote.Load() {
				e.Cancel()
			}
		}, player.Normal),
	)
}

// seen runs fn under the plugin's lock.
func (sp *vitalsPlugin) seen(fn func()) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	fn()
}

// A plugin refuses or doubles heals, refuses, changes and keeps effects (but not those that
// ran out), makes items wear faster and hears them break, and keeps emotes from others.
func TestVitalsEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sp := &vitalsPlugin{}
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
	alpha := join("alpha", packet.IDMobEffect)
	bravo := join("bravo", packet.IDEmote)
	on := func(b *sim.Bot, fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, b, fn) }
	health := func(b *sim.Bot) (h float32) {
		on(b, func(p *player.Player) { h = p.Health() })
		return h
	}

	// Heals: refused, then let through; Instant Health doubled.
	sp.refuseHeal.Store(true)
	on(alpha, func(p *player.Player) {
		p.SetGameMode(player.GameModeSurvival)
		p.SetFood(player.Food{Hunger: 10}) // no natural regeneration
		p.SetHealth(10)
		p.AddEffect(player.EffectRegeneration, 3, 200)
	})
	eventually(t, "regeneration's heals refused", func() bool {
		n := 0
		sp.seen(func() { n = len(sp.heals) })
		return n >= 3
	})
	if h := health(alpha); h != 10 {
		t.Errorf("health %v after refused heals", h)
	}
	sp.refuseHeal.Store(false)
	eventually(t, "regeneration's heals", func() bool { return health(alpha) > 12 })
	on(alpha, func(p *player.Player) {
		p.RemoveEffect(player.EffectRegeneration)
		p.SetHealth(10)
		p.AddEffect(player.EffectInstantHealth, 0, 1)
		if h := p.Health(); h != 18 {
			t.Errorf("health %v after a doubled Instant Health, want 18", h)
		}
		if _, ok := p.Effect(player.EffectInstantHealth); ok {
			t.Error("an instant effect kept")
		}
	})
	// Natural regeneration: refused, it costs no exhaustion; let through, it does.
	heard := func(r player.HealReason) (n int) {
		sp.seen(func() {
			for _, h := range sp.heals {
				if h == r {
					n++
				}
			}
		})
		return n
	}
	sp.refuseHeal.Store(true)
	on(alpha, func(p *player.Player) {
		p.SetHealth(10)
		p.SetFood(player.Food{Hunger: 20, Saturation: 5})
	})
	eventually(t, "food's heal refused", func() bool { return heard(player.HealFood) > 0 })
	on(alpha, func(p *player.Player) {
		if f := p.Food(); p.Health() != 10 || f.Exhaustion != 0 || f.Saturation != 5 {
			t.Errorf("health %v, food %+v after a refused heal", p.Health(), f)
		}
	})
	sp.refuseHeal.Store(false)
	eventually(t, "food's heal", func() bool { return health(alpha) > 10 })
	on(alpha, func(p *player.Player) {
		if f := p.Food(); f.Exhaustion == 0 && f.Saturation == 5 {
			t.Errorf("food %+v: the heal cost nothing", f)
		}
		p.SetFood(player.Food{Hunger: 10})
		p.SetHealth(10)
		p.Host().SetDifficulty(0)
	})
	eventually(t, "peaceful's heal", func() bool { return heard(player.HealPeaceful) > 0 })
	on(alpha, func(p *player.Player) { p.Host().SetDifficulty(2) })
	sp.seen(func() {
		if !slices.Contains(sp.heals, player.HealRegeneration) || !slices.Contains(sp.heals, player.HealInstant) {
			t.Errorf("heals heard %v", sp.heals)
		}
		for _, e := range sp.effects {
			if e.id == player.EffectInstantHealth {
				t.Error("an instant effect fired an effect event")
			}
		}
	})

	// Effects: refused, changed, kept, and running out anyway.
	sp.seen(func() { sp.effects = nil })
	mobEffects := func(id int32) []*packet.MobEffect {
		var out []*packet.MobEffect
		for _, pk := range alpha.Received(packet.IDMobEffect) {
			if m := pk.(*packet.MobEffect); m.EffectType == id {
				out = append(out, m)
			}
		}
		return out
	}
	on(alpha, func(p *player.Player) {
		p.AddEffect(player.EffectSpeed, 0, 200)
		if _, ok := p.Effect(player.EffectSpeed); ok {
			t.Error("a refused effect given")
		}
		p.AddEffect(player.EffectStrength, 0, 200)
		p.AddEffect(player.EffectStrength, 1, 300)
		if amp, ok := p.Effect(player.EffectStrength); !ok || amp != 2 {
			t.Errorf("strength %d %v, want the plugin's 2", amp, ok)
		}
		sp.keepEffects.Store(true)
		p.RemoveEffect(player.EffectStrength)
		if _, ok := p.Effect(player.EffectStrength); !ok {
			t.Error("an effect the plugin kept was removed")
		}
		p.AddEffect(player.EffectHaste, 0, 3)
	})
	eventually(t, "haste to run out", func() bool {
		gone := false
		on(alpha, func(p *player.Player) { _, has := p.Effect(player.EffectHaste); gone = !has })
		return gone
	})
	sp.keepEffects.Store(false)
	on(alpha, func(p *player.Player) {
		p.ClearEffects()
		if len(p.Effects()) != 0 {
			t.Errorf("effects %+v after ClearEffects", p.Effects())
		}
	})
	sp.seen(func() {
		want := []effectSeen{
			{player.EffectSpeed, player.EffectAdded}, {player.EffectStrength, player.EffectAdded}, {player.EffectStrength, player.EffectChanged},
			{player.EffectStrength, player.EffectRemoved}, {player.EffectHaste, player.EffectAdded}, {player.EffectHaste, player.EffectExpired},
			{player.EffectStrength, player.EffectRemoved},
		}
		if !slices.Equal(sp.effects, want) {
			t.Errorf("effect events %v, want %v", sp.effects, want)
		}
	})
	if n := len(mobEffects(player.EffectSpeed)); n != 0 {
		t.Errorf("%d speed packets for a refused effect", n)
	}
	if s := mobEffects(player.EffectStrength); len(s) == 0 || s[0].Amplifier != 2 {
		t.Error("strength not shown at the plugin's amplifier")
	}

	// Item wear: a sword wears by the hit, then by the plugin's heavy hand, and breaks.
	items := w.Server.Registry().Items
	sword, ok := items.ByName(itemname.DiamondSword)
	if !ok {
		t.Fatal("no sword")
	}
	var feet = alpha.Feet()
	on(alpha, func(p *player.Player) {
		feet = p.Position()
		p.Inventory().SetItem(0, player.ItemStack{Name: itemname.DiamondSword, Count: 1})
	})
	on(bravo, func(p *player.Player) {
		p.SetGameMode(player.GameModeSurvival)
		p.SetTuning(player.TuneHurtTicks, 0) // no hit is lost to the hurt cooldown, however few ticks run between two
		p.Teleport(p.Dimension(), feet, world.Rotation{})
	})
	alpha.MoveTo(feet)
	hit := func() {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: bravo.RuntimeID, ActionType: protocol.UseItemOnEntityActionAttack, Position: alpha.Pos,
			HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(sword.ID)}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	worn := func() int {
		n := 0
		sp.seen(func() { n = len(sp.wear) })
		return n
	}
	sp.refuseWear.Store(true)
	hit()
	eventually(t, "the sword's refused wear", func() bool { return worn() == 1 })
	sp.refuseWear.Store(false)
	on(alpha, func(p *player.Player) {
		if d := p.Inventory().Item(0).Damage(); d != 0 {
			t.Errorf("sword damage %d after a refused wear", d)
		}
	})
	hit()
	eventually(t, "the sword's wear", func() bool { return worn() == 2 })
	on(alpha, func(p *player.Player) {
		if d := p.Inventory().Item(0).Damage(); d != 1 {
			t.Errorf("sword damage %d after a hit, want 1", d)
		}
	})
	sp.heavyWear.Store(true)
	hit()
	eventually(t, "the sword to break", func() bool {
		n := 0
		sp.seen(func() { n = len(sp.broken) })
		return n == 1
	})
	on(alpha, func(p *player.Player) {
		if it := p.Inventory().Item(0); !it.Empty() {
			t.Errorf("slot 0 holds %+v after the sword broke", it)
		}
	})
	sp.seen(func() {
		if sp.broken[0] != itemname.DiamondSword || !slices.Equal(sp.wear, []int32{1, 1, 1}) {
			t.Errorf("broke %v, wear heard %v", sp.broken, sp.wear)
		}
	})

	// Emotes: shown to bravo as the server's, kept from it, and only alpha's own.
	emote := func(runtimeID uint64, id string) {
		t.Helper()
		if err := alpha.Send(&packet.Emote{EntityRuntimeID: runtimeID, EmoteID: id, EmoteLength: 60}); err != nil {
			t.Fatal(err)
		}
	}
	emote(alpha.RuntimeID, "wave")
	eventually(t, "bravo to see the wave", func() bool { return len(bravo.Received(packet.IDEmote)) == 1 })
	if e := bravo.Received(packet.IDEmote)[0].(*packet.Emote); e.EntityRuntimeID != alpha.RuntimeID || e.EmoteID != "wave" || e.Flags&packet.EmoteFlagServerSide == 0 || e.EmoteLength != 60 {
		t.Errorf("bravo shown %+v", e)
	}
	time.Sleep(time.Second)
	emote(bravo.RuntimeID, "spoof")
	sp.refuseEmote.Store(true)
	emote(alpha.RuntimeID, "kept")
	eventually(t, "the kept emote heard", func() bool {
		var got []string
		sp.seen(func() { got = slices.Clone(sp.emotes) })
		return slices.Equal(got, []string{"wave", "kept"})
	})
	sp.refuseEmote.Store(false)
	time.Sleep(time.Second)
	emote(alpha.RuntimeID, "one")
	emote(alpha.RuntimeID, "two")
	eventually(t, "bravo to see one", func() bool { return len(bravo.Received(packet.IDEmote)) == 2 })
	time.Sleep(500 * time.Millisecond)
	if got := bravo.Received(packet.IDEmote); len(got) != 2 || got[1].(*packet.Emote).EmoteID != "one" {
		t.Errorf("bravo shown %d emotes, the last %+v: one at a time", len(got), got[len(got)-1])
	}
}
