package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
)

// A sword is the right tool for a cobweb: the block's tag says so, not its name.
func TestSwordHarvestsWeb(t *testing.T) {
	t.Parallel()
	_, host := playertest.OpenHost(t, func(*player.Setup) {})
	for item, want := range map[string]bool{itemname.WoodenSword: true, itemname.WoodenPickaxe: false} {
		b := player.BreakInfo{Name: blockname.Web, Item: player.ItemStack{Name: item, Count: 1}}
		host.Systems().ToolSpeed(&b)
		if b.Harvest != want {
			t.Errorf("%s harvests a cobweb: %v, want %v", item, b.Harvest, want)
		}
	}
}
