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
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// spawnPlugin hears mobs spawning, refuses them while told to, and names the rest.
type spawnPlugin struct {
	helix.Plugin
	mu     sync.Mutex
	spawns []spawnHeard
	refuse atomic.Bool
}

// spawnHeard is a spawn heard, with what the listener read of the mob on its region.
type spawnHeard struct {
	player.MobSpawnEvent
	typ       string
	baby      bool
	maxHealth float32
}

func (*spawnPlugin) Info() helix.Info {
	return helix.Info{Name: "Spawns", Description: "Hears mobs spawning."}
}

func (sp *spawnPlugin) Setup(s *helix.Setup) error {
	return player.OnMobSpawn(s.Player, func(e *player.MobSpawnEvent) {
		if sp.refuse.Load() {
			e.Cancel()
		} else {
			e.Mob.SetNameTag("Spawned")
		}
		sp.mu.Lock()
		sp.spawns = append(sp.spawns, spawnHeard{MobSpawnEvent: *e, typ: e.Mob.Type(), baby: e.Mob.Baby(), maxHealth: e.Mob.MaxHealth()})
		sp.mu.Unlock()
	}, player.Normal)
}

// heard is the spawns of reason the plugin heard.
func (sp *spawnPlugin) heard(reason player.SpawnReason) []spawnHeard {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	var out []spawnHeard
	for _, e := range sp.spawns {
		if e.Reason == reason {
			out = append(out, e)
		}
	}
	return out
}

