package player

import (
	"io/fs"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data/files"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/trade"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// TestRestockOverReload loads a villager at work back from its save: it restocked as it came to work, and does not
// again for having been unloaded.
func TestRestockOverReload(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	const used = 3
	at := mgl32.Vec3{8, 0, 8}
	var o *Mob
	runIn(t, d, func(r *world.Region) {
		var ok bool
		if o, ok = p.s.newMob(entityname.VillagerV2, at, 0, definition.InitSpawned, "minecraft:become_farmer"); !ok || !o.spawn(r, SpawnCommand) {
			t.Error("no villager")
		}
	})
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(*world.Region) bool { return o.trades != nil && len(o.trades.List) > 0 })
	runIn(t, d, func(*world.Region) {
		o.trades.List[0].Uses = used
		o.RunEvent("minecraft:resupply_trades")
	})
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(*world.Region) bool { return o.trades.List[0].Uses == 0 })
	runIn(t, d, func(r *world.Region) {
		o.trades.List[0].Uses = used
		saved := map[string]any{}
		o.saveTrades(saved)
		o.trades = nil
		o.loadTrades(saved)
		o.tickTrades(r)
		if n := o.trades.List[0].Uses; n != used {
			t.Errorf("%d uses after it was loaded, want %d", n, used)
		}
	})
}

// TestLevelsOverReload loads a villager back from its save, and one whose offers it kept without a table (a
// cured one's): both have the levels of a new one, so the trade window shows them and trades raise them.
func TestLevelsOverReload(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	var o *Mob
	runIn(t, d, func(r *world.Region) {
		var ok bool
		if o, ok = p.s.newMob(entityname.VillagerV2, mgl32.Vec3{8, 0, 8}, 0, definition.InitSpawned, "minecraft:become_farmer"); !ok || !o.spawn(r, SpawnCommand) {
			t.Error("no villager")
		}
	})
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(*world.Region) bool { return o.trades != nil && len(o.trades.List) > 0 })
	runIn(t, d, func(r *world.Region) {
		last := o.m.MaxTradeTier()
		if last == 0 {
			t.Error("a new farmer has no levels")
			return
		}
		saved := map[string]any{}
		o.saveTrades(saved)
		reload := func(what string) {
			o.trades = nil
			o.m.SetMaxTradeTier(0)
			o.loadTrades(saved)
			o.tickTrades(r)
			if got := o.m.MaxTradeTier(); got != last {
				t.Errorf("%s: last level %d, want %d", what, got, last)
			}
		}
		reload("loaded")
		saved[tradeKeyTablePath] = ""
		reload("loaded without a table")
	})
}

