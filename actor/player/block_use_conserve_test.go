package player

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// usesScene is players using items on two cauldrons, a composter, a cake, a candle and a bee nest.
type usesScene struct {
	players []*Player
	rng     *rand.Rand
	dropped map[string]int
	// bees are the unique IDs of the bees that came out of the nest.
	bees map[int64]bool
}

// The places of the blocks of a usesScene.
var (
	usesCauldrons = [...]cube.Pos{{2, 1, 3}, {3, 1, 3}}
	usesComposter = cube.Pos{4, 1, 3}
	usesCake      = cube.Pos{5, 1, 3}
	usesCandle    = cube.Pos{2, 1, 6}
	usesNest      = cube.Pos{5, 1, 7}
)

// usesItems are the items of the players of a usesScene.
func usesItems() []ItemStack {
	colour := map[string]any{item.CustomColorTag: int32(77)}
	return []ItemStack{
		{Name: itemname.Bucket, Count: 9}, {Name: itemname.WaterBucket, Count: 1}, {Name: itemname.WaterBucket, Count: 1}, {Name: itemname.LavaBucket, Count: 1}, {Name: itemname.PowderSnowBucket, Count: 1},
		{Name: itemname.GlassBottle, Count: 20}, {Name: itemname.Potion, Count: 1}, {Name: itemname.Potion, Meta: 7, Count: 1}, {Name: nameSplashPotion, Meta: 7, Count: 1},
		{Name: itemname.Arrow, Count: 64}, {Name: itemname.RedDye, Count: 5}, {Name: itemname.LeatherHelmet, Count: 1, Tag: colour}, {Name: itemname.IronBoots, Count: 1},
		{Name: itemname.Banner, Count: 3}, {Name: blockname.RedShulkerBox, Count: 1}, {Name: itemname.WheatSeeds, Count: 30}, {Name: blockname.RedCandle, Count: 12}, {Name: itemname.Shears, Count: 1},
	}
}

// kindOf is what an item counts as: using it on these blocks may change it into another of the same kind only.
func (s *usesScene) kindOf(it ItemStack) string {
	switch it.Name {
	case itemname.Bucket, itemname.WaterBucket, itemname.LavaBucket, itemname.PowderSnowBucket:
		return "bucket"
	case itemname.GlassBottle, itemname.Potion, nameSplashPotion, nameLingeringPotion, itemname.HoneyBottle:
		return "bottle"
	case blockname.RedShulkerBox, blockname.UndyedShulkerBox:
		return "box"
	case itemname.Arrow, itemname.RedDye, itemname.LeatherHelmet, itemname.IronBoots, itemname.Banner, itemname.WheatSeeds, blockname.RedCandle, itemname.Honeycomb, itemname.BoneMeal:
		return it.Name
	}
	return ""
}

// blockState is an integer state of the block at pos, 0 when that is not of the named kind.
func (s *usesScene) blockState(r *world.Region, pos cube.Pos, name, state string) int {
	blocks := s.players[0].s.reg.Blocks
	b, _ := r.Block(pos, 0)
	if blocks.Name(b) != name {
		return 0
	}
	v, _ := blocks.States(b)[state].(int32)
	return int(v)
}

// total counts the items by kind, with the candles that stand and are on the cake.
func (s *usesScene) total(r *world.Region) map[string]int {
	n := map[string]int{}
	for k, v := range s.dropped {
		n[k] += v
	}
	for _, p := range s.players {
		for _, l := range [][]ItemStack{p.inventory.main[:], p.inventory.ui[:], p.inventory.offhand[:]} {
			for _, it := range l {
				if k := s.kindOf(it); k != "" {
					n[k] += int(it.Count)
				}
			}
		}
	}
	blocks := s.players[0].s.reg.Blocks
	if b, _ := r.Block(usesCandle, 0); blocks.Name(b) == blockname.RedCandle {
		n[blockname.RedCandle] += 1 + s.blockState(r, usesCandle, blockname.RedCandle, statename.Candles)
	}
	if b, _ := r.Block(usesCake, 0); blockfamily.CandleCake.Has(blocks.Name(b)) {
		n[blockname.RedCandle]++
	}
	return n
}

