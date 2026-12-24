package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
)

// TestFireAspectLights is what lights blocks clicked with it on BDS 1.26.70: a Fire Aspect sword
// does, a Fire Aspect book does not.
func TestFireAspectLights(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{itemname.IronSword: true, itemname.EnchantedBook: false} {
		if got := ignitesCampfire(ItemStack{Name: name, Count: 1}.WithEnchant(item.EnchantFireAspect, 1)); got != want {
			t.Errorf("%s lights: %v", name, got)
		}
	}
}
