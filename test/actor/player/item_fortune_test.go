package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestFortuneAndAquaAffinity: a diamond ore broken with a diamond pickaxe drops one
// diamond; Fortune III adds max(0, random 0..4 - 1), 1.2 on average, so 2.2. Aqua Affinity
// on the helmet lifts the under-water slowdown.
func TestFortuneAndAquaAffinity(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	pick := player.ItemStack{Name: itemname.DiamondPickaxe, Count: 1}
	pos := cube.Pos{6, -1, 6}
	// The mean of 3000 is 0.02 off as a rule, so the bounds of 0.2 are out of chance's reach.
	const breaks = 3000
	avg := func(held player.ItemStack) float32 {
		var n int
		w.Run(func(r *world.Region) {
			p.Inventory().SetItem(p.HeldSlot(), held)
			for range breaks {
				w.Set(t, r, pos, blockname.DiamondOre, nil)
				b, _ := r.Block(pos, 0)
				for _, dr := range w.In.BlockDrops(r, pos, b) {
					if dr.Stack.Name == itemname.Diamond {
						n += int(dr.Stack.Count)
					}
				}
			}
		})
		return float32(n) / breaks
	}
	if plain, f3 := avg(pick), avg(pick.WithEnchant(w.EnchantID(t, enchantname.Fortune), 3)); plain != 1 || f3 < 2 || f3 > 2.4 {
		t.Errorf("diamonds a break: plain %v, Fortune III %v (want 1 and about 2.2)", plain, f3)
	}
	w.Run(func(*world.Region) {
		p.Armour().SetItem(0, player.ItemStack{Name: itemname.TurtleHelmet, Count: 1}.WithEnchant(player.EnchantAquaAffinity, 1))
		if !w.In.UnderwaterHelmet() {
			t.Error("Aqua Affinity helmet does not lift the under-water slowdown")
		}
	})
}
