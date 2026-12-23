package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// transferCooldown is where a hopper saves its wait, in ticks.
const transferCooldown = "TransferCooldown"

// The client asks to open a chest or hopper cart with an Interact aimed at the cart: one
// in reach is found by its ID, one too far away is not.
func TestInteractFindsCartInReach(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{entityname.ChestMinecart, entityname.HopperMinecart} {
		t.Run(kind, func(t *testing.T) {
			w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
			far := w.Host.SpawnMinecart(w.Dim, kind, mgl32.Vec3{3.5, float32(y) + 0.5, 8.5})
			near := w.Host.SpawnMinecart(w.Dim, kind, w.Player.Entity().Position().Add(mgl32.Vec3{1, 1, 0}))
			w.Wait(t, func(*world.Region) bool {
				return w.In.CartNear(far.Entity().RuntimeID()) != nil && w.In.CartNear(near.Entity().RuntimeID()) != nil
			})
			w.Run(func(*world.Region) {
				if w.In.CartInReach(far.Entity().RuntimeID()) != nil {
					t.Error("found a cart out of reach")
				}
				if w.In.CartInReach(near.Entity().RuntimeID()) != near {
					t.Error("did not find the cart in reach")
				}
			})
		})
	}
}

// A hopper's cooldown after a move and after a pick up are its own numbers.
func TestHopperCooldownsFromConfig(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	conf := *w.HostIn.Redstone().Get()
	conf.Hopper.MoveCooldown, conf.Hopper.PickupCooldown = 300, 700
	w.HostIn.Redstone().Set(conf)
	// cooldown is how long a hopper at x waits still, as it is saved.
	hopper := func(r *world.Region, x int) (c *player.Chest, cooldown func() int32) {
		at := cube.Pos{x, regiontest.Surface(r, w.Blocks.Air(), x, 8), 8}
		w.Set(t, r, at.Side(cube.FaceDown), blockname.Chest, nil)
		w.Set(t, r, at, blockname.Hopper, map[string]any{statename.FacingDirection: int32(0)})
		c = w.Host.ChestAt(r, at)
		return c, func() int32 { n, _ := c.SaveData(at)[transferCooldown].(int32); return n }
	}
	var moves, picks func() int32
	var y float32
	w.Run(func(r *world.Region) {
		var c *player.Chest
		c, moves = hopper(r, 3)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 2})
		y = float32(regiontest.Surface(r, w.Blocks.Air(), 6, 8))
		_, picks = hopper(r, 6)
	})
	w.Wait(t, func(*world.Region) bool { return moves() > 200 && moves() <= 300 })
	w.Drop(player.ItemStack{Name: itemname.Emerald, Count: 1}, mgl32.Vec3{6.5, y + 1.2, 8.5}, mgl32.Vec3{})
	w.Wait(t, func(*world.Region) bool { return picks() > 300 })
}

// More items per move moves that many at once.
func TestHopperItemsPerMove(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Machines: true})
	conf := *w.HostIn.Redstone().Get()
	conf.Hopper.ItemsPerMove, conf.Hopper.MoveCooldown = 3, 1000
	w.HostIn.Redstone().Set(conf)
	var c *player.Chest
	w.Run(func(r *world.Region) {
		at := cube.Pos{3, regiontest.Surface(r, w.Blocks.Air(), 3, 8), 8}
		w.Set(t, r, at.Side(cube.FaceDown), blockname.Chest, nil)
		w.Set(t, r, at, blockname.Hopper, map[string]any{statename.FacingDirection: int32(0)})
		c = w.Host.ChestAt(r, at)
		c.Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 10})
	})
	w.Wait(t, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count == 7 })
}