// TestBlockUsesConserve has two players use items on cauldrons, a composter, a cake with a candle, a candle and a
// bee nest, and checks after every click that containers of liquid, arrows, armour, banners and candles are as many
// as before, that dye, seeds, honeycomb and bone meal change only as the block does, and that every bee is one bee.
func TestBlockUsesConserve(t *testing.T) {
	var s *usesScene
	p, d := machineWorldOf(t, func(st *Setup) {
		_ = OnItemSpawn(st, func(e *ItemSpawnEvent) {
			if s != nil {
				if k := s.kindOf(e.Item.stack); k != "" {
					s.dropped[k] += int(e.Item.stack.Count)
				}
				e.Cancel()
			}
		}, Normal)
		_ = OnMobSpawn(st, func(e *MobSpawnEvent) {
			if s != nil && e.Mob.m.Type() == entityname.Bee {
				if id := int64(e.Mob.m.ID()); s.bees[id] {
					t.Errorf("two bees have the ID %d", id)
				} else {
					s.bees[id] = true
				}
			}
		}, Normal)
	})
	freeze(d)
	p.s.setUpMobs()
	p.s.farm = farm.NewTicker(p.s.reg, nil, nil)
	p.s.rules().DoMobSpawning = true
	q := &Player{s: p.s, abilities: DefaultAbilities(), attributes: DefaultAttributes(), runtimeID: 1 << 30}
	q.entity = d.NewEntity(world.EntityConfig{UniqueID: 1 << 30, RuntimeID: 1 << 30, Pos: mgl32.Vec3{4, 0, 5}})
	d.Add(q.entity)
	waitRegion(t, d, func(r *world.Region) bool { return q.entity.Region() == r })
	changed := map[string]int{}
	for seed := range conserveSeeds {
		runIn(t, d, func(r *world.Region) {
			s = &usesScene{players: []*Player{p, q}, rng: rand.New(rand.NewPCG(uint64(seed), 17)), dropped: map[string]int{}, bees: map[int64]bool{}} //nolint:gosec // a test's dice
			p.s.game.sys.DropItem = func(_ *Player, it ItemStack, _ DropWay) bool {
				if k := s.kindOf(it); k != "" {
					s.dropped[k] += int(it.Count)
				}
				return true
			}
			for _, v := range s.players {
				v.reachScale, v.gameMode, v.inventory = 1, GameModeSurvival, playerItems{}
				v.flush, v.unsent = func() {}, func(packet.Packet) {}
				v.rng = s.rng
				kinds := usesItems()
				for i := range v.inventory.main {
					v.inventory.main[i] = p.s.freshStack(kinds[s.rng.IntN(len(kinds))])
				}
			}
			for _, at := range usesCauldrons {
				setNamed(t, p, r, at, blockname.Cauldron, nil)
			}
			setNamed(t, p, r, usesComposter, blockname.Composter, map[string]any{statename.ComposterFillLevel: int32(farm.ComposterFull)})
			setNamed(t, p, r, usesNest.Side(cube.FaceDown), blockname.Bedrock, nil)
			setNamed(t, p, r, usesCandle, blockname.RedCandle, nil)
			targets := []cube.Pos{usesCauldrons[0], usesCauldrons[0], usesCauldrons[1], usesComposter, usesCake, usesCandle, usesNest}
			for i := range conserveSteps {
				v := s.players[s.rng.IntN(len(s.players))]
				at := targets[s.rng.IntN(len(targets))]
				v.inventory.held = uint8(s.rng.IntN(hotbarSize)) //nolint:gosec // a hotbar slot
				v.attributes.set(attrHunger, 5)
				if s.rng.IntN(8) == 0 {
					j := s.rng.IntN(inventorySize)
					inv := &v.inventory.main
					inv[j], inv[v.inventory.held] = inv[v.inventory.held], inv[j]
				}
				if at == usesNest {
					setNamed(t, p, r, usesNest, blockname.Air, nil)
					setNamed(t, p, r, usesNest, blockname.BeeNest, map[string]any{statename.HoneyLevel: int32(hiveHoneyMax)})
				}
				if b, _ := r.Block(usesCake, 0); b == p.s.reg.Blocks.Air() {
					setNamed(t, p, r, usesCake, blockname.Cake, nil)
				}
				if s.blockState(r, usesComposter, blockname.Composter, statename.ComposterFillLevel) == farm.ComposterReady {
					setNamed(t, p, r, usesComposter, blockname.Composter, map[string]any{statename.ComposterFillLevel: int32(farm.ComposterFull)})
				}
				was, full := s.total(r), s.blockState(r, usesComposter, blockname.Composter, statename.ComposterFillLevel) == farm.ComposterFull
				held := v.Held()
				took := v.useItemOn(at, int32(cube.FaceUp), mgl32.Vec3{0.5, 0.5, 0.5}, true)
				now := s.total(r)
				b, _ := r.Block(at, 0)
				step := fmt.Sprintf("seed %d step %d: %s %d on %s, taken %v", seed, i, held.Name, held.Meta, p.s.reg.Blocks.Name(b), took)
				for k := range now {
					diff := now[k] - was[k]
					want := diff == 0
					switch k {
					case itemname.RedDye, itemname.WheatSeeds:
						want = diff == 0 || diff == -1 && held.Name == k
					case itemname.Honeycomb:
						want = diff == 0 || diff == hiveCombs && at == usesNest && held.Name == itemname.Shears
					case itemname.BoneMeal:
						want = diff == 0 || diff == 1 && full && at == usesComposter
					}
					if !want {
						t.Errorf("%s: %s changed by %d", step, k, diff)
					}
					if diff != 0 {
						changed[k]++
					}
				}
				if t.Failed() {
					return
				}
			}
		})
		if t.Failed() {
			return
		}
	}
	for _, k := range []string{itemname.RedDye, itemname.WheatSeeds, itemname.Honeycomb, itemname.BoneMeal} {
		if changed[k] == 0 {
			t.Errorf("no click changed %s: the test uses its block too little", k)
		}
	}
}

