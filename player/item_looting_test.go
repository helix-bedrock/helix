package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
)

// killDrops kills n cows at once with held and averages the leather and beef they drop.
func killDrops(t *testing.T, p *Player, d *world.Dimension, held ItemStack, n int) (leather, beef float32) {
	t.Helper()
	cows := make([]*Mob, 0, n)
	onRegion(d, func(*world.Region) {
		p.inventory.main[p.inventory.held] = held
		for i := range n {
			if o, ok := p.s.SpawnMobEvent(d, "minecraft:cow", mgl32.Vec3{float32(1 + i%14), -1, float32(1 + i/14%3*4)}, 0, ""); ok {
				cows = append(cows, o)
			}
		}
	})
	w := 0
	waitRegion(t, d, func(*world.Region) bool { w++; return w > 2 })
	runIn(t, d, func(*world.Region) {
		for _, o := range cows {
			o.m.SetHealth(1)
			p.attackMob(o)
		}
	})
	w = 0
	waitRegion(t, d, func(*world.Region) bool { w++; return w > 22 })
	onRegion(d, func(r *world.Region) {
		for _, e := range r.AppendEntities(nil) {
			if it, ok := e.Owner().(*ItemActor); ok {
				switch it.stack.Name {
				case "minecraft:leather":
					leather += float32(it.stack.Count)
				case "minecraft:beef", "minecraft:cooked_beef":
					beef += float32(it.stack.Count)
				}
				e.Remove()
			}
		}
		for i := range p.inventory.main {
			if i == int(p.inventory.held) {
				continue
			}
			switch s := &p.inventory.main[i]; s.Name {
			case "minecraft:leather":
				leather += float32(s.Count)
				*s = ItemStack{}
			case "minecraft:beef", "minecraft:cooked_beef":
				beef += float32(s.Count)
				*s = ItemStack{}
			}
		}
	})
	return leather / float32(n), beef / float32(n)
}

// TestLooting kills 240 cows with and without Looting III. A cow drops 0 to 2 leather and
// 1 to 3 beef (averages 1 and 2); Looting adds round(random 0..1 x level) of each, 1.5 on
// average at level III. The mean of so many is 0.08 off as a rule, of 40 it was 0.2, which
// went past the bounds of 0.45 in one run of 20.
func TestLooting(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	var err error
	if p.s.entityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	sword := ItemStack{Name: "minecraft:iron_sword", Count: 1}
	const cows = 240
	l0, b0 := killDrops(t, p, d, sword, cows)
	l3, b3 := killDrops(t, p, d, sword.WithEnchant(enchantLooting, 3), cows)
	near := func(got, want float32) bool { return got > want-0.45 && got < want+0.45 }
	if !near(l0, 1) || !near(b0, 2) || !near(l3, 2.5) || !near(b3, 3.5) {
		t.Errorf("average drops: plain leather %.2f beef %.2f, Looting III leather %.2f beef %.2f", l0, b0, l3, b3)
	}
}
