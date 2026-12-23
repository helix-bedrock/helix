package sim_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// mobPlugin hears mobs hurt and dying, refuses hurts, makes them lethal, and changes what a
// dying mob leaves.
type mobPlugin struct {
	helix.Plugin
	mu     sync.Mutex
	hurts  []player.MobHurtEvent
	deaths []player.MobDeathEvent
	// xpWas is each death's experience before the plugin changed it.
	xpWas []int32

	refuseHurt, lethal, removeOnHurt atomic.Bool
}

func (*mobPlugin) Info() helix.Info {
	return helix.Info{Name: "Mobs", Description: "Hears mobs hurt and dying."}
}

func (mp *mobPlugin) Setup(s *helix.Setup) error {
	ps := s.Player
	return firstErr(
		player.OnMobHurt(ps, func(e *player.MobHurtEvent) {
			switch {
			case mp.refuseHurt.Load():
				e.Cancel()
			case mp.lethal.Load():
				e.Damage = 1000
			}
			if mp.removeOnHurt.Load() {
				e.Mob.Remove()
			}
			mp.mu.Lock()
			mp.hurts = append(mp.hurts, *e)
			mp.mu.Unlock()
		}, player.Normal),
		player.OnMobDeath(ps, func(e *player.MobDeathEvent) {
			mp.mu.Lock()
			mp.xpWas = append(mp.xpWas, e.Experience)
			mp.mu.Unlock()
			if e.Killer != nil {
				// A player's kill leaves diamonds and no experience.
				e.Drops = []player.ItemStack{{Name: itemname.Diamond, Count: 3}}
				e.Experience = 0
			} else {
				e.Experience = 50
			}
			mp.mu.Lock()
			mp.deaths = append(mp.deaths, *e)
			mp.mu.Unlock()
		}, player.Normal),
	)
}

// heard copies the plugin's lists.
func (mp *mobPlugin) heard() (hurts []player.MobHurtEvent, deaths []player.MobDeathEvent) {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	return append(hurts, mp.hurts...), append(deaths, mp.deaths...)
}

