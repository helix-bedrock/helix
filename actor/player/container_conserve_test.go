package player

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// conserveScene is a player at containers doing random things, with every item counted.
type conserveScene struct {
	p       *Player
	rng     *rand.Rand
	at      []cube.Pos
	dropped map[string]int
	request int32
	// named are the IDs of the last request, for naming slots by it.
	last int32
	// conts are containers named beside the usual ones, slots their slots.
	conts, slots []byte
}

// count adds what s is and holds to n, times how many of it there are.
func (c *conserveScene) count(n map[string]int, s ItemStack, times int) {
	if s.Empty() {
		return
	}
	n[s.Name] += int(s.Count) * times
	for _, it := range s.Holds {
		c.count(n, it, int(s.Count)*times)
	}
	for _, it := range item.Compounds(s.Tag[nbtkey.Items]) {
		c.count(n, c.p.s.loadedItem(it), int(s.Count)*times)
	}
}

// total is every item there is: the player's, the containers' and what was dropped.
func (c *conserveScene) total(r *world.Region) map[string]int {
	n := maps.Clone(c.dropped)
	inv := &c.p.inventory
	for _, l := range [][]ItemStack{inv.main[:], inv.armor[:], inv.offhand[:], inv.ui[:]} {
		for _, s := range l {
			c.count(n, s, 1)
		}
	}
	for _, at := range c.at {
		if ch := c.p.s.chestAt(r, at); ch != nil {
			for _, s := range ch.items {
				c.count(n, s, 1)
			}
		}
	}
	return n
}

// randomSlot names a random slot of the player or its open window, mostly one that is there
// and by its right ID; filled asks for one that mostly holds something.
func (c *conserveScene) randomSlot(filled bool) protocol.StackRequestSlotInfo {
	for range 30 {
		if info, there, full := c.anySlot(); there && (full || !filled) {
			return info
		}
	}
	info, _, _ := c.anySlot()
	return info
}

// anySlot names any slot, and reports whether the player has it and it holds something.
func (c *conserveScene) anySlot() (info protocol.StackRequestSlotInfo, there, full bool) {
	p, rng := c.p, c.rng
	conts := []byte{containerHotbar, containerInventory, containerCombined, containerCombined, containerArmor, containerOffhand, containerCursor, containerCursor,
		protocol.ContainerCraftingInput, containerCreatedOutput, containerLevelEntity, containerLevelEntity, containerLevelEntity, protocol.ContainerShulkerBox, protocol.ContainerBarrel,
		protocol.ContainerDynamic, protocol.ContainerDynamic, protocol.ContainerFurnaceFuel, protocol.ContainerFurnaceIngredient, protocol.ContainerFurnaceResult,
		protocol.ContainerBrewingStandInput, protocol.ContainerBrewingStandResult, protocol.ContainerBrewingStandFuel}
	info = protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: conts[rng.IntN(len(conts))]}}
	station := len(c.conts) > 0 && rng.IntN(3) == 0
	if station {
		i := rng.IntN(len(c.conts))
		info.Container.ContainerID, info.Slot = c.conts[i], c.slots[i]
	}
	switch info.Container.ContainerID {
	case containerOffhand:
		info.Slot = offhandSlot
	case containerCursor:
		info.Slot = cursorSlot
	case containerCreatedOutput:
		info.Slot = createdOutputSlot
	case containerArmor:
		info.Slot = byte(rng.IntN(armorSize))
	case protocol.ContainerCraftingInput:
		info.Slot = byte(28 + rng.IntN(4))
	case protocol.ContainerDynamic:
		var ids []int32
		for _, l := range [][]ItemStack{p.inventory.main[:], p.inventory.ui[:], p.inventory.open} {
			for _, s := range l {
				if s.StorageID != 0 {
					ids = append(ids, s.StorageID-1)
				}
			}
		}
		if len(ids) > 0 {
			info.Container.DynamicContainerID = protocol.Option(uint32(ids[rng.IntN(len(ids))]))
		}
		info.Slot = byte(rng.IntN(4))
	case protocol.ContainerFurnaceFuel, protocol.ContainerFurnaceIngredient, protocol.ContainerFurnaceResult, protocol.ContainerBrewingStandInput, protocol.ContainerBrewingStandResult, protocol.ContainerBrewingStandFuel:
		info.Slot = byte(rng.IntN(5))
	default:
		if station {
			break
		}
		info.Slot = byte(rng.IntN(12))
		if rng.IntN(4) == 0 {
			info.Slot = byte(rng.IntN(56))
		}
	}
	p.requests.work = p.inventory
	p.requests.work.open = p.loadChestWork()
	p.requests.storage = p.requests.storage[:0]
	if info.Container.ContainerID == protocol.ContainerDynamic {
		if ref, ok := p.storageSlot(info); ok {
			info.StackNetworkID, there, full = ref.stack.NetID, true, !ref.stack.Empty()
		}
	} else if ref, ok := p.slot(&p.requests.work, info.Container.ContainerID, info.Slot); ok {
		info.StackNetworkID, there, full = ref.stack.NetID, true, !ref.stack.Empty()
	}
	p.requests.storage = p.requests.storage[:0]
	switch rng.IntN(20) {
	case 0:
		info.StackNetworkID = c.last
	case 1:
		info.StackNetworkID = c.request
	}
	return info, there, full
}