// A plugin hears, refuses and sets up mobs spawning from a spawn egg on a block and on a mob,
// a golem built, a bucket, /summon, a transformation, a spawner and breeding.
func TestMobSpawnEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	sp := &spawnPlugin{}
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
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDAddActor, packet.IDInventorySlot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	reg := w.Server.Registry()
	blocks, items := reg.Blocks, reg.Items
	var stood mgl32.Vec3
	on(func(p *player.Player) {
		stood = p.Position()
		p.SetGameMode(player.GameModeSurvival)
	})
	alpha.MoveTo(stood)
	feet := world.BlockAt(stood.Add(mgl32.Vec3{0, 0.5, 0}))
	ground := feet.Add(cube.Pos{0, -1, 0})

	hold := func(name string, count uint8) int32 {
		t.Helper()
		it, ok := items.ByName(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		on(func(p *player.Player) { p.Inventory().SetItem(0, player.ItemStack{Name: name, Count: count}) })
		return int32(it.ID)
	}
	held := func() player.ItemStack {
		var it player.ItemStack
		on(func(p *player.Player) { it = p.Inventory().Item(0) })
		return it
	}
	useOn := func(at cube.Pos, id int32) {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(at[0]), int32(at[1]), int32(at[2])}, BlockFace: int32(cube.FaceUp),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 1, 0.5},
			HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: id}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	interact := func(m *player.Mob, id int32) {
		t.Helper()
		var rid uint64
		on(func(*player.Player) { rid = m.Entity().RuntimeID() })
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: rid, ActionType: protocol.UseItemOnEntityActionInteract, Position: alpha.Pos,
			HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: id}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	added := func(typ string) int {
		n := 0
		for _, pk := range alpha.Received(packet.IDAddActor) {
			if pk.(*packet.AddActor).EntityType == typ {
				n++
			}
		}
		return n
	}
	wait := func(reason player.SpawnReason, n int) spawnHeard {
		t.Helper()
		eventually(t, "spawn heard", func() bool { return len(sp.heard(reason)) >= n })
		return sp.heard(reason)[n-1]
	}

	// A spawn egg on the ground: refused, the egg is kept; then a named cow.
	egg := hold(itemname.CowSpawnEgg, 2)
	sp.refuse.Store(true)
	useOn(ground.Add(cube.Pos{2, 0, 0}), egg)
	if e := wait(player.SpawnEgg, 1); !e.Cancelled() || e.Mob == nil || e.typ != entityname.Cow || e.Region == nil {
		t.Errorf("the refused egg heard as %+v", e)
	}
	sp.refuse.Store(false)
	if it := held(); it.Count != 2 {
		t.Errorf("%d eggs after a refused spawn, want 2", it.Count)
	}
	useOn(ground.Add(cube.Pos{2, 0, 0}), egg)
	e := wait(player.SpawnEgg, 2)
	cow := e.Mob
	if e.Cancelled() || cow == nil || e.Pos.Sub(mgl32.Vec3{float32(ground[0]) + 2.5, float32(ground[1] + 1), float32(ground[2]) + 0.5}).Len() > 0.01 {
		t.Errorf("the egg heard as %+v", e)
	}
	eventually(t, "the cow shown", func() bool { return added(entityname.Cow) == 1 })
	on(func(*player.Player) {
		if cow.NameTag() != "Spawned" || cow.Dimension() == nil {
			t.Errorf("cow named %q in %v", cow.NameTag(), cow.Dimension())
		}
	})
	if it := held(); it.Count != 1 {
		t.Errorf("%d eggs after a spawn, want 1", it.Count)
	}

	// The egg on the cow: a calf.
	interact(cow, egg)
	if e := wait(player.SpawnEgg, 3); e.Cancelled() || e.Mob == nil || !e.baby || e.typ != entityname.Cow {
		t.Errorf("the calf heard as %+v", e)
	}

	// /summon's pig, struck by lightning: refused, it stays a pig; then a zombified piglin.
	pigAt := stood.Add(mgl32.Vec3{0, 0, 8})
	on(func(p *player.Player) {
		if !p.Host().Summon(p.Dimension(), entityname.Pig, pigAt, 0, "", "") {
			t.Error("no pig summoned")
		}
	})
	pig := wait(player.SpawnCommand, 1).Mob
	eventually(t, "the pig shown", func() bool { return added(entityname.Pig) == 1 })
	strike := func() {
		t.Helper()
		on(func(p *player.Player) { p.Host().Strike(p.Entity().Region(), pig.Position()) })
	}
	sp.refuse.Store(true)
	strike()
	e = wait(player.SpawnTransformed, 1)
	if !e.Cancelled() || e.typ != entityname.ZombiePigman {
		t.Errorf("the refused transformation heard as %+v", e)
	}
	on(func(*player.Player) {
		if pig.Dead() || pig.Dimension() == nil {
			t.Error("the pig went with its transformation refused")
		}
	})
	// A bolt strikes for more than one tick: the first may be refused again before this.
	refused := len(sp.heard(player.SpawnTransformed))
	sp.refuse.Store(false)
	strike()
	e = wait(player.SpawnTransformed, refused+1)
	for n := refused + 2; e.Cancelled() && n < refused+4; n++ {
		e = wait(player.SpawnTransformed, n)
	}
	if e.Cancelled() {
		t.Errorf("the transformation heard as %+v", e)
	}
	eventually(t, "the zombified piglin shown", func() bool { return added(entityname.ZombiePigman) == 1 })

	// A snow golem: refused, its blocks stay; then built.
	base := feet.Add(cube.Pos{-3, 0, 0})
	snow, _ := blocks.Block(blockname.Snow)
	on(func(p *player.Player) {
		r := p.Entity().Region()
		r.SetBlock(base, 0, snow)
		r.SetBlock(base.Add(cube.Pos{0, 1, 0}), 0, snow)
	})
	pumpkin := hold(blockname.CarvedPumpkin, 2)
	sp.refuse.Store(true)
	useOn(base.Add(cube.Pos{0, 1, 0}), pumpkin)
	e = wait(player.SpawnBuilt, 1)
	sp.refuse.Store(false)
	if !e.Cancelled() || e.typ != entityname.SnowGolem {
		t.Errorf("the refused golem heard as %+v", e)
	}
	on(func(p *player.Player) {
		r := p.Entity().Region()
		if b, _ := r.Block(base, 0); b != snow {
			t.Error("a refused golem's snow broke")
		}
		r.SetBlock(base.Add(cube.Pos{0, 2, 0}), 0, blocks.Air())
	})
	useOn(base.Add(cube.Pos{0, 1, 0}), pumpkin)
	if e := wait(player.SpawnBuilt, 2); e.Cancelled() {
		t.Errorf("the golem heard as %+v", e)
	}
	eventually(t, "the snow golem shown", func() bool { return added(entityname.SnowGolem) == 1 })
	on(func(p *player.Player) {
		// Its trail may already have left a snow layer where it stands.
		r := p.Entity().Region()
		if b, _ := r.Block(base, 0); b == snow {
			t.Error("the golem's snow stayed")
		}
		if b, _ := r.Block(base.Add(cube.Pos{0, 1, 0}), 0); b != blocks.Air() {
			t.Error("the golem's upper snow stayed")
		}
	})

	// A bucket's cod.
	cod := hold(itemname.CodBucket, 1)
	useOn(ground.Add(cube.Pos{0, 0, -3}), cod)
	if e := wait(player.SpawnBucket, 1); e.Cancelled() || e.typ != "minecraft:cod" {
		t.Errorf("the bucket heard as %+v", e)
	}

	// A spawner set to pigs: its pigs.
	spawnerAt := feet.Add(cube.Pos{4, 0, 4})
	spawner := hold(blockname.MobSpawner, 1)
	useOn(spawnerAt.Add(cube.Pos{0, -1, 0}), spawner)
	eventually(t, "the spawner placed", func() bool {
		placed := false
		on(func(p *player.Player) {
			b, _ := p.Entity().Region().Block(spawnerAt, 0)
			placed = blocks.Name(b) == blockname.MobSpawner
		})
		return placed
	})
	pigEgg := hold(itemname.PigSpawnEgg, 1)
	useOn(spawnerAt, pigEgg)
	if e := wait(player.SpawnSpawner, 1); e.Cancelled() || e.typ != entityname.Pig {
		t.Errorf("the spawner's pig heard as %+v", e)
	}

	// A large slime killed: the smaller slimes it splits into.
	var slime *player.Mob
	on(func(p *player.Player) {
		slime, _ = p.Host().SpawnMobEvent(p.Dimension(), "minecraft:slime", stood.Add(mgl32.Vec3{3, 0, -3}), 0, "spawn_large")
	})
	if slime == nil {
		t.Fatal("no slime")
	}
	eventually(t, "the slime shown", func() bool { return added("minecraft:slime") == 1 })
	var most float32
	on(func(*player.Player) { most = slime.MaxHealth(); slime.Kill() })
	if e := wait(player.SpawnSplit, 2); e.Cancelled() || e.typ != "minecraft:slime" || e.maxHealth >= most {
		t.Errorf("the split heard as %+v", e)
	}
	if n := len(sp.heard(player.SpawnSummoned)); n != 0 {
		t.Errorf("%d summons heard, want none", n)
	}

	// Two cows fed wheat: a calf of theirs.
	var mum, dad *player.Mob
	on(func(p *player.Player) {
		h, d := p.Host(), p.Dimension()
		// Adults: one in twenty cows spawns a calf, which wheat only grows.
		mum, _ = h.SpawnMobEvent(d, entityname.Cow, stood.Add(mgl32.Vec3{-1.5, 0, -1.5}), 0, "minecraft:spawn_adult")
		dad, _ = h.SpawnMobEvent(d, entityname.Cow, stood.Add(mgl32.Vec3{-1.5, 0, 1.5}), 0, "minecraft:spawn_adult")
	})
	if mum == nil || dad == nil {
		t.Fatal("no parents")
	}
	eventually(t, "the parents shown", func() bool { return added(entityname.Cow) >= 3 })
	wheat := hold(blockname.Wheat, 2)
	interact(mum, wheat)
	eventually(t, "the mother fed", func() bool { return held().Count == 1 })
	interact(dad, wheat)
	eventually(t, "the father fed", func() bool { return held().Empty() })
	if e := wait(player.SpawnBreeding, 1); e.Cancelled() || !e.baby {
		t.Errorf("the birth heard as %+v", e)
	}
}
