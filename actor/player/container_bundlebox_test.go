package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
)

// TestBundleRefusesEveryShulkerBox checks a bundle against BDS 1.26.70: a shulker box of any
// colour, undyed too, does not go in, while dirt and another bundle do.
func TestBundleRefusesEveryShulkerBox(t *testing.T) {
	t.Parallel()
	reg := testPlayer(t).s.reg
	bundle, ok := reg.Items.ByName(itemname.Bundle)
	if !ok || bundle.Storage == nil {
		t.Fatal("no bundle rules")
	}
	for _, name := range []string{blockname.Dirt, itemname.Bundle} {
		if n := item.StoreLimit(reg, bundle.Storage, ItemStack{}, ItemStack{Name: name, Count: 1}, 0); n == 0 {
			t.Errorf("a bundle refuses %s", name)
		}
	}
	boxes := 0
	reg.Items.Each(func(it registry.ItemType) {
		if !blockfamily.ShulkerBox.Has(it.Name) {
			return
		}
		boxes++
		if n := item.StoreLimit(reg, bundle.Storage, ItemStack{}, ItemStack{Name: it.Name, Count: 1}, 0); n != 0 {
			t.Errorf("a bundle takes %d %s", n, it.Name)
		}
	})
	if boxes == 0 {
		t.Error("no shulker box items")
	}
}
