package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
)

// TestAdventureItemsStack puts stone that may be placed on or break something beside plain stone. As on
// BDS 1.26.70 each kind keeps to its own stack: together, one of the two would lose or gain the right.
func TestAdventureItemsStack(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	stone := ItemStack{Name: blockname.Stone, Count: 3}
	kinds := []ItemStack{stone, stone.WithCanPlaceOn([]string{blockname.Dirt}), stone.WithCanDestroy([]string{blockname.Dirt}), stone.WithCanPlaceOn([]string{blockname.Sand})}
	runIn(t, d, func(*world.Region) {
		inv := p.Inventory()
		inv.Clear()
		for range 2 {
			for _, it := range kinds {
				if left := inv.AddItem(it); !left.Empty() {
					t.Fatalf("%v did not fit", it)
				}
			}
		}
		for i, it := range kinds {
			got := inv.Item(i)
			if got.Count != 2*it.Count || !got.stacksWith(it) {
				t.Errorf("slot %d holds %d of %v, may be placed on %v, break %v", i, got.Count, got.Name, got.CanPlaceOn(), got.CanDestroy())
			}
		}
	})
}
