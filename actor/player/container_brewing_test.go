package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/world"
)

// TestBrewMarksPotion checks that a brewed potion is marked as one and loses its name, and that a
// bottle the ingredient does nothing to stays as it is.
func TestBrewMarksPotion(t *testing.T) {
	t.Parallel()
	const awkward = 4
	p, d := machineWorldOf(t, func(*Setup) {})
	freeze(d)
	pos := cube.Pos{4, 1, 4}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, pos, blockname.BrewingStand, nil)
		stand := p.s.chestAt(r, pos)
		inv := stand.Inventory(r)
		inv.SetItem(container.BrewIngredient, p.s.freshStack(ItemStack{Name: blockname.NetherWart, Count: 1}))
		inv.SetItem(container.BrewFuel, p.s.freshStack(ItemStack{Name: itemname.BlazePowder, Count: 1}))
		inv.SetItem(container.BrewBottleA, p.s.freshStack(ItemStack{Name: itemname.Potion, Count: 1}.WithName("Fizz")))
		inv.SetItem(container.BrewBottleC, p.s.freshStack(ItemStack{Name: itemname.Potion, Meta: awkward, Count: 1}))
		for range container.BrewTicks + 1 {
			stand.tickBrewing(r, pos)
		}
		brewed, kept := stand.items[container.BrewBottleA], stand.items[container.BrewBottleC]
		if brewed.Meta != awkward || brewed.Tag[container.JustBrewedTag] != uint8(1) || brewed.CustomName() != "" {
			t.Errorf("brewed potion is %+v", brewed)
		}
		if _, marked := kept.Tag[container.JustBrewedTag]; marked {
			t.Errorf("a potion nothing was brewed of is marked: %+v", kept)
		}
	})
}