// randomAction is one move of items a client may send.
func (c *conserveScene) randomAction() protocol.StackRequestAction {
	count := byte(1)
	switch c.rng.IntN(4) {
	case 0:
		count = 64
	case 1:
		count = byte(c.rng.IntN(70))
	}
	switch c.rng.IntN(9) {
	case 0:
		a := &protocol.DropStackRequestAction{}
		a.Count, a.Source = count, c.randomSlot(true)
		return a
	case 1, 2:
		a := &protocol.SwapStackRequestAction{}
		a.Source, a.Destination = c.randomSlot(true), c.randomSlot(true)
		return a
	case 3, 4, 5:
		a := &protocol.PlaceStackRequestAction{}
		a.Count, a.Source, a.Destination = count, c.randomSlot(true), c.randomSlot(false)
		return a
	case 6:
		a := &protocol.ConsumeStackRequestAction{}
		a.Count, a.Source = count, c.randomSlot(true)
		return a
	case 7:
		a := &protocol.DestroyStackRequestAction{}
		a.Count, a.Source = count, c.randomSlot(true)
		return a
	}
	a := &protocol.TakeStackRequestAction{}
	a.Count, a.Source, a.Destination = count, c.randomSlot(true), c.randomSlot(false)
	return a
}

// step does one random thing.
func (c *conserveScene) step(t *testing.T, r *world.Region) string {
	p := c.p
	switch n := c.rng.IntN(40); {
	case n == 0:
		p.leaveWindow(r, c.rng.IntN(2) == 0)
		return "close"
	case n == 1:
		p.returnUIItems()
		return "return ui"
	case n <= 4:
		if !p.window.open {
			at := c.at[c.rng.IntN(len(c.at))]
			if ch := p.s.chestAt(r, at); ch != nil {
				p.OpenContainer(r, ch)
				return fmt.Sprint("open ", at)
			}
		}
		return "-"
	case n == 5:
		at := c.at[c.rng.IntN(len(c.at))]
		b, _ := r.Block(at, 0)
		if c.rng.IntN(3) == 0 && !p.s.chestAt(r, at).shulker {
			r.SetBlock(at, 0, p.s.reg.Blocks.Air())
			r.SetBlock(at, 0, b)
			return fmt.Sprint("broke ", at)
		}
		return "-"
	case n <= 7:
		for _, at := range c.at {
			if h := p.s.chestAt(r, at); h != nil && h.machine != nil && h.machine.hopper {
				h.moveItems(r, at, at.Side(cube.FaceDown), &p.s.redstone.Get().Hopper)
			}
		}
		return "hopper"
	case n == 8:
		p.dropStored(p.Held())
		return "bundle use"
	}
	c.request -= 2
	req := protocol.ItemStackRequest{RequestID: c.request}
	for range 1 + c.rng.IntN(5)/2 {
		req.Actions = append(req.Actions, c.randomAction())
	}
	handleItemStackRequest(p, &packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{req}})
	c.last = c.request
	return describeStackRequest(req)
}

