package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestRestockOverReload loads a villager at work back from its save: it restocked as it came to work, and does not
// again for having been unloaded.
func TestRestockOverReload(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	const used = 3
	at := mgl32.Vec3{8, 0, 8}
	var o *Mob
	runIn(t, d, func(r *world.Region) {
		var ok bool
		if o, ok = p.s.newMob(entityname.VillagerV2, at, 0, definition.InitSpawned, "minecraft:become_farmer"); !ok || !o.spawn(r, SpawnCommand) {
			t.Error("no villager")
		}
	})
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(*world.Region) bool { return o.trades != nil && len(o.trades.offers) > 0 })
	runIn(t, d, func(*world.Region) {
		o.trades.offers[0].uses = used
		o.RunEvent("minecraft:resupply_trades")
	})
	regiontest.Wait(t, d, mcdb.ChunkPos{}, func(*world.Region) bool { return o.trades.offers[0].uses == 0 })
	runIn(t, d, func(r *world.Region) {
		o.trades.offers[0].uses = used
		saved := map[string]any{}
		o.saveTrades(saved)
		o.trades = nil
		o.loadTrades(saved)
		o.tickTrades(r)
		if n := o.trades.offers[0].uses; n != used {
			t.Errorf("%d uses after it was loaded, want %d", n, used)
		}
	})
}
