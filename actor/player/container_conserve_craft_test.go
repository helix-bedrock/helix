package player

import (
	"maps"
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix/game/container"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/mcdb"
)

// craftCase is a station with what one craft in it takes and gives.
type craftCase struct {
	name string
	kind ContainerKind
	// slots are the station's own slots that are filled, with the container the client names them by.
	slots []craftCaseSlot
	// result is what one craft gives.
	result ItemStack
	// head starts so many crafts; auto that the items may come from anywhere.
	head func(times byte) protocol.StackRequestAction
	auto bool
	// prepare gets the station ready once its slots are filled, nil for nothing to do.
	prepare func()
	// cost is how many levels one craft takes.
	cost int32
}

// craftCaseSlot is one filled slot of a craftCase.
type craftCaseSlot struct {
	container, slot byte
	item            ItemStack
	// uses is how many one craft takes from it.
	uses byte
}

// craftCases are the crafts of TestCraftsConserve.
func craftCases(t *testing.T, p *Player) []craftCase {
	t.Helper()
	const grid = 32
	planks := ItemStack{Name: blockname.OakPlanks, Count: 9}
	sticks := recipeID(t, p, itemname.Stick)
	recipe := func(id uint32) func(byte) protocol.StackRequestAction {
		return func(n byte) protocol.StackRequestAction {
			return &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: id, NumberOfCrafts: n}
		}
	}
	twoPlanks := []craftCaseSlot{{protocol.ContainerCraftingInput, grid, planks, 1}, {protocol.ContainerCraftingInput, grid + 3, planks, 1}}
	four := ItemStack{Name: itemname.Stick, Count: 4}
	var cut uint32
	for id := range uint32(1 << 14) {
		if r, ok := p.s.Recipes().Recipe(id); ok && r.Block == stonecutterRecipes && item.FromNetwork(p.s.reg, r.Output[0]).Name == blockname.StoneBrickSlab &&
			r.Ingredients()[0].Matches(p.craftItem(ItemStack{Name: blockname.StoneBricks, Count: 1})) {
			cut = id
		}
	}
	worn := ItemStack{Name: itemname.DiamondSword, Count: 1, Tag: map[string]any{"Damage": int32(700)}}
	mapped := ItemStack{Name: itemname.FilledMap, Count: 1, Tag: map[string]any{worldmap.TagID: int64(5)}}
	p.s.maps = worldmap.NewStore(nil, p.s.log)
	p.s.maps.Add(worldmap.New(5, mcdb.Overworld))
	return []craftCase{
		{name: "cartography", kind: ContainerCartography, result: ItemStack{Name: itemname.FilledMap, Count: 2}, head: recipe(specialRecipeID(t, p, mapCloneCartography)), slots: []craftCaseSlot{
			{protocol.ContainerCartographyInput, cartographyInputSlot, mapped, 1},
			{protocol.ContainerCartographyAdditional, cartographyAdditionalSlot, ItemStack{Name: itemname.EmptyMap, Count: 9}, 1},
		}},
		{name: "enchanting", kind: ContainerEnchantingTable, result: ItemStack{Name: itemname.DiamondSword, Count: 1}, cost: 1, slots: []craftCaseSlot{
			{protocol.ContainerEnchantingInput, enchantInputSlot, ItemStack{Name: itemname.DiamondSword, Count: 1}, 1},
			{protocol.ContainerEnchantingMaterial, enchantLapisSlot, ItemStack{Name: itemname.LapisLazuli, Count: 9}, 1},
		}, prepare: func() {
			item := p.inventory.ui[enchantInputSlot]
			p.enchant.options, p.enchant.input = vanillaEnchantOptions(p, item, 15), item.NetID
		}, head: func(n byte) protocol.StackRequestAction {
			return &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: p.enchant.options[0].NetworkID, NumberOfCrafts: n}
		}},
		{name: "grid", kind: ContainerCraftingTable, slots: twoPlanks, result: four, head: recipe(sticks)},
		{name: "recipe book", kind: ContainerCraftingTable, slots: twoPlanks, result: four, auto: true, head: func(n byte) protocol.StackRequestAction {
			return &protocol.AutoCraftRecipeStackRequestAction{RecipeNetworkID: sticks, NumberOfCrafts: n}
		}},
		{name: "stonecutter", kind: ContainerStonecutter, result: ItemStack{Name: blockname.StoneBrickSlab, Count: 2}, head: recipe(cut), slots: []craftCaseSlot{
			{protocol.ContainerStonecutterInput, stonecutterSlot, ItemStack{Name: blockname.StoneBricks, Count: 9}, 1},
		}},
		{name: "smithing", kind: ContainerSmithingTable, result: ItemStack{Name: itemname.NetheriteSword, Count: 1}, head: recipe(smithRecipeID(t, p, "minecraft:smithing_netherite_sword")), slots: []craftCaseSlot{
			{protocol.ContainerSmithingTableTemplate, smithTemplateSlot, ItemStack{Name: itemname.NetheriteUpgradeSmithingTemplate, Count: 3}, 1},
			{protocol.ContainerSmithingTableInput, smithBaseSlot, ItemStack{Name: itemname.DiamondSword, Count: 1}, 1},
			{protocol.ContainerSmithingTableMaterial, smithAdditionSlot, ItemStack{Name: itemname.NetheriteIngot, Count: 3}, 1},
		}},
		{name: "loom", kind: ContainerLoom, result: ItemStack{Name: itemname.Banner, Count: 1}, slots: []craftCaseSlot{
			{protocol.ContainerLoomInput, loomBannerSlot, ItemStack{Name: itemname.Banner, Meta: 15, Count: 5}, 1},
			{protocol.ContainerLoomDye, loomDyeSlot, ItemStack{Name: itemname.RedDye, Count: 9}, 1},
		}, head: func(n byte) protocol.StackRequestAction {
			return &protocol.CraftLoomRecipeStackRequestAction{Pattern: "bo", TimesCrafted: n}
		}},
		{name: "grindstone", kind: ContainerGrindstone, result: ItemStack{Name: itemname.DiamondSword, Count: 1}, slots: []craftCaseSlot{
			{protocol.ContainerGrindstoneInput, container.GrindstoneFirst, worn, 1}, {protocol.ContainerGrindstoneAdditional, container.GrindstoneSecond, worn, 1},
		}, head: func(n byte) protocol.StackRequestAction {
			return &protocol.CraftGrindstoneRecipeStackRequestAction{NumberOfCrafts: n}
		}},
	}
}