// TestItemsConserved has a player move items at random, by requests a client may send in any
// order and with wrong numbers, between its slots, bundles and containers that hoppers empty and
// that break under it, and checks no item is made or lost by any step.
func TestItemsConserved(t *testing.T) {
	var c *conserveScene
	p, d := machineWorldOf(t, func(s *Setup) {
		// What a broken container throws is counted instead of entering the world.
		_ = OnItemSpawn(s, func(e *ItemSpawnEvent) {
			if c != nil {
				c.count(c.dropped, e.Item.stack, 1)
				e.Cancel()
			}
		}, Normal)
	})
	p.flush = func() {}
	p.unsent = func(packet.Packet) {}
	seeds, steps := conserveSeeds, conserveSteps
	names := []string{blockname.Chest, blockname.Chest, blockname.Hopper, blockname.Barrel, blockname.UndyedShulkerBox, blockname.Furnace, blockname.BrewingStand}
	at := []cube.Pos{{4, 1, 4}, {5, 1, 4}, {4, 2, 4}, {8, 1, 4}, {9, 1, 8}, {8, 1, 8}, {11, 1, 8}}
	accepted := 0
	for seed := range seeds {
		scene := &conserveScene{p: p, rng: rand.New(rand.NewPCG(uint64(seed), 7)), at: at, dropped: map[string]int{}} //nolint:gosec // a test's dice
		p.s.game.sys.DropItem = func(_ *Player, s ItemStack, _ DropWay) bool {
			if scene.rng.IntN(4) == 0 {
				return false
			}
			scene.count(scene.dropped, s, 1)
			return true
		}
		runIn(t, d, func(r *world.Region) {
			c = scene
			for i, pos := range at {
				r.SetBlock(pos, 0, p.s.reg.Blocks.Air())
				setNamed(t, p, r, pos, names[i], nil)
			}
			c.fill(r)
			before := p.requests.next
			was := c.total(r)
			for i := range steps {
				did := c.step(t, r)
				if now := c.total(r); !maps.Equal(was, now) {
					t.Errorf("seed %d step %d: %s\n was %v\n now %v", seed, i, did, was, now)
					return
				}
			}
			accepted += p.requests.next - before
			p.leaveWindow(r, false)
		})
		if t.Failed() {
			return
		}
	}
	if accepted < conserveSeeds*10 {
		t.Fatalf("only %d requests were accepted: the test moves too little", accepted)
	}
}

// How many scenes TestItemsConserved plays, and the steps of each.
const (
	conserveSeeds = 40
	conserveSteps = 400
)

// fill gives the player and the containers a fresh load of items of every kind that matters:
// single, stacked by 16 and 64, bundles full and empty, a filled shulker box, armour.
func (c *conserveScene) fill(r *world.Region) {
	p := c.p
	kinds := []ItemStack{
		{Name: itemname.Emerald, Count: 64}, {Name: itemname.Emerald, Count: 7}, {Name: itemname.EnderPearl, Count: 16}, {Name: itemname.EnderPearl, Count: 3},
		{Name: itemname.DiamondSword, Count: 1}, {Name: itemname.DiamondHelmet, Count: 1}, {Name: itemname.IronBoots, Count: 1}, {Name: itemname.Shield, Count: 1},
		{Name: itemname.Bundle, Count: 1}, {Name: itemname.Bundle, Count: 1}, {Name: blockname.CoalBlock, Count: 20}, {Name: itemname.BlazePowder, Count: 9}, {Name: blockname.IronOre, Count: 30},
		ItemStack{Name: blockname.UndyedShulkerBox, Count: 1}.WithTag(nbtkey.Items, []any{ItemStack{Name: itemname.Diamond, Count: 5}.NBT(3, true)}),
	}
	p.inventory = playerItems{}
	for i := range 24 {
		s := kinds[c.rng.IntN(len(kinds))]
		s.NetID = p.s.nextStackID()
		p.inventory.main[c.rng.IntN(inventorySize)] = s
		s.NetID = p.s.nextStackID()
		at := c.at[c.rng.IntN(4)]
		if ch := p.s.chestAt(r, at); ch != nil && i%2 == 0 {
			ch.Inventory(r).SetItem(c.rng.IntN(ch.halfSize()), s)
		}
	}
	p.syncStorageIDs()
}
