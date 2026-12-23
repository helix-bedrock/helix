package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestFortuneAndAquaAffinity: a diamond ore broken with a diamond pickaxe drops one
// diamond; Fortune III adds max(0, random 0..4 - 1), 1.2 on average, so 2.2. Aqua Affinity
// on the helmet lifts the under-water slowdown.
func TestFortuneAndAquaAffinity(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	pick := ItemStack{Name: "minecraft:diamond_pickaxe", Count: 1}
	pos := cube.Pos{6, -1, 6}
	// The mean of 3000 is 0.02 off as a rule, so the bounds of 0.2 are out of chance's reach.
	const breaks = 3000
	avg := func(held ItemStack) float32 {
		p.inventory.main[p.inventory.held] = held
		var n int
		runIn(t, d, func(r *world.Region) {
			for range breaks {
				setNamed(t, p, r, pos, "minecraft:diamond_ore", nil)
				b, _ := r.Block(pos, 0)
				drops, _ := p.blockDrops(r, pos, b)
				for _, dr := range drops {
					if dr.Stack.Name == "minecraft:diamond" {
						n += int(dr.Stack.Count)
					}
				}
			}
		})
		return float32(n) / breaks
	}
	if plain, f3 := avg(pick), avg(pick.WithEnchant(enchantFortune, 3)); plain != 1 || f3 < 2 || f3 > 2.4 {
		t.Errorf("diamonds a break: plain %v, Fortune III %v (want 1 and about 2.2)", plain, f3)
	}
	p.inventory.armor[0] = ItemStack{Name: "minecraft:turtle_helmet", Count: 1}.WithEnchant(EnchantAquaAffinity, 1)
	if !p.s.game.underwaterHelmet(p) {
		t.Error("Aqua Affinity helmet does not lift the under-water slowdown")
	}
}
