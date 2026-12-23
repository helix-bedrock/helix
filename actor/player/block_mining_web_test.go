package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// A sword is the right tool for a cobweb: the block's tag says so, not its name.
func TestSwordHarvestsWeb(t *testing.T) {
	m, err := loadMining()
	if err != nil {
		t.Fatal(err)
	}
	for item, want := range map[string]bool{itemname.WoodenSword: true, itemname.WoodenPickaxe: false} {
		b := BreakInfo{Name: blockname.Web, Item: ItemStack{Name: item, Count: 1}}
		m.toolSpeed(&b)
		if b.Harvest != want {
			t.Errorf("%s harvests a cobweb: %v, want %v", item, b.Harvest, want)
		}
	}
}