// A plugin reads and changes a mob (name, health, target, persistence, place), refuses a hurt and
// makes another lethal, changes what a mob a player killed drops and the experience of one
// /kill-ed, and removes one with no death.
func TestMobEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	mp := &mobPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{mp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDAddActor, packet.IDAddItemActor, packet.IDRemoveActor, packet.IDSetActorData)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	var stood mgl32.Vec3
	on(func(p *player.Player) {
		stood = p.Position()
		p.SetGameMode(player.GameModeSurvival)
	})
	alpha.MoveTo(stood)
	// spawn adds a mob with event in place of its spawn event, so that no cow comes out a calf
	// (a calf's death is worth no experience).
	spawn := func(typ, event string, at mgl32.Vec3) *player.Mob {
		t.Helper()
		var m *player.Mob
		on(func(p *player.Player) {
			var ok bool
			if m, ok = p.Host().SpawnMobEvent(p.Dimension(), typ, at, 0, event); !ok {
				t.Errorf("no %s", typ)
			}
		})
		if m == nil {
			t.FailNow()
		}
		eventually(t, typ+" in the world", func() bool {
			in := false
			on(func(*player.Player) { in = m.Dimension() != nil })
			return in
		})
		return m
	}
	at := stood.Add(mgl32.Vec3{1.5, 0, 0})
	cow := spawn(entityname.Cow, "minecraft:spawn_adult", at)
	id := cow.Entity().RuntimeID()

	// The mob's own API.
	on(func(p *player.Player) {
		if cow.MaxHealth() != 10 || cow.Health() != 10 || cow.Baby() || cow.Persistent() || cow.NameTag() != "" || cow.Target() != nil {
			t.Errorf("cow: health %v/%v, baby %v, persistent %v, name %q, target %v", cow.Health(), cow.MaxHealth(), cow.Baby(), cow.Persistent(), cow.NameTag(), cow.Target())
		}
		if pos := cow.Position(); pos.Sub(at).Len() > 0.5 || cow.Dimension() != p.Dimension() {
			t.Errorf("cow at %v, want near %v", pos, at)
		}
		cow.SetNameTag("Bessie")
		cow.SetNameTagAlwaysShown(true)
		cow.SetPersistent()
		if !cow.SetTarget(p) || cow.Target() != p {
			t.Errorf("cow targets %v, not alpha", cow.Target())
		}
		if !cow.SetTarget(nil) || cow.Target() != nil || cow.SetTarget(cow) || cow.SetTarget("alpha") {
			t.Error("a target dropped, or itself or a string taken")
		}
		cow.SetHealth(5)
		if cow.Health() != 5 {
			t.Errorf("health %v after SetHealth(5)", cow.Health())
		}
		cow.SetHealth(-3)
		if cow.Health() != 1 || cow.Dead() {
			t.Errorf("health %v after SetHealth(-3), dead %v", cow.Health(), cow.Dead())
		}
		cow.SetHealth(10)
		if cow.NameTag() != "Bessie" || !cow.Persistent() {
			t.Errorf("name %q, persistent %v", cow.NameTag(), cow.Persistent())
		}
	})
	eventually(t, "the cow's name shown", func() bool {
		name, _ := actorData(alpha, id, protocol.EntityDataKeyName)
		flags, _ := actorData(alpha, id, protocol.EntityDataKeyFlags)
		f, _ := flags.(int64)
		return name == "Bessie" && f&(1<<protocol.EntityDataFlagAlwaysShowName) != 0
	})
	to := at.Add(mgl32.Vec3{0, 0, 1})
	on(func(*player.Player) { cow.Teleport(to) })
	eventually(t, "the cow moved", func() bool {
		near := false
		on(func(*player.Player) { near = cow.Position().Sub(to).Len() < 0.5 })
		return near
	})
	on(func(*player.Player) { cow.Teleport(at) })

	// Two hurts in one tick: the second, no stronger, falls in the hurt time the first started
	// and is not heard.
	before, _ := mp.heard()
	on(func(*player.Player) {
		cow.TakeDamage(1, player.DamageSource{Cause: player.DamageFall})
		cow.TakeDamage(1, player.DamageSource{Cause: player.DamageFall})
		if cow.Health() != 9 {
			t.Errorf("health %v after two hurts in one hurt time", cow.Health())
		}
		cow.SetHealth(10)
	})
	if after, _ := mp.heard(); len(after) != len(before)+1 || after[len(before)].Cause != player.DamageFall || after[len(before)].Damage != 1 {
		t.Errorf("heard %+v for two hurts in one hurt time", after[len(before):])
	}

	// A wolf set on the cow: its bites are the wolf's, refused, so the cow keeps its health.
	wolf := spawn(entityname.Wolf, "minecraft:spawn_wild_adult", at.Add(mgl32.Vec3{0.8, 0, 0}))
	mp.refuseHurt.Store(true)
	on(func(*player.Player) {
		if !wolf.SetTarget(cow) || wolf.Target() != cow {
			t.Errorf("the wolf targets %v, not the cow", wolf.Target())
		}
	})
	eventually(t, "the wolf's bite", func() bool {
		hurts, _ := mp.heard()
		for _, e := range hurts {
			if e.Mob == cow && e.ByMob == wolf && e.ByPlayer == nil && e.Cancelled() {
				return true
			}
		}
		return false
	})
	on(func(*player.Player) {
		wolf.Remove()
		if cow.Health() != 10 {
			t.Errorf("health %v after the wolf's refused bites", cow.Health())
		}
	})
	mp.refuseHurt.Store(false)
	byAlpha := func() []player.MobHurtEvent {
		hurts, _ := mp.heard()
		var out []player.MobHurtEvent
		for _, e := range hurts {
			if e.ByPlayer != nil {
				out = append(out, e)
			}
		}
		return out
	}

	// A hurt refused, then a lethal one: the plugin's diamonds, no beef.
	hit := func() {
		t.Helper()
		on(func(*player.Player) { cow.Teleport(at) })
		time.Sleep(time.Second) // past the cow's hurt time
		// Look east, at the cow: an attack counts only on what the player looked at.
		alpha.NextInput.Yaw, alpha.NextInput.HeadYaw, alpha.NextInput.InteractYaw = -90, -90, -90
		if err := alpha.Input(alpha.Pos, nil); err != nil {
			t.Fatal(err)
		}
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: id, ActionType: protocol.UseItemOnEntityActionAttack, Position: alpha.Pos,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	mp.refuseHurt.Store(true)
	hit()
	eventually(t, "the refused hurt", func() bool { return len(byAlpha()) == 1 })
	mp.refuseHurt.Store(false)
	on(func(*player.Player) {
		if cow.Health() != 10 {
			t.Errorf("health %v after a refused hurt", cow.Health())
		}
	})
	mp.lethal.Store(true)
	hit()
	eventually(t, "the cow's death", func() bool { _, d := mp.heard(); return len(d) == 1 })
	mp.lethal.Store(false)
	hurts, deaths := byAlpha(), func() []player.MobDeathEvent { _, d := mp.heard(); return d }()
	if len(hurts) != 2 || !hurts[0].Cancelled() || hurts[0].Mob != cow || hurts[0].ByMob != nil ||
		hurts[0].Cause != player.DamageEntityAttack || hurts[1].Cancelled() || hurts[1].Damage != 1000 {
		t.Errorf("hurts heard as %+v", hurts)
	}
	if d := deaths[0]; d.Mob != cow || d.Killer == nil || d.Cause != player.DamageEntityAttack {
		t.Errorf("death heard as %+v", d)
	}
	mp.mu.Lock()
	if xp := mp.xpWas[0]; xp < 1 || xp > 3 {
		t.Errorf("a player's kill of a cow is worth %d experience, want 1 to 3", xp)
	}
	mp.mu.Unlock()
	items := w.Server.Registry().Items
	dropped := func(name string) int {
		it, ok := items.ByName(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		n := 0
		for _, pk := range alpha.Received(packet.IDAddItemActor) {
			if a := pk.(*packet.AddItemActor); a.Item.Stack.NetworkID == int32(it.ID) {
				n += int(a.Item.Stack.Count)
			}
		}
		return n
	}
	orbs := func() int {
		n := 0
		for _, pk := range alpha.Received(packet.IDAddActor) {
			if pk.(*packet.AddActor).EntityType == entityname.XpOrb {
				n++
			}
		}
		return n
	}
	eventually(t, "the plugin's diamonds", func() bool { return dropped(itemname.Diamond) == 3 })
	time.Sleep(2 * time.Second) // the death has run its course: no experience
	if n := dropped(itemname.Beef) + dropped(itemname.Leather); n != 0 || orbs() != 0 {
		t.Errorf("%d beef and leather, %d orbs after the plugin's drops", n, orbs())
	}

	// /kill's death keeps the cow's own drops and gets the plugin's experience.
	second := spawn(entityname.Cow, "minecraft:spawn_adult", at)
	on(func(*player.Player) { second.Kill() })
	eventually(t, "the second death", func() bool { _, d := mp.heard(); return len(d) == 2 })
	if _, deaths := mp.heard(); deaths[1].Mob != second || deaths[1].Killer != nil || deaths[1].Cause != player.DamageSelfDestruct || len(deaths[1].Drops) == 0 {
		t.Errorf("the kill heard as %+v", deaths[1])
	}
	eventually(t, "the cow's beef", func() bool { return dropped(itemname.Beef) > 0 })
	mp.mu.Lock()
	if xp := mp.xpWas[1]; xp != 0 {
		t.Errorf("a cow /kill-ed is worth %d experience, want 0", xp)
	}
	mp.mu.Unlock()
	eventually(t, "the plugin's experience", func() bool { return orbs() > 0 })

	// Removed by the plugin as it is hurt to death: gone, with no death.
	fourth := spawn(entityname.Cow, "minecraft:spawn_adult", at)
	fourthID := fourth.Entity().UniqueID()
	on(func(*player.Player) {
		mp.lethal.Store(true)
		mp.removeOnHurt.Store(true)
		fourth.TakeDamage(1, player.DamageSource{Cause: player.DamageFall})
		mp.lethal.Store(false)
		mp.removeOnHurt.Store(false)
		if fourth.Health() != 10 {
			t.Errorf("a mob removed as it was hurt has %v health", fourth.Health())
		}
	})
	eventually(t, "the fourth cow gone", func() bool { return removalsOf(alpha, fourthID) == 1 })
	if _, deaths := mp.heard(); len(deaths) != 2 {
		t.Errorf("%d deaths after a removal in a hurt, want 2", len(deaths))
	}

	// Removed: gone with no death.
	third := spawn(entityname.Cow, "minecraft:spawn_adult", at)
	thirdID := third.Entity().UniqueID()
	on(func(*player.Player) { third.Remove() })
	eventually(t, "the third cow gone", func() bool { return removalsOf(alpha, thirdID) == 1 })
	if _, deaths := mp.heard(); len(deaths) != 2 {
		t.Errorf("%d deaths after a removal, want 2", len(deaths))
	}
}
