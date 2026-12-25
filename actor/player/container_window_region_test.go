package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/trade"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/mcdb"
)

// TestWindowOwnerInOtherRegion has a player keep the window of a villager, then of a cart, that is in another
// region by now, as for the tick after a teleport: neither side changes what belongs to the other's region.
func TestWindowOwnerInOtherRegion(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	p.flush = func() {}
	far := mcdb.ChunkPos{200, 0}
	defer d.KeepLoaded(world.Chunks(far), true).Release()
	at := mgl32.Vec3{200*16 + 8, 0, 8}
	var o *Mob
	regiontest.Run(d, far, func(r *world.Region) {
		var ok bool
		if o, ok = p.s.newMob("minecraft:villager_v2", at, 0, definition.InitSpawned, "minecraft:spawn_adult"); !ok || !o.spawn(r, SpawnCommand) {
			t.Error("no villager")
		}
	})
	m := p.s.SpawnMinecart(d, nameChestMinecart, at)
	regiontest.Wait(t, d, far, func(r *world.Region) bool { return o.entity.Region() == r && m.entity.Region() == r })
	freeze(d)
	regiontest.Run(d, far, func(*world.Region) {
		o.trades = &villagerTrades{player: p, Offers: trade.Offers{List: []trade.Offer{{
			BuyA: ItemStack{Name: itemname.Emerald, Count: 1}, Sell: ItemStack{Name: itemname.Bread, Count: 1}, MaxUses: 5, NetID: 7,
		}}}}
		m.chest.viewers = append(m.chest.viewers, p)
	})
	runIn(t, d, func(r *world.Region) {
		if o.entity.Region() == r {
			t.Error("one region has both")
			return
		}
		p.window.open, p.window.kind, p.window.trader = true, ContainerTrade, o
		if st := p.craftTrade(7, 1, false); st != protocol.ItemStackResponseStatusInvalidCraftRequest || p.requests.craft.active {
			t.Errorf("a trade with a villager of another region answered %d", st)
		}
	})
	regiontest.Run(d, far, func(*world.Region) {
		o.closeTrade()
		if o.trades.player != nil {
			t.Error("the villager still trades")
		}
	})
	runIn(t, d, func(r *world.Region) {
		if !p.window.open {
			t.Error("the villager's region closed the player's window")
		}
		o.trades.player = p
		p.leaveWindow(r, false)
		if o.trades.player != p {
			t.Error("the player's region ended the villager's trade")
		}
		p.window.open, p.window.kind, p.window.cart, p.window.inv = true, ContainerChest, m, p.EnderChest()
		p.leaveChest(nil, false)
		if len(m.chest.viewers) != 1 {
			t.Error("the player's region changed who looks in the cart")
		}
	})
	regiontest.Wait(t, d, far, func(*world.Region) bool { return len(m.chest.viewers) == 0 })
}