// TestHiveCopyBees places a hive item with a bee twice, as a creative player does, and checks that the two bees that
// come out are two entities.
func TestHiveCopyBees(t *testing.T) {
	seen := map[int64]int{}
	p, d := machineWorldOf(t, func(st *Setup) {
		_ = OnMobSpawn(st, func(e *MobSpawnEvent) { seen[int64(e.Mob.m.ID())]++ }, Normal)
	})
	freeze(d)
	p.s.setUpMobs()
	runIn(t, d, func(r *world.Region) {
		bee, ok := p.s.newMob(entityname.Bee, mgl32.Vec3{3, 2, 3}, 0, 0, "")
		if !ok || !bee.spawn(r, SpawnCommand) {
			t.Fatal("no bee")
		}
		clear(seen)
		at := cube.Pos{3, 1, 3}
		setNamed(t, p, r, at, blockname.Beehive, nil)
		h, _ := BeehiveAt(r, at)
		h.SetSpawnBees(false)
		if !h.admit(r, at, bee) {
			t.Fatal("the bee did not go in")
		}
		b, _ := r.Block(at, 0)
		item, _ := p.s.hiveItem(r, at, b)
		for _, to := range []cube.Pos{{6, 1, 3}, {9, 1, 3}} {
			setNamed(t, p, r, to, blockname.Beehive, nil)
			p.s.hiveFromItem(r, to, item.Tag)
			c, _ := BeehiveAt(r, to)
			c.evictAll(r, to, true)
		}
	})
	if len(seen) != 2 {
		t.Errorf("bees came out with these IDs, by how many had each: %v, want two IDs", seen)
	}
}