// craftDice is a player asking for crafts, right ones and ones a changed client would send.
type craftDice struct {
	c   craftCase
	p   *Player
	rng *rand.Rand
}

// source names what is in one of the player's slots now.
func (d *craftDice) source(container, slot byte) protocol.StackRequestSlotInfo {
	return slotOf(d.p, container, slot)
}

// anywhere is a random slot: of the bag, the grid or the station.
func (d *craftDice) anywhere() protocol.StackRequestSlotInfo {
	if s := d.c.slots[d.rng.IntN(len(d.c.slots))]; d.rng.IntN(4) == 0 {
		return d.source(s.container, s.slot)
	}
	return d.source(containerCombined, byte(d.rng.IntN(36))) //nolint:gosec // small
}

// request is a craft, wrong in some way every second time.
func (d *craftDice) request() []protocol.StackRequestAction {
	times := byte(1 + d.rng.IntN(3))
	if d.rng.IntN(8) == 0 {
		times = byte(d.rng.IntN(256)) //nolint:gosec // a byte
	}
	actions := []protocol.StackRequestAction{d.c.head(times)}
	for _, s := range d.c.slots {
		use := &protocol.ConsumeStackRequestAction{}
		use.Count, use.Source = s.uses*times, d.source(s.container, s.slot)
		if d.c.auto && d.rng.IntN(3) == 0 {
			use.Source = d.anywhere()
		}
		actions = append(actions, use)
	}
	for left := int(d.c.result.Count) * int(times); left > 0; {
		n := min(left, 64)
		if d.rng.IntN(3) == 0 {
			n = 1 + d.rng.IntN(n)
		}
		left -= n
		out := d.source(containerCreatedOutput, createdOutputSlot)
		if d.rng.IntN(5) == 0 {
			drop := &protocol.DropStackRequestAction{}
			drop.Count, drop.Source = byte(n), out //nolint:gosec // at most a stack
			actions = append(actions, drop)
			continue
		}
		actions = append(actions, take(byte(n), out, d.anywhere())) //nolint:gosec // at most a stack
	}
	for d.rng.IntN(2) == 0 {
		i, j := d.rng.IntN(len(actions)), d.rng.IntN(len(actions))
		switch d.rng.IntN(5) {
		case 0:
			actions[i], actions[j] = actions[j], actions[i]
		case 1:
			actions = append(actions, actions[i])
		case 2:
			actions = append(actions[:i:i], actions[i+1:]...)
		case 3:
			actions = append(actions, take(byte(1+d.rng.IntN(9)), d.anywhere(), d.anywhere())) //nolint:gosec // small
		case 4:
			swap := &protocol.SwapStackRequestAction{}
			swap.Source, swap.Destination = d.anywhere(), d.anywhere()
			actions = append(actions[:i:i], append([]protocol.StackRequestAction{swap}, actions[i:]...)...)
		}
		if len(actions) == 0 {
			return d.request()
		}
	}
	return actions
}

