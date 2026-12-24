package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestBookMinesPlain checks the enchantments of an enchanted book in the hand change nothing in what a block drops,
// and a hive broken with it keeps nothing in its item.
func TestBookMinesPlain(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at := cube.Pos{4, 1, 4}
	runIn(t, d, func(r *world.Region) {
		setNamed(t, p, r, at, blockname.BeeNest, map[string]any{"honey_level": int32(3)})
		nest, _ := r.Block(at, 0)
		for name, counts := range map[string]bool{itemname.EnchantedBook: false, itemname.DiamondPickaxe: true} {
			held := ItemStack{Name: name, Count: 1}.WithEnchant(item.EnchantSilkTouch, 1).WithEnchant(item.EnchantFortune, 3)
			p.inventory.main[p.inventory.held] = held
			if c := p.breakContext(r, at); c.Silk != counts || (c.Fortune > 0) != counts {
				t.Errorf("%s: Silk Touch %v, Fortune %d", name, c.Silk, c.Fortune)
			}
			items := p.hiveSilkDrops(r, at, nest, []ItemStack{{Name: blockname.BeeNest, Count: 1}})
			if (items[0].Tag != nil) != counts {
				t.Errorf("%s: the hive's item keeps %v", name, items[0].Tag)
			}
		}
	})
}
