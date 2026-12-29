package player

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/game/container"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/trade"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// stationsScene is two players at the same stations, chests and villager, doing random things, with
// every item counted.
type stationsScene struct {
	// one and two are the players; they count what is dropped together.
	one, two *conserveScene
	// stations are the blocks of the stations, by what their window is.
	stations []stationBlock
	villager *Mob
}

// stationBlock is a station of the scene.
type stationBlock struct {
	at   cube.Pos
	name string
	kind ContainerKind
}

// conserveStations are the stations of TestStationsConserve.
var conserveStations = []stationBlock{
	{cube.Pos{2, 1, 2}, blockname.Anvil, ContainerAnvil}, {cube.Pos{3, 1, 2}, blockname.Grindstone, ContainerGrindstone},
	{cube.Pos{4, 1, 2}, blockname.SmithingTable, ContainerSmithingTable}, {cube.Pos{5, 1, 2}, blockname.Loom, ContainerLoom},
	{cube.Pos{6, 1, 2}, blockname.CraftingTable, ContainerCraftingTable}, {cube.Pos{7, 1, 2}, blockname.CartographyTable, ContainerCartography},
	{cube.Pos{8, 1, 2}, blockname.EnchantingTable, ContainerEnchantingTable}, {cube.Pos{9, 1, 2}, blockname.StonecutterBlock, ContainerStonecutter},
	{cube.Pos{10, 1, 2}, blockname.Beacon, ContainerBeacon},
}

// total is every item there is.
func (s *stationsScene) total(r *world.Region) map[string]int {
	n := s.one.total(r)
	inv := &s.two.p.inventory
	for _, l := range [][]ItemStack{inv.main[:], inv.armor[:], inv.offhand[:], inv.ui[:]} {
		for _, it := range l {
			s.one.count(n, it, 1)
		}
	}
	return n
}

// slotOf names what is in a UI slot now.
func slotOf(p *Player, container, slot byte) protocol.StackRequestSlotInfo {
	info := protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: slot}
	if ref, ok := p.slot(&p.inventory, container, slot); ok {
		info.StackNetworkID = ref.stack.NetID
	}
	return info
}

// fill puts emeralds in the slot an anvil or a trade takes from.
func (s *stationsScene) fill(c *conserveScene) string {
	p := c.p
	for i, it := range p.inventory.main {
		if it.Name != itemname.Emerald {
			continue
		}
		a := &protocol.PlaceStackRequestAction{}
		a.Count, a.Source = it.Count, slotOf(p, containerCombined, byte(i)) //nolint:gosec // small
		a.Destination = slotOf(p, protocol.ContainerTradeTwoIngredientOne, tradeSlotA)
		if p.window.kind == ContainerAnvil {
			a.Destination = slotOf(p, protocol.ContainerAnvilInput, container.AnvilFirst)
		}
		c.request -= 2
		handleItemStackRequest(p, &packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: c.request, Actions: []protocol.StackRequestAction{a}}}})
		return "fill"
	}
	return "-"
}

// craft uses the open anvil or trade, which both give back as many of the same item as they take.
func (s *stationsScene) craft(c *conserveScene) string {
	p := c.p
	if c.rng.IntN(2) == 0 {
		s.fill(c)
	}
	c.request -= 2
	req := protocol.ItemStackRequest{RequestID: c.request, FilterStrings: []string{fmt.Sprint("name", c.rng.IntN(9))}}
	use := &protocol.ConsumeStackRequestAction{}
	switch p.window.kind {
	case ContainerAnvil:
		req.Actions = append(req.Actions, &protocol.CraftRecipeOptionalStackRequestAction{})
		use.Count, use.Source = p.inventory.ui[container.AnvilFirst].Count, slotOf(p, protocol.ContainerAnvilInput, container.AnvilFirst)
	case ContainerTrade:
		a := &protocol.CraftRecipeStackRequestAction{}
		a.RecipeNetworkID, a.NumberOfCrafts = 7, byte(1+c.rng.IntN(3))
		req.Actions = append(req.Actions, a)
		use.Count, use.Source = 2*a.NumberOfCrafts, slotOf(p, protocol.ContainerTradeTwoIngredientOne, tradeSlotA)
	default:
		return "-"
	}
	out := &protocol.PlaceStackRequestAction{}
	out.Count = use.Count
	out.Source = slotOf(p, containerCreatedOutput, createdOutputSlot)
	out.Destination = c.randomSlot(false)
	if i := slices.IndexFunc(p.inventory.main[:], ItemStack.Empty); i >= 0 && c.rng.IntN(4) > 0 {
		out.Destination = slotOf(p, containerCombined, byte(i)) //nolint:gosec // small
	}
	out.Destination.StackNetworkID = c.request
	if ref, ok := p.slot(&p.inventory, out.Destination.Container.ContainerID, out.Destination.Slot); ok && !ref.stack.Empty() {
		out.Destination.StackNetworkID = ref.stack.NetID
	}
	req.Actions = append(req.Actions, use, out)
	if c.rng.IntN(6) == 0 {
		req.Actions = append(req.Actions, c.randomAction())
	}
	before := p.requests.next
	handleItemStackRequest(p, &packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{req}})
	c.last = c.request
	return fmt.Sprintf("craft in %v passed %v: %s", p.window.kind, p.requests.next != before, describeStackRequest(req))
}

