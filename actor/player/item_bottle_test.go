package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// TestGlassBottleFills checks a glass bottle used on still water gives a water bottle and
// leaves the water, and that a dragon's breath cloud over the click point gives dragon's
// breath first and shrinks by half a block for each bottle.
func TestGlassBottleFills(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.flush = func() {} // no client to flush to
	p.reachScale = 1
	water, ok := p.s.reg.Blocks.Block(blockname.Water)
	if !ok {
		t.Fatal("no water block")
	}
	at := cube.Pos{4, -1, 6}
	click := mgl32.Vec3{0.5, 1, 0.5}
	onRegion(d, func(r *world.Region) {
		r.SetBlock(at, 0, water)
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.GlassBottle, Count: 1, NetID: 4}
		if !p.fillBottle(r, at, click) {
			t.Error("water filled nothing")
			return
		}
		if b, _ := r.Block(at, 0); b != water {
			t.Error("the water was taken")
		}
		if h := p.inventory.Held(); h.Name != itemname.Potion || h.Meta != 0 {
			t.Errorf("held %v:%d, want a water bottle in place of the last bottle", h.Name, h.Meta)
		}
	})
	var cloud *AreaEffectCloud
	onRegion(d, func(r *world.Region) {
		spec := CloudSpec{Duration: 2400, Radius: 3, Particle: projectile.CloudParticle(dragonBreathName)}
		cloud = p.s.SpawnCloud(r.Dimension(), mgl32.Vec3{4.5, -1, 6.5}, dragonBreathPotion, spec, nil)
	})
	waitRegion(t, d, func(*world.Region) bool { return cloud.spawnTick > 0 })
	onRegion(d, func(r *world.Region) {
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.GlassBottle, Count: 1, NetID: 5}
		before := cloud.currentRadius(r.CurrentTick() - cloud.spawnTick)
		if !p.fillBottle(r, at, click) {
			t.Error("the cloud filled nothing")
			return
		}
		if h := p.inventory.Held(); h.Name != itemname.DragonBreath {
			t.Errorf("held %v, want dragon's breath", h.Name)
		}
		if cloud.pickupCount != 1 || cloud.currentRadius(r.CurrentTick()-cloud.spawnTick) != before-0.5 {
			t.Errorf("pickups %d, radius %v from %v", cloud.pickupCount, cloud.currentRadius(r.CurrentTick()-cloud.spawnTick), before)
		}
	})
}

// TestWaterBottleMakesMud checks that a water bottle of any kind turns dirt, coarse dirt and
// rooted dirt into mud and is left empty, that another potion or block changes nothing, and that
// a creative player keeps the full bottle and gets the empty one.
func TestWaterBottleMakesMud(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.flush = func() {} // no client to flush to
	p.reachScale = 1
	at := cube.Pos{4, -1, 6}
	pour := func(r *world.Region, block string, held ItemStack) bool {
		id, ok := p.s.reg.Blocks.Block(block)
		if !ok {
			t.Fatalf("no block %s", block)
		}
		r.SetBlock(at, 0, id)
		p.inventory.main = [len(p.inventory.main)]ItemStack{}
		p.inventory.main[p.inventory.held] = held
		poured := p.pourBottle(&itemUseOn{r: r, clicked: at, held: held})
		b, _ := r.Block(at, 0)
		if mud := p.s.reg.Blocks.Name(b) == blockname.Mud; mud != poured {
			t.Errorf("%s on %s: poured %v, mud %v", held.Name, block, poured, mud)
		}
		return poured
	}
	onRegion(d, func(r *world.Region) {
		water := ItemStack{Name: itemname.Potion, Count: 1}
		for _, block := range []string{blockname.Dirt, blockname.CoarseDirt, blockname.DirtWithRoots} {
			for _, name := range potionItemsByType {
				if !pour(r, block, ItemStack{Name: name, Count: 1}) || p.inventory.Held().Name != itemname.GlassBottle {
					t.Errorf("%s on %s: holds %+v", name, block, p.inventory.Held())
				}
			}
		}
		for _, block := range []string{blockname.GrassBlock, blockname.Podzol, blockname.Farmland} {
			if pour(r, block, water) {
				t.Errorf("poured on %s", block)
			}
		}
		if pour(r, blockname.Dirt, ItemStack{Name: itemname.Potion, Meta: 5, Count: 1}) {
			t.Error("poured another potion")
		}
		p.abilities.SetGameMode(GameModeCreative, GameModeCreative)
		if !pour(r, blockname.Dirt, water) || p.inventory.Held().Name != itemname.Potion || p.inventory.main[1].Name != itemname.GlassBottle {
			t.Errorf("creative: %+v, %+v", p.inventory.Held(), p.inventory.main[1])
		}
	})
}