// TestCraftsConserve asks each station for crafts at random, half of them wrong, with free and with full bags, and
// checks that a refused one changes nothing and that a craft takes its items exactly as often as it gives its result.
func TestCraftsConserve(t *testing.T) {
	p, d := apiWorld(t, func(*Setup) {})
	craftGame(t, p, nil)
	// In no region: only the items count here, and the test need not run on one.
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: p.uniqueID, RuntimeID: p.runtimeID, Owner: p})
	p.window.open, p.gameMode = true, GameModeSurvival
	dropped := map[string]int{}
	count := func(n map[string]int, s ItemStack) {
		if !s.Empty() {
			n[s.Name] += int(s.Count)
		}
	}
	p.s.game.sys.DropItem = func(_ *Player, it ItemStack, _ DropWay) bool { count(dropped, it); return true }
	total := func() map[string]int {
		n := maps.Clone(dropped)
		for _, l := range [][]ItemStack{p.inventory.main[:], p.inventory.ui[:], p.inventory.offhand[:], p.inventory.armor[:]} {
			for _, s := range l {
				count(n, s)
			}
		}
		return n
	}
	for _, c := range craftCases(t, p) {
		d := &craftDice{c: c, p: p, rng: rand.New(rand.NewPCG(7, 7))} //nolint:gosec // a test's dice
		passed, full := 0, 0
		for i := range 4000 {
			p.inventory = playerItems{}
			clear(dropped)
			p.window.kind = c.kind
			for _, s := range c.slots {
				p.inventory.ui[s.slot] = p.s.freshStack(s.item)
			}
			filled := d.rng.IntN(3) == 0
			for j := range p.inventory.main {
				if filled {
					p.inventory.main[j] = p.s.freshStack(ItemStack{Name: blockname.Dirt, Count: 64})
					continue
				}
				switch d.rng.IntN(6) {
				case 0:
					p.inventory.main[j] = p.s.freshStack(c.result)
				case 1:
					p.inventory.main[j] = p.s.freshStack(c.slots[d.rng.IntN(len(c.slots))].item)
				}
			}
			p.attributes.set(attrLevel, 30)
			if c.prepare != nil {
				c.prepare()
			}
			before := total()
			actions := d.request()
			ok := p.stackRequest(protocol.ItemStackRequest{RequestID: int32(-2*i - 1), Actions: actions}).Status == protocol.ItemStackResponseStatusOK //nolint:gosec // small
			now := total()
			if !ok {
				if !maps.Equal(before, now) {
					t.Fatalf("%s: a refused request changed %v to %v", c.name, before, now)
				}
				continue
			}
			passed++
			if filled {
				full++
			}
			// How often it was crafted, by what it took; the result may be thrown away, never doubled.
			change := map[string]int{c.result.Name: int(c.result.Count)}
			for _, s := range c.slots {
				change[s.item.Name] -= int(s.uses)
			}
			times := 0
			for name, n := range change {
				if n < 0 {
					times = max(times, (before[name]-now[name])/-n)
				}
			}
			if paid := 30 - p.Level(); paid != int32(times)*c.cost { //nolint:gosec // small
				t.Fatalf("%s: crafted %d times for %d levels", c.name, times, paid)
			}
			for name, n := range change {
				if got, most := now[name]-before[name], times*n; got > most || (got != most && name != c.result.Name) {
					t.Fatalf("%s: crafted %d times, %s changed by %d: %s", c.name, times, name, got, describeStackRequest(protocol.ItemStackRequest{Actions: actions}))
				}
			}
		}
		t.Logf("%s: %d crafts passed, %d with a full bag", c.name, passed, full)
		if passed < 300 || full == 0 {
			t.Errorf("%s: %d crafts passed, %d with a full bag: the test asks for too few right ones", c.name, passed, full)
		}
	}
}

// smithRecipeID is the network ID of the smithing recipe of that name.
func smithRecipeID(t *testing.T, p *Player, id string) uint32 {
	t.Helper()
	for _, r := range p.s.reg.Crafting.Packet().SmithingTransformRecipes {
		if r.RecipeID == id {
			return r.RecipeNetworkID
		}
	}
	t.Fatalf("no smithing recipe %s", id)
	return 0
}

// specialRecipeID is the network ID BDS sends a special recipe under.
func specialRecipeID(t *testing.T, p *Player, recipe uuid.UUID) uint32 {
	t.Helper()
	for _, r := range p.s.reg.Crafting.Packet().MultiRecipes {
		if r.UUID == recipe {
			return r.RecipeNetworkID
		}
	}
	t.Fatalf("no recipe %s in CraftingData", recipe)
	return 0
}
