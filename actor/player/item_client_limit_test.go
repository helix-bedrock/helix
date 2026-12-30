package player

import (
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"
)

// oversized is a stick whose lore is more data than a client may be sent.
func oversized() ItemStack {
	const line = 1<<15 - 1 // the longest NBT string
	var lore []any
	for left := item.ClientDataLimit + 1; left > 0; left -= line {
		lore = append(lore, strings.Repeat("a", min(left, line)))
	}
	return ItemStack{Name: itemname.Stick, Count: 1, NetID: 9, Tag: map[string]any{nbtkey.Display: map[string]any{nbtkey.Lore: lore}}}
}

// TestOversizedHeldItem holds a too large item in the main hand and the offhand: the
// inventory a joining client is sent, what others see in its hands and the item dropped on
// the ground are all the item without its data, and the player's stack keeps it.
func TestOversizedHeldItem(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	big := oversized()
	p.inventory.main[p.inventory.held] = big
	p.inventory.offhand[0] = big
	var sent []packet.Packet
	p.unsent = func(pk packet.Packet) { sent = append(sent, pk) }
	p.sendInventory()

	checked := 0
	noData := func(what string, it protocol.ItemInstance) {
		t.Helper()
		checked++
		if it.Stack.NetworkID == 0 || it.Stack.Count != uint16(big.Count) {
			t.Errorf("%s: not the same item: %+v", what, it.Stack.ItemType)
		}
		if it.Stack.NBTData != nil {
			t.Errorf("%s: sent with its data", what)
		}
	}
	for _, pk := range sent {
		if c, ok := pk.(*packet.InventoryContent); ok && c.WindowID == protocol.WindowIDInventory {
			noData("joining client's main hand", c.Content[p.inventory.held])
		}
	}
	if checked == 0 {
		t.Fatal("no inventory was sent")
	}
	noData("offhand others see", p.offhandEquipment().NewItem)
	noData("main hand others see", big.NetworkShown(p.s.reg))

	runIn(t, d, func(r *world.Region) {
		it := p.s.newItem(big, mgl32.Vec3{}, dropPickupDelay, dropThrowTime)
		e := it.enter(r, mgl32.Vec3{4, 2, 4}, world.Rotation{})
		r.Add(e)
		add, _ := it.addPacket(e, it.viewFor(e)).(*packet.AddItemActor)
		if add == nil {
			t.Fatal("no AddItemActor for the dropped item")
		}
		noData("dropped item", add.Item)
		if len(it.stack.Tag) == 0 {
			t.Error("the dropped item lost its data")
		}
	})
	if len(p.inventory.main[p.inventory.held].Tag) == 0 {
		t.Error("the held stack lost its data")
	}
}
