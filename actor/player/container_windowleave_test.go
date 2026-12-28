package player

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix/game/container"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// stationScene is a player with a screen open at a block, one item in its UI slot.
type stationScene struct {
	kind   ContainerKind
	block  string
	window byte
	// container and slot name the UI slot.
	container, slot byte
}

// stationScenes are the screens that keep their items in the player's UI slots.
var stationScenes = []stationScene{
	{ContainerAnvil, "minecraft:anvil", protocol.ContainerTypeAnvil, protocol.ContainerAnvilInput, container.AnvilFirst},
	{ContainerGrindstone, "minecraft:grindstone", protocol.ContainerTypeGrindstone, protocol.ContainerGrindstoneInput, container.GrindstoneFirst},
	{ContainerEnchantingTable, "minecraft:enchanting_table", protocol.ContainerTypeEnchantment, protocol.ContainerEnchantingInput, enchantInputSlot},
	{ContainerCraftingTable, "minecraft:crafting_table", protocol.ContainerTypeWorkbench, protocol.ContainerCraftingInput, largeGridStart},
	{ContainerSmithingTable, "minecraft:smithing_table", protocol.ContainerTypeSmithingTable, protocol.ContainerSmithingTableInput, smithBaseSlot},
	{ContainerLoom, "minecraft:loom", protocol.ContainerTypeLoom, protocol.ContainerLoomInput, loomBannerSlot},
	{ContainerStonecutter, "minecraft:stonecutter_block", protocol.ContainerTypeStonecutter, protocol.ContainerStonecutterInput, stonecutterSlot},
	{ContainerCartography, "minecraft:cartography_table", protocol.ContainerTypeCartography, protocol.ContainerCartographyInput, cartographyInputSlot},
	{ContainerBeacon, "minecraft:beacon", protocol.ContainerTypeBeacon, protocol.ContainerBeaconPayment, container.BeaconPayment},
}

// open places the block at at and opens its screen with a diamond in the slot.
func (sc stationScene) open(t *testing.T, p *Player, r *world.Region, at cube.Pos) {
	t.Helper()
	setNamed(t, p, r, at, sc.block, nil)
	if !p.openStation(r, &BlockUse{Pos: at}, sc.kind, sc.window) {
		t.Fatalf("%s did not open", sc.block)
	}
	p.inventory.ui[sc.slot] = ItemStack{Name: "minecraft:diamond", Count: 3, NetID: 77}
}

// diamonds counts the diamonds the player has outside its UI slots.
func diamonds(p *Player) int {
	n := 0
	for _, s := range p.inventory.main {
		if s.Name == "minecraft:diamond" {
			n += int(s.Count)
		}
	}
	return n
}

// windowTicks runs the window checks n times, as n ticks do.
func windowTicks(p *Player, n int) {
	for range n {
		p.tickStation()
		p.tickUIReturn()
	}
}

// TestStationCloses checks every screen closes when its block goes or the player is too far,
// not before, and that its items come back whether or not the client puts them back.
func TestStationCloses(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.flush, p.rng = func() {}, rand.New(rand.NewPCG(1, 2))
	near, far := cube.Pos{4, 10, 5}, cube.Pos{4, 1 + chestViewRange, 5}
	onRegion(d, func(r *world.Region) {
		air := p.s.reg.Blocks.Air()
		for _, sc := range stationScenes {
			p.inventory.main = [inventorySize]ItemStack{}
			sc.open(t, p, r, near)
			windowTicks(p, 5)
			if !p.window.open || p.inventory.ui[sc.slot].Count != 3 {
				t.Errorf("%s closed with the player beside it", sc.block)
			}
			// The client left alone: the server returns the items.
			r.SetBlock(near, 0, air)
			windowTicks(p, 1)
			if p.window.open {
				t.Errorf("%s stayed open without its block", sc.block)
			}
			windowTicks(p, clientReturnTicks)
			if got := diamonds(p); got != 3 || !p.inventory.ui[sc.slot].Empty() {
				t.Errorf("%s gave back %d diamonds, slot %+v", sc.block, got, p.inventory.ui[sc.slot])
			}

			// The client puts them back itself, then answers.
			p.inventory.main = [inventorySize]ItemStack{}
			sc.open(t, p, r, far)
			windowTicks(p, 1)
			if p.window.open {
				t.Errorf("%s stayed open %d blocks away", sc.block, chestViewRange+1)
			}
			a := take(3, slotInfo(sc.container, sc.slot, 77), slotInfo(containerCombined, 2, 0))
			if resp := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: []protocol.StackRequestAction{a}}); resp.Status != protocol.ItemStackResponseStatusOK {
				t.Errorf("%s refused the client its items: %d", sc.block, resp.Status)
			}
			handleContainerClose(p, nil)
			windowTicks(p, clientReturnTicks)
			if got := diamonds(p); got != 3 || !p.inventory.ui[sc.slot].Empty() {
				t.Errorf("%s: the client took back %d diamonds", sc.block, got)
			}
			r.SetBlock(far, 0, air)
		}
	})
}

// TestClosedScreenLeavesNothing checks a client that closes a screen without taking its
// items gets them back, that its next screen cannot open before, and that a full inventory
// has them on the ground.
func TestClosedScreenLeavesNothing(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	p.flush, p.rng = func() {}, rand.New(rand.NewPCG(1, 2))
	at := cube.Pos{4, 2, 5}
	onRegion(d, func(r *world.Region) {
		sc := stationScenes[0]
		p.inventory.main = [inventorySize]ItemStack{}
		sc.open(t, p, r, at)
		handleContainerClose(p, nil)
		a := take(1, slotInfo(sc.container, sc.slot, 77), slotInfo(containerCombined, 2, 0))
		if resp := p.stackRequest(protocol.ItemStackRequest{RequestID: 1, Actions: []protocol.StackRequestAction{a}}); resp.Status == protocol.ItemStackResponseStatusOK {
			t.Error("a closed screen's slot could still be used")
		}
		stationScenes[3].open(t, p, r, at.Side(cube.FaceEast))
		if got := diamonds(p); got != 3 {
			t.Errorf("%d diamonds back when the next screen opened", got)
		}
		for i := range p.inventory.main {
			p.inventory.main[i] = ItemStack{Name: "minecraft:stick", Count: 64}
		}
		p.CloseWindow()
		windowTicks(p, clientReturnTicks)
		if !p.inventory.ui[largeGridStart].Empty() {
			t.Error("the grid kept its items with a full inventory")
		}
	})
	waitRegion(t, d, func(r *world.Region) bool {
		n := 0
		for _, e := range r.AppendEntitiesIn(nil, 0, 0, 15, 15) {
			if it, ok := e.Owner().(*ItemActor); ok && it.stack.Name == "minecraft:diamond" {
				n += int(it.stack.Count)
			}
		}
		if n > 3 {
			t.Errorf("%d diamonds on the ground", n)
		}
		return n >= 3
	})
}
