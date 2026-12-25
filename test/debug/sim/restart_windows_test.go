package sim_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

const (
	// paySlot, buySlot and madeSlot are where a client puts a beacon's payment and what it pays a trader, and where
	// it takes what it made.
	paySlot, buySlot, madeSlot = 27, 4, 50
	// mapPlace and bundlePlace are the inventory slots the map and the bundle lie in, and keptPlace is the first one for
	// what was bought.
	mapPlace, bundlePlace, keptPlace = 19, 20, 21
)

// clicker is a player that moves items in windows, as its client asks for it.
type clicker struct {
	*stepper
	request int32
}

// ask has the server do one request, and gives the stack IDs of what lies in the slots it changed.
func (c *clicker) ask(ctx context.Context, t *testing.T, what string, make func(p *player.Player) []protocol.StackRequestAction) map[byte]int32 {
	t.Helper()
	ids := map[byte]int32{}
	c.request -= 2
	onPlayer(ctx, t, c.w, c.bot, func(p *player.Player) {
		resp := player.InsideOf(inside.Open(), p).StackRequest(protocol.ItemStackRequest{RequestID: c.request, Actions: make(p)})
		if resp.Status != protocol.ItemStackResponseStatusOK {
			t.Errorf("%s: refused with %d", what, resp.Status)
		}
		for _, in := range resp.ContainerInfo {
			for _, s := range in.SlotInfo {
				ids[s.Slot] = s.StackNetworkID
			}
		}
	})
	return ids
}

// place is an action that puts n items from one slot in another.
func place(n byte, from, to protocol.StackRequestSlotInfo) protocol.StackRequestAction {
	a := &protocol.PlaceStackRequestAction{}
	a.Count, a.Source, a.Destination = n, from, to
	return a
}

// consume is an action that uses up n items of a slot.
func consume(n byte, from protocol.StackRequestSlotInfo) protocol.StackRequestAction {
	return &protocol.ConsumeStackRequestAction{DestroyStackRequestAction: protocol.DestroyStackRequestAction{Count: n, Source: from}}
}

// slotIn is a slot of a container with the stack id in it.
func slotIn(container, slot byte, id int32) protocol.StackRequestSlotInfo {
	return protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: slot, StackNetworkID: id}
}

// carried is a slot of the player's inventory with what lies there.
func carried(p *player.Player, slot byte) protocol.StackRequestSlotInfo {
	return slotIn(protocol.ContainerCombinedHotBarAndInventory, slot, playertest.StackID(p.Inventory().Item(int(slot))))
}

// give puts items in the player's hand.
func (c *clicker) give(t *testing.T, item string, n int) {
	t.Helper()
	runLines(t, c.w, []string{fmt.Sprintf("replaceitem entity @a slot.hotbar 0 %s %d", item, n)})
}

// pay pays the beacon at pos for an effect.
func (c *clicker) pay(ctx context.Context, t *testing.T, pos cube.Pos, effect int32) {
	t.Helper()
	c.do(ctx, t, step{at: pos, face: cube.FaceUp})
	c.give(t, itemname.IronIngot, 1)
	c.ask(ctx, t, "beacon", func(p *player.Player) []protocol.StackRequestAction {
		return []protocol.StackRequestAction{
			place(1, carried(p, 0), slotIn(protocol.ContainerBeaconPayment, paySlot, 0)),
			&protocol.BeaconPaymentStackRequestAction{PrimaryEffect: effect},
			consume(1, slotIn(protocol.ContainerBeaconPayment, paySlot, c.request)),
		}
	})
}

// fill puts a diamond in slot of the bundle.
func (c *clicker) fill(ctx context.Context, t *testing.T, slot byte) {
	t.Helper()
	c.give(t, itemname.Diamond, 1)
	c.ask(ctx, t, "bundle", func(p *player.Player) []protocol.StackRequestAction {
		id := p.Inventory().Item(bundlePlace).StorageID - 1 // 0 is none
		to := slotIn(protocol.ContainerDynamic, slot, 0)
		to.Container.DynamicContainerID = protocol.Option(uint32(id)) //nolint:gosec // an ID
		return []protocol.StackRequestAction{place(1, carried(p, 0), to)}
	})
}

