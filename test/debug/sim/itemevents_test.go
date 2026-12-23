package sim_test

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// itemPlugin hears items spawning, vanishing and joining, and refuses each while told to.
type itemPlugin struct {
	helix.Plugin
	mu                       sync.Mutex
	spawns, despawns, merges []string
	// ages are the ages of the items heard vanishing.
	ages                              []int32
	refuseSpawn, keepItems, keepApart atomic.Bool
	// takeAway removes the joining item in the merge's listener.
	takeAway atomic.Bool
}

func (*itemPlugin) Info() helix.Info {
	return helix.Info{Name: "Items", Description: "Hears items."}
}

func (ip *itemPlugin) Setup(s *helix.Setup) error {
	add := func(to *[]string, what string) {
		ip.mu.Lock()
		*to = append(*to, what)
		ip.mu.Unlock()
	}
	if err := player.OnItemSpawn(s.Player, func(e *player.ItemSpawnEvent) {
		if ip.refuseSpawn.Load() {
			e.Cancel()
		}
		add(&ip.spawns, e.Item.Stack().Name)
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnItemDespawn(s.Player, func(e *player.ItemDespawnEvent) {
		if ip.keepItems.Load() {
			e.Cancel()
		}
		add(&ip.despawns, e.Item.Stack().Name)
		ip.mu.Lock()
		ip.ages = append(ip.ages, e.Item.Age())
		ip.mu.Unlock()
	}, player.Normal); err != nil {
		return err
	}
	return player.OnItemMerge(s.Player, func(e *player.ItemMergeEvent) {
		if ip.keepApart.Load() {
			e.Cancel()
		}
		if ip.takeAway.Load() {
			e.Item.Remove()
		}
		add(&ip.merges, e.Item.Stack().Name+">"+e.Target.Stack().Name)
	}, player.Normal)
}

// count is how many of what the plugin heard.
func (ip *itemPlugin) count(of *[]string) int {
	ip.mu.Lock()
	defer ip.mu.Unlock()
	return len(*of)
}

// A plugin hears, refuses and lets through a dead cow's drops, keeps an item from vanishing and
// two from joining, then lets them.
func TestItemEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ip := &itemPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{ip}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDAddActor, packet.IDAddItemActor, packet.IDRemoveActor)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	var stood mgl32.Vec3
	on(func(p *player.Player) {
		stood = p.Position()
		// No one picks the items up.
		p.SetCanPickUp(false)
	})
	alpha.MoveTo(stood)
	items := func() int { return len(alpha.Received(packet.IDAddItemActor)) }

	// A block's drop (a log a liquid washed away) refused, then let through.
	log, _ := w.Server.Registry().Blocks.Block(blockname.OakLog)
	popAt := cube.Pos{int(math.Floor(float64(stood[0]))), int(math.Floor(float64(stood[1]))), int(math.Floor(float64(stood[2]))) + 2}
	pop := func() {
		t.Helper()
		heard := ip.count(&ip.spawns)
		on(func(p *player.Player) { p.Host().PopBlock(p.Entity().Region(), popAt, log) })
		eventually(t, "the log's drop heard", func() bool { return ip.count(&ip.spawns) > heard })
	}
	ip.refuseSpawn.Store(true)
	pop()
	time.Sleep(time.Second)
	if n := items(); n != 0 {
		t.Errorf("%d items shown with the log's drop refused", n)
	}
	ip.refuseSpawn.Store(false)
	pop()
	eventually(t, "the log's drop shown", func() bool { return items() == 1 })
	cow := func() *player.Mob {
		t.Helper()
		var m *player.Mob
		on(func(p *player.Player) {
			m, _ = p.Host().SpawnMobEvent(p.Dimension(), entityname.Cow, stood.Add(mgl32.Vec3{2.5, 0, 0}), 0, "minecraft:spawn_adult")
		})
		if m == nil {
			t.Fatal("no cow")
		}
		return m
	}

	// A cow's drops refused: none show.
	ip.refuseSpawn.Store(true)
	first := cow()
	eventually(t, "the first cow shown", func() bool { return len(alpha.Received(packet.IDAddActor)) >= 1 })
	on(func(*player.Player) { first.Kill() })
	eventually(t, "the first cow's drops heard", func() bool { return ip.count(&ip.spawns) >= 1 })
	time.Sleep(time.Second)
	if n := items(); n != 1 {
		t.Errorf("%d items shown with the cow's drops refused, want the log's alone", n)
	}
	// Let through: they show.
	ip.refuseSpawn.Store(false)
	heard := ip.count(&ip.spawns)
	second := cow()
	eventually(t, "the second cow shown", func() bool { return len(alpha.Received(packet.IDAddActor)) >= 2 })
	on(func(*player.Player) { second.Kill() })
	eventually(t, "the second cow's drops shown", func() bool { return ip.count(&ip.spawns) > heard && items() >= 2 })

	// Two stacks of coal side by side, kept apart, then joined.
	ip.keepApart.Store(true)
	var a, b *player.ItemActor
	at := stood.Add(mgl32.Vec3{-2.5, 0.2, 0})
	on(func(p *player.Player) {
		h, d := p.Host(), p.Dimension()
		a = h.SpawnItem(d, player.ItemStack{Name: itemname.Coal, Count: 30}, at, mgl32.Vec3{})
		b = h.SpawnItem(d, player.ItemStack{Name: itemname.Coal, Count: 33}, at.Add(mgl32.Vec3{0.4, 0, 0.4}), mgl32.Vec3{})
	})
	eventually(t, "a merge heard", func() bool { return ip.count(&ip.merges) >= 1 })
	time.Sleep(500 * time.Millisecond)
	on(func(*player.Player) {
		if a.Stack().Count != 30 || b.Stack().Count != 33 || a.Entity().Region() == nil || b.Entity().Region() == nil {
			t.Errorf("kept apart, the stacks are %d and %d", a.Stack().Count, b.Stack().Count)
		}
	})
	ip.keepApart.Store(false)
	eventually(t, "the coal joined", func() bool {
		joined := false
		on(func(*player.Player) {
			joined = a.Entity().Region() == nil && b.Stack().Count == 63 || b.Entity().Region() == nil && a.Stack().Count == 63
		})
		return joined
	})

	// A listener that takes the joining flint away: the other keeps its count.
	ip.takeAway.Store(true)
	merges := ip.count(&ip.merges)
	var c, d *player.ItemActor
	flintAt := stood.Add(mgl32.Vec3{2.5, 0.2, 2.5})
	on(func(p *player.Player) {
		h, dim := p.Host(), p.Dimension()
		c = h.SpawnItem(dim, player.ItemStack{Name: itemname.Flint, Count: 5}, flintAt, mgl32.Vec3{})
		d = h.SpawnItem(dim, player.ItemStack{Name: itemname.Flint, Count: 6}, flintAt.Add(mgl32.Vec3{0.4, 0, 0.4}), mgl32.Vec3{})
	})
	eventually(t, "the flint merge heard", func() bool { return ip.count(&ip.merges) > merges })
	time.Sleep(500 * time.Millisecond)
	on(func(*player.Player) {
		if c.Entity().Region() != nil || d.Entity().Region() == nil || d.Stack().Count != 6 {
			t.Errorf("the flint taken away while joining: %d left lying, the other at %d", c.Stack().Count, d.Stack().Count)
		}
	})
	ip.takeAway.Store(false)

	// A diamond that vanishes in a second: kept twice, a second apart, then gone.
	ip.keepItems.Store(true)
	var gem *player.ItemActor
	on(func(p *player.Player) {
		gem = p.Host().SpawnItem(p.Dimension(), player.ItemStack{Name: itemname.Diamond, Count: 1}, stood.Add(mgl32.Vec3{0, 0.2, -2.5}), mgl32.Vec3{})
		gem.SetLifetime(20)
	})
	eventually(t, "the diamond kept twice", func() bool { return ip.count(&ip.despawns) >= 2 })
	on(func(*player.Player) {
		if gem.Entity().Region() == nil {
			t.Error("the kept diamond vanished")
		}
	})
	ip.mu.Lock()
	if ip.ages[0] != 20 || ip.ages[1] != 20 {
		t.Errorf("the diamond was heard vanishing at ages %v, want 20 each time", ip.ages)
	}
	ip.mu.Unlock()
	ip.keepItems.Store(false)
	eventually(t, "the diamond gone", func() bool {
		gone := false
		on(func(*player.Player) { gone = gem.Entity().Region() == nil })
		return gone
	})
}
