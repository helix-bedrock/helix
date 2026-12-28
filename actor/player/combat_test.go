package player

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/protocol"
)

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 0.0001 }

// TestArmorShown notices a change of what is worn, and puts each piece in its place.
func TestArmorShown(t *testing.T) {
	p := testPlayer(t)
	if p.armorChanged() {
		t.Fatal("nothing worn, yet changed")
	}
	p.inventory.armor[0] = ItemStack{Name: "minecraft:diamond_helmet", Count: 1, NetID: 7}
	p.inventory.armor[3] = ItemStack{Name: "minecraft:diamond_boots", Count: 1, NetID: 8}
	if !p.armorChanged() {
		t.Fatal("armour put on, not noticed")
	}
	pk := p.armorEquipment()
	if pk.Helmet.Stack.Count != 1 || pk.Boots.Stack.Count != 1 || pk.Chestplate.Stack.Count != 0 || pk.Leggings.Stack.Count != 0 {
		t.Errorf("packet = %+v", pk)
	}
	p.showArmor()
	if p.armorChanged() {
		t.Error("shown, still changed")
	}
	p.inventory.armor[0] = ItemStack{}
	if !p.armorChanged() {
		t.Error("armour taken off, not noticed")
	}
}

// TestOffhandShown notices a new item and a new count, and sends BDS's window.
func TestOffhandShown(t *testing.T) {
	p := testPlayer(t)
	if p.offhandChanged() {
		t.Fatal("nothing held, yet changed")
	}
	p.inventory.offhand[0] = ItemStack{Name: "minecraft:totem_of_undying", Count: 1, NetID: 9}
	if !p.offhandChanged() {
		t.Fatal("new item not noticed")
	}
	pk := p.offhandEquipment()
	if pk.WindowID != protocol.WindowIDOffHand || pk.InventorySlot != 0 || pk.HotBarSlot != 0 || pk.NewItem.Stack.Count != 1 {
		t.Errorf("packet = %+v", pk)
	}
	p.showOffhand()
	if p.offhandChanged() {
		t.Error("shown, still changed")
	}
	p.inventory.offhand[0].Count = 2
	if !p.offhandChanged() {
		t.Error("new count not noticed")
	}
}

// TestShieldRaise lifts a shield by BDS's rule: it blocks in the tick it goes up and once it
// has been up long enough, not while swinging or on cooldown, and starts over when it comes
// down. So a shield held up through its cooldown blocks the hit of the cooldown's last tick.
func TestShieldRaise(t *testing.T) {
	p := testPlayer(t)
	p.s.game = &gameplay{gameTables: &gameTables{}, tuning: plugin.Value(vanillaTuning(exhaustionValues{}))}
	p.s.game.sys.ShieldUp = vanillaShieldUp
	p.attributes = DefaultAttributes()
	p.inventory.offhand[0] = ItemStack{Name: itemname.Shield, Count: 1, NetID: 3}
	p.move.flags = 1 << MoveSneaking
	if got := p.blocksAfter(shieldRaiseTicks); got != 1 {
		t.Errorf("first blocks after %d ticks", got)
	}
	if got := p.blocksAfter(shieldRaiseTicks); got != shieldRaiseTicks+1 {
		t.Errorf("raised after %d ticks", got)
	}
	p.move.flags = 0
	p.tickShield()
	if p.Blocking() {
		t.Error("still up after standing up")
	}
	p.move.flags = 1 << MoveSneaking
	p.shield.Cooldown = 3
	p.tickShield()
	if p.shield.Up() {
		t.Error("up during its cooldown")
	}
	if got := p.blocksAfter(shieldRaiseTicks); got != 2 {
		t.Errorf("a cooldown of 3 ticks ends after %d more ticks", got)
	}
	if got := p.blocksAfter(shieldRaiseTicks); got != shieldRaiseTicks+1 {
		t.Errorf("raised %d ticks after its cooldown", got)
	}
	p.shield.StartSwing(p.swingLength())
	p.tickShield()
	if p.shield.Up() {
		t.Error("up during a swing")
	}
	p.inventory.offhand[0] = ItemStack{}
	p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.Shield, Count: 1, NetID: 4}
	if p.heldShield() != &p.inventory.main[p.inventory.held] {
		t.Error("a held shield is not found")
	}
}

// blocksAfter counts the ticks until the player blocks, up to limit+2.
func (p *Player) blocksAfter(limit int) int {
	for i := 1; i <= limit+2; i++ {
		p.tickShield()
		if p.Blocking() {
			return i
		}
	}
	return limit + 3
}

// TestShieldFlags keeps the shield's flags in the second set, where BDS's numbers put them.
func TestShieldFlags(t *testing.T) {
	p := testPlayer(t)
	p.shield.Raise(true)
	p.shield.Blocked = true
	want := int64(ownFlagsTwo | 1<<(protocol.EntityDataFlagBlocking-64) | 1<<(protocol.EntityDataFlagTransitionBlocking-64) | 1<<(protocol.EntityDataFlagBlockedUsingShield-64))
	if got := p.actorFlagsTwo(); got != want {
		t.Errorf("flags = %x, want %x", got, want)
	}
}