// step does one random thing with one of the players.
func (s *stationsScene) step(t *testing.T, r *world.Region) string {
	c := s.one
	if c.rng.IntN(2) == 0 {
		c = s.two
	}
	p := c.p
	switch c.rng.IntN(24) {
	case 0, 1:
		if p.window.open {
			return "-"
		}
		b := s.stations[c.rng.IntN(len(s.stations))]
		p.openWindowState(r, &windowOpening{kind: b.kind, pos: b.at})
		p.window.station = p.stationAt(r, b.at)
		return fmt.Sprint("open ", b.name)
	case 2, 3:
		return fmt.Sprint("trade ", p.openTrade(r, s.villager))
	case 4:
		b := s.stations[c.rng.IntN(len(s.stations))]
		if c.rng.IntN(2) == 0 {
			// Only the station goes, and without a drop of its own.
			x := NewExplosion(blockCenter(b.at), 1)
			x.Spares = func(name string) bool { return name != b.name }
			p.s.Explode(r, x)
			for _, pl := range []*Player{s.one.p, s.two.p} {
				pl.attributes.set(attrHealth, 20)
			}
		}
		r.SetBlock(b.at, 0, p.s.reg.Blocks.Air())
		p.tickStation()
		setNamed(t, p, r, b.at, b.name, nil)
		return fmt.Sprint("broke ", b.name)
	case 5:
		for range 45 {
			p.tickChest()
			p.tickStation()
			p.tickUIReturn()
		}
		return "wait"
	case 6:
		p.leaveChest(r, true)
		p.dropAllOnDeath()
		return "died"
	case 7:
		// Leaves and is back, with what it was saved with.
		p.leaveChest(nil, false)
		data := map[string]any{}
		p.fillSaveData(data, p.entity.Position(), p.entity.Rotation())
		if p.window.open {
			p.closeWindow(r, false)
		}
		p.window.closing, p.uiReturnIn = ContainerNone, 0
		p.inventory = playerItems{}
		p.inventory.load(data, p.s.nextStackID)
		p.uiLeftovers = p.inventory.takeUIItems(p.s.reg, p.s.nextStackID, c.rng.IntN(3) > 0)
		p.syncStorageIDs()
		p.tickUILeftovers()
		return "left and joined"
	case 8, 9, 10, 11, 12:
		return s.craft(c)
	case 13:
		return s.fill(c)
	}
	return c.step(t, r)
}

