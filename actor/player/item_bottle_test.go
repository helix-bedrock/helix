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
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.GlassBottle, Count: 1, netID: 4}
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
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.GlassBottle, Count: 1, netID: 5}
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