// buy trades once for the first offer of the villager called name and keeps what it bought in slot to.
func (c *clicker) buy(ctx context.Context, t *testing.T, name string, to byte) {
	t.Helper()
	shown := len(c.bot.Received(packet.IDUpdateTrade))
	c.do(ctx, t, step{mob: name})
	eventually(t, "the offers", func() bool { return len(c.bot.Received(packet.IDUpdateTrade)) > shown })
	pk, _ := c.bot.Received(packet.IDUpdateTrade)[shown].(*packet.UpdateTrade)
	var offers map[string]any
	if err := nbt.NewDecoderWithEncoding(bytes.NewReader(pk.SerialisedOffers), nbt.NetworkLittleEndian).Decode(&offers); err != nil {
		t.Fatal(err)
	}
	recipes := item.Compounds(offers["Recipes"])
	if len(recipes) == 0 {
		t.Fatalf("no offers in %v", offers)
	}
	first := recipes[0]
	wants, _ := first["buyA"].(map[string]any)
	sells, _ := first["sell"].(map[string]any)
	price, _ := first["buyCountA"].(int32)
	netID, _ := first["netId"].(int32)
	made, _ := sells[nbtkey.Count].(byte)
	c.give(t, strings.TrimPrefix(fmt.Sprint(wants[nbtkey.Name]), "minecraft:"), int(price))
	n := byte(price) //nolint:gosec // a stack
	ids := c.ask(ctx, t, "trade slot", func(p *player.Player) []protocol.StackRequestAction {
		return []protocol.StackRequestAction{place(n, carried(p, 0), slotIn(protocol.ContainerTradeTwoIngredientOne, buySlot, 0))}
	})
	c.ask(ctx, t, "trade", func(*player.Player) []protocol.StackRequestAction {
		return []protocol.StackRequestAction{
			&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: uint32(netID), NumberOfCrafts: 1}, //nolint:gosec // an ID
			consume(n, slotIn(protocol.ContainerTradeTwoIngredientOne, buySlot, ids[buySlot])),
			place(made, slotIn(protocol.ContainerCreatedOutput, madeSlot, c.request), slotIn(protocol.ContainerCombinedHotBarAndInventory, to, 0)),
		}
	})
}

// TestRestartWindows pays a beacon, trades with a villager, fills a bundle and draws a map in three rounds with a
// restart after each: a restart changes nothing of them on disk, and each still works after it.
func TestRestartWindows(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	dir := t.TempDir()
	beacon := cube.Pos{4, 100, 4}
	const trader = "trader"
	c := &clicker{stepper: startSteps(ctx, t, dir)}
	runLines(t, c.w, []string{
		"gamerule domobspawning false", "gamemode survival @a", "fill 0 99 0 31 99 15 bedrock",
		"fill 3 99 3 5 99 5 " + blockname.IronBlock, fmt.Sprintf("setblock %d %d %d %s", beacon[0], beacon[1], beacon[2], blockname.Beacon),
		fmt.Sprintf("replaceitem entity @a slot.inventory %d %s", bundlePlace-9, itemname.Bundle),
	})
	onPlayer(ctx, t, c.w, c.bot, func(p *player.Player) {
		// Not to be summoned by a command.
		m, ok := c.w.Host.SpawnMobEvent(p.Entity().Region(), entityname.VillagerV2, mgl32.Vec3{20.5, 100, 8.5}, 0, "minecraft:become_farmer")
		if !ok {
			t.Error("no villager")
			return
		}
		m.SetNameTag(trader)
	})
	sprint(t, c.w.Dim.Scheduler(), 100)
	c.give(t, itemname.EmptyMap, 1)
	emptyMap, _ := c.w.Host.Registry().Items.ByName(itemname.EmptyMap)
	held := protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(emptyMap.ID)}, Count: 1}}
	if err := c.bot.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
		ActionType: protocol.UseItemActionClickAir, TriggerType: protocol.TriggerTypePlayerInput, HeldItem: held, Position: c.bot.Pos,
	}}); err != nil {
		t.Fatal(err)
	}
	c.sync(t)
	c.ask(ctx, t, "map", func(p *player.Player) []protocol.StackRequestAction {
		return []protocol.StackRequestAction{place(1, carried(p, 0), slotIn(protocol.ContainerCombinedHotBarAndInventory, mapPlace, 0))}
	})
	const speed, haste = 1, 3
	for r, effect := range []int32{speed, haste, speed} {
		c.pay(ctx, t, beacon, effect)
		c.fill(ctx, t, byte(r))                            //nolint:gosec // small
		c.buy(ctx, t, trader, keptPlace+byte(r))           //nolint:gosec // small
		runLines(t, c.w, []string{"kill @e[type=xp_orb]"}) // they go on merging while the server starts
		sprint(t, c.w.Dim.Scheduler(), 2)
		c.close(t)
		before := savedState(t, filepath.Join(dir, "sim"))
		c.stepper = startSteps(ctx, t, dir)
		c.close(t)
		after := savedState(t, filepath.Join(dir, "sim"))
		found := map[string]bool{}
		for way, value := range before {
			switch {
			case strings.HasSuffix(way, "/primary"):
				found["beacon"] = strings.HasSuffix(value, fmt.Sprint(" ", effect))
			case strings.HasSuffix(way, "/uses"):
				found["trade"] = found["trade"] || strings.HasSuffix(value, fmt.Sprint(" ", r+1))
			case strings.HasSuffix(value, itemname.Diamond):
				found[way] = true
			case strings.HasSuffix(value, itemname.FilledMap):
				found["map"] = true
			}
		}
		if len(found) != 3+r+1 || !found["beacon"] || !found["trade"] {
			t.Errorf("round %d: on disk only %v", r, found)
		}
		ways := maps.Clone(before)
		maps.Copy(ways, after)
		for _, way := range slices.Sorted(maps.Keys(ways)) {
			if before[way] != after[way] && !runsOn.MatchString(way) {
				t.Errorf("round %d: %s is %q after a restart, was %q", r, way, after[way], before[way])
			}
		}
		c.stepper = startSteps(ctx, t, dir)
	}
	c.close(t)
}