// TestStationsConserve has two players use stations, one villager and the same chests at random, die,
// leave and join, and lose the station in the middle, and checks no step makes or loses an item.
func TestStationsConserve(t *testing.T) {
	var scene *stationsScene
	p, d := machineWorldOf(t, func(s *Setup) {
		_ = OnItemSpawn(s, func(e *ItemSpawnEvent) {
			if scene != nil {
				scene.one.count(scene.one.dropped, e.Item.stack, 1)
				e.Cancel()
			}
		}, Normal)
	})
	p.s.setUpMobs()
	q := &Player{s: p.s, gameMode: GameModeSurvival, abilities: DefaultAbilities(), attributes: DefaultAttributes()}
	q.entity = d.NewEntity(world.EntityConfig{UniqueID: 1 << 30, RuntimeID: 1 << 30, Pos: mgl32.Vec3{5, 0, 5}})
	d.Add(q.entity)
	for _, pl := range []*Player{p, q} {
		pl.flush = func() {}
		pl.unsent = func(packet.Packet) {}
		pl.attributes.set(attrHealth, 20)
		pl.rng = rand.New(rand.NewPCG(1, 1)) //nolint:gosec // a test's dice
	}
	var o *Mob
	runIn(t, d, func(r *world.Region) {
		var ok bool
		if o, ok = p.s.newMob("minecraft:villager_v2", mgl32.Vec3{5, 0, 5}, 0, definition.InitSpawned, "minecraft:spawn_adult"); !ok || !o.spawn(r, SpawnCommand) {
			t.Error("no villager")
		}
	})
	waitRegion(t, d, func(r *world.Region) bool { return o.entity.Region() == r && q.entity.Region() == r })
	freeze(d)
	at := []cube.Pos{{4, 1, 4}, {5, 1, 4}, {9, 1, 8}, {4, 1, 9}}
	names := []string{blockname.Chest, blockname.Chest, blockname.Barrel, blockname.Chest}
	conts := []byte{protocol.ContainerAnvilInput, protocol.ContainerAnvilMaterial, protocol.ContainerGrindstoneInput, protocol.ContainerGrindstoneAdditional,
		protocol.ContainerSmithingTableInput, protocol.ContainerSmithingTableMaterial, protocol.ContainerSmithingTableTemplate,
		protocol.ContainerLoomInput, protocol.ContainerLoomDye, protocol.ContainerLoomMaterial, protocol.ContainerCartographyInput, protocol.ContainerCartographyAdditional,
		protocol.ContainerEnchantingInput, protocol.ContainerEnchantingMaterial, protocol.ContainerTradeTwoIngredientOne, protocol.ContainerTradeTwoIngredientTwo, protocol.ContainerCraftingInput,
		protocol.ContainerStonecutterInput, protocol.ContainerBeaconPayment}
	slots := []byte{container.AnvilFirst, container.AnvilSecond, container.GrindstoneFirst, container.GrindstoneSecond, 51, 52, 53, loomBannerSlot, loomDyeSlot, loomMaterialSlot,
		cartographyInputSlot, cartographyAdditionalSlot, enchantInputSlot, enchantLapisSlot, tradeSlotA, tradeSlotB, 35, stonecutterSlot, container.BeaconPayment}
	p.s.rules().DoTileDrops = false
	did, crafts := map[string]int{}, 0
	for seed := range conserveSeeds {
		dice := rand.New(rand.NewPCG(uint64(seed), 11)) //nolint:gosec // a test's dice
		dropped := map[string]int{}
		s := &stationsScene{
			one:      &conserveScene{p: p, rng: dice, at: at, dropped: dropped, conts: conts, slots: slots},
			two:      &conserveScene{p: q, rng: dice, at: at, dropped: dropped, conts: conts, slots: slots},
			stations: conserveStations, villager: o,
		}
		p.s.game.sys.DropItem = func(_ *Player, it ItemStack, _ DropWay) bool {
			if dice.IntN(4) == 0 {
				return false
			}
			s.one.count(dropped, it, 1)
			return true
		}
		runIn(t, d, func(r *world.Region) {
			scene = s
			for i, pos := range at {
				r.SetBlock(pos, 0, p.s.reg.Blocks.Air())
				setNamed(t, p, r, pos, names[i], nil)
			}
			for _, b := range s.stations {
				setNamed(t, p, r, b.at, b.name, nil)
			}
			o.trades = &villagerTrades{Offers: trade.Offers{TierExp: []int32{0}, List: []trade.Offer{{
				BuyA: ItemStack{Name: itemname.Emerald, Count: 2}, BaseA: 2, Sell: ItemStack{Name: itemname.Emerald, Count: 2}, MaxUses: 1 << 20, NetID: 7,
			}}}}
			s.one.fill(r)
			s.two.fill(r)
			was := s.total(r)
			for i := range conserveSteps * 3 {
				p.SetLevel(100, 0)
				q.SetLevel(100, 0)
				step := s.step(t, r)
				if now := s.total(r); !maps.Equal(was, now) {
					t.Errorf("seed %d step %d: %s\n was %v\n now %v", seed, i, step, was, now)
					return
				}
				did[step]++
			}
			p.leaveWindow(r, false)
			q.leaveWindow(r, false)
		})
		if t.Failed() {
			return
		}
	}
	for step, n := range did {
		if len(step) > 5 && step[:5] == "craft" {
			var kind string
			var passed bool
			if _, err := fmt.Sscanf(step, "craft in %s passed %t", &kind, &passed); err == nil && passed {
				crafts += n
			}
		}
	}
	if crafts < conserveSeeds {
		t.Errorf("only %d crafts passed: the test uses the stations too little", crafts)
	}
}
