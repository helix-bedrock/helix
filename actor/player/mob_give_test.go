package player

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// TestGiveAllayItem gives an allay one of a stack of diamonds, which makes the player its owner, tries to
// give it another, and takes the diamond back with an empty hand.
func TestGiveAllayItem(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.gameMode = GameModeSurvival
	o := spawnSettled(t, p, d, entityname.Allay)
	use := func(held ItemStack) {
		p.inventory.main[p.inventory.held] = held
		tx := &protocol.UseItemOnEntityTransactionData{HotBarSlot: int32(p.inventory.held)}
		if it, ok := p.s.reg.Items.ByName(held.Name); ok {
			tx.HeldItem.Stack.NetworkID = int32(it.ID)
		}
		p.interactMob(o, tx)
	}
	runIn(t, d, func(*world.Region) {
		for range 2 {
			use(ItemStack{Name: itemname.Diamond, Count: 3})
			if has := o.items.stacks[mob.EquipMainhand]; has.Name != itemname.Diamond || has.Count != 1 {
				t.Errorf("the allay holds %v", has)
			}
		}
		if n := p.inventory.Held().Count; n != 3 {
			t.Errorf("an allay with a full hand took one: %d left", n)
		}
		if o.m.Owner() != behavior.ID(p.uniqueID) || !o.m.Flag(behavior.FlagUsingItem) {
			t.Error("the allay does not follow the player who gave it an item")
		}
		use(ItemStack{})
		if !o.items.stacks[mob.EquipMainhand].Empty() || o.m.Owner() != behavior.NoID || o.m.Flag(behavior.FlagUsingItem) {
			t.Error("the allay still holds the item or follows the player")
		}
		if p.inventory.Held().Name != itemname.Diamond {
			t.Errorf("the player holds %v, not the diamond", p.inventory.Held())
		}
	})
}