// TestTradeItems checks that every item of the trade tables is an item of today, and what the old names
// with an aux value mean.
func TestTradeItems(t *testing.T) {
	h := testPlayer(t).s
	var check func(table string, items []trade.Item)
	check = func(table string, items []trade.Item) {
		for _, it := range items {
			check(table, it.Choice)
			if it.Item == "" {
				continue
			}
			name, aux := item.Named(it.Item)
			if _, ok := h.tradeItem(name, aux, 1); !ok {
				t.Errorf("%s: there is no item %s (%s %d)", table, it.Item, name, aux)
			}
		}
	}
	err := fs.WalkDir(files.Files(), "vanilla/trading", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(files.Files(), path)
		if err != nil {
			return err
		}
		table, err := trade.ParseTable(raw)
		if err != nil {
			return err
		}
		for _, tier := range table.Tiers {
			for _, g := range tier.Groups {
				for _, e := range g.Trades {
					check(path, e.Wants)
					check(path, e.Gives)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for old, want := range map[string]ItemStack{
		"minecraft:bucket:2": {Name: itemname.CodBucket}, "bucket:10": {Name: itemname.LavaBucket}, "bucket": {Name: itemname.Bucket},
		"minecraft:dye:4": {Name: itemname.LapisLazuli}, "minecraft:emptyMap": {Name: itemname.EmptyMap},
		"minecraft:potion:8": {Name: itemname.Potion, Meta: 8}, "minecraft:carrotonastick": {Name: itemname.CarrotOnAStick},
		"my:own:3": {Name: "my:own", Meta: 3}, "my:own": {Name: "my:own"},
	} {
		if name, aux := item.Named(old); name != want.Name || aux != want.Meta {
			t.Errorf("%s is %s %d, want %s %d", old, name, aux, want.Name, want.Meta)
		}
	}
}

// TestTradedBlockStacks checks a block item from a trade is the one a player gets elsewhere, and a bed
// keeps its colour.
func TestTradedBlockStacks(t *testing.T) {
	h := testPlayer(t).s
	log, ok := h.tradeItem(blockname.BirchLog, 2, 8)
	if plain, _ := h.NewItem(blockname.BirchLog, 1, 0); !ok || !log.StacksWith(plain) {
		t.Errorf("a traded log is %+v, a plain one %+v", log, plain)
	}
	if bed, _ := h.tradeItem(blockname.Bed, 14, 1); bed.Meta != 14 || bed.Block != nil {
		t.Errorf("a traded bed is %+v", bed)
	}
}

// tradeScene is a farmer two blocks in front of the player, with its offers made.
func tradeScene(t *testing.T) (p *Player, d *world.Dimension, o *Mob) {
	t.Helper()
	p, d = machineWorld(t)
	p.s.setUpMobs()
	p.flush, p.unsent = func() {}, func(packet.Packet) {}
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: 2, RuntimeID: p.s.runtimeIDs.Add(1), Pos: mgl32.Vec3{4, 0, 5}, Owner: p})
	d.Add(p.entity)
	runIn(t, d, func(r *world.Region) {
		var ok bool
		at := p.entity.Position().Add(mgl32.Vec3{0, 0, 2})
		if o, ok = p.s.newMob(entityname.VillagerV2, at, 0, definition.InitSpawned, "minecraft:become_farmer"); !ok || !o.spawn(r, SpawnCommand) {
			t.Error("no villager")
			return
		}
		o.m.SetRegion(r)
		o.tickTrades(r)
	})
	if t.Failed() {
		t.FailNow()
	}
	return p, d, o
}

// TestHurtTraderKeepsWindow hits a villager that trades: the window stays open. A second click of the
// player that trades does nothing.
func TestHurtTraderKeepsWindow(t *testing.T) {
	p, d, o := tradeScene(t)
	runIn(t, d, func(r *world.Region) {
		if !p.openTrade(r, o) {
			t.Error("the villager does not trade")
			return
		}
		if p.tickStation(); !p.window.open {
			t.Error("the window closed on its own")
			return
		}
		o.m.Hurt(1, behavior.ID(p.entity.UniqueID()), mob.CauseEntityAttack, 1)
		if p.tickStation(); !p.window.open || o.trades.player != p {
			t.Error("the window closed when the villager was hit")
		}
		if p.openTrade(r, o) {
			t.Error("the window opened a second time")
		}
	})
}

// TestTraderLevelUp gives a villager the regeneration of a new tier once its window is closed.
func TestTraderLevelUp(t *testing.T) {
	p, d, o := tradeScene(t)
	runIn(t, d, func(r *world.Region) {
		o.trades.player, o.trades.levelTimer = p, 1
		p.window.open, p.window.kind, p.window.trader = true, ContainerTrade, o
		if o.tickTrades(r); o.trades.levelTimer != 1 {
			t.Error("the reward came with the window open")
		}
		o.trades.player = nil
		o.tickTrades(r)
	})
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(*world.Region) bool { return o.m.HasEffect(int(EffectRegeneration)) })
}

// TestClickWakesVillager clicks a sleeping villager: it is asked to get up and does not trade.
func TestClickWakesVillager(t *testing.T) {
	p, d, o := tradeScene(t)
	runIn(t, d, func(r *world.Region) {
		o.m.SetFlag(behavior.FlagSleeping, true)
		p.mobInteractions(r, o)
		if p.window.open || !o.m.Flag(behavior.FlagWantsToWake) {
			t.Errorf("window %v, asked to wake %v", p.window.open, o.m.Flag(behavior.FlagWantsToWake))
		}
	})
}

// TestLooksAtTrader turns a player to a villager's face and away from it.
func TestLooksAtTrader(t *testing.T) {
	p, d, o := tradeScene(t)
	runIn(t, d, func(r *world.Region) {
		id := behavior.ID(p.entity.UniqueID())
		face := o.m.AttachPos(1)
		p.LookAt(mgl32.Vec3{face.X, face.Y + 0.343, face.Z})
		if !o.m.LooksAtMe(id) {
			t.Error("the player looks at the villager's face, not seen")
		}
		p.LookAt(p.entity.Position().Add(mgl32.Vec3{5, 0, 0}))
		if o.m.LooksAtMe(id) {
			t.Error("the player looks away, taken as looking")
		}
	})
}
