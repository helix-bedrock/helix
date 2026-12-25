package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"
)

// BenchmarkChestSignal is what a minecart with a chest pays every tick for how full it is: it
// allocates nothing.
func BenchmarkChestSignal(b *testing.B) {
	c := &Chest{s: &Host{reg: &registry.Registry{Items: &registry.Items{}}}}
	for i := range c.items {
		c.items[i] = ItemStack{Name: itemname.Emerald, Count: 5}
	}
	c.ownInventory()
	b.ReportAllocs()
	for b.Loop() {
		c.ComparatorSignal(nil, cube.Pos{})
	}
}
