package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// machineScene is a dropper or crafter high in the air with something in front of it.
type machineScene struct {
	*playertest.World
	r  *world.Region
	at cube.Pos
	c  *player.Chest
	// thrown counts the items it threw out.
	thrown int
}

// fire puts the machine there with items in its slots and runs it once.
func (m *machineScene) fire(t *testing.T, name string, states map[string]any, items ...player.ItemStack) {
	t.Helper()
	m.Set(t, m.r, m.at, name, states)
	m.c, m.thrown = m.Host.ChestAt(m.r, m.at), 0
	for i, it := range items {
		m.c.Inventory(m.r).SetItem(i, it)
	}
	block, _ := m.r.Block(m.at, 0)
	m.Host.Dispense(m.r, m.at, block)
}

// machineSceneOf runs fn with a scene, counting what is thrown out.
func machineSceneOf(t *testing.T, fn func(m *machineScene)) {
	t.Helper()
	m := &machineScene{at: cube.Pos{4, 90, 4}}
	reg := regtest.Vanilla(t)
	m.World = playertest.Open(t, player.Start{Registry: reg, Machines: true, Register: func(s *player.Setup) {
		_ = player.OnItemSpawn(s, func(e *player.ItemSpawnEvent) { m.thrown += int(e.Item.Stack().Count); e.Cancel() }, player.Normal)
	}})
	*m.HostIn.Farm = farm.NewTicker(reg, nil, nil)
	m.Freeze()
	m.Run(func(r *world.Region) { m.r = r; fn(m) })
}

// TestDropperKeepsWhatHasNoRoom checks a dropper facing a full container or a composter throws nothing out, and that one
// facing air does.
func TestDropperKeepsWhatHasNoRoom(t *testing.T) {
	east := map[string]any{statename.FacingDirection: int32(cube.FaceEast)}
	emerald := player.ItemStack{Name: itemname.Emerald, Count: 5}
	machineSceneOf(t, func(m *machineScene) {
		front := m.at.Side(cube.FaceEast)
		for name, want := range map[string]int{blockname.Air: 1, blockname.Chest: 0, blockname.Composter: 0, blockname.Furnace: 0} {
			m.Set(t, m.r, front, name, nil)
			if name == blockname.Chest {
				inv := m.Host.ChestAt(m.r, front).Inventory(m.r)
				for i := range inv.Size() {
					inv.SetItem(i, player.ItemStack{Name: itemname.Stick, Count: 64})
				}
			}
			m.fire(t, blockname.Dropper, east, emerald)
			if left := int(m.c.Inventory(m.r).Item(0).Count); m.thrown != want || left != 5-want {
				t.Errorf("facing %s: threw %d, %d left", name, m.thrown, left)
			}
		}
	})
}

// TestDropperHoldsHopper checks a hopper given an item by a dropper waits before it moves it on.
func TestDropperHoldsHopper(t *testing.T) {
	machineSceneOf(t, func(m *machineScene) {
		front := m.at.Side(cube.FaceEast)
		m.Set(t, m.r, front, blockname.Hopper, nil)
		m.fire(t, blockname.Dropper, map[string]any{statename.FacingDirection: int32(cube.FaceEast)}, player.ItemStack{Name: itemname.Emerald, Count: 5})
		to := m.Host.ChestAt(m.r, front)
		wait, _ := to.SaveData(front)[transferCooldown].(int32)
		if want := m.HostIn.Redstone().Get().Hopper.FirstItemCooldown; to.Inventory(m.r).Item(0).Count != 1 || wait != want {
			t.Errorf("hopper holds %+v and waits %d, want %d", to.Inventory(m.r).Item(0), wait, want)
		}
	})
}

// The slots of a furnace, and the one of a brewing stand's ingredient.
const (
	furnaceInput, furnaceFuel = 0, 1
	brewIngredient            = 0
)

// TestCrafterFillsRightSlots checks what a crafter makes goes where a dropper would put it: into a furnace from above as
// what is smelted, from the side only as fuel, into a pot, and into a composter only from above.
func TestCrafterFillsRightSlots(t *testing.T) {
	log, wheat := player.ItemStack{Name: blockname.OakLog, Count: 1}, player.ItemStack{Name: blockname.Wheat, Count: 1}
	down, east := map[string]any{statename.Orientation: "down_east"}, map[string]any{statename.Orientation: "east_up"}
	machineSceneOf(t, func(m *machineScene) {
		for _, c := range []struct {
			name   string
			face   cube.Face
			items  []player.ItemStack
			slot   int
			gets   uint8
			thrown int
		}{
			{blockname.Furnace, cube.FaceDown, []player.ItemStack{log}, furnaceInput, 4, 0},
			{blockname.Furnace, cube.FaceEast, []player.ItemStack{log}, furnaceFuel, 4, 0},
			{blockname.Furnace, cube.FaceEast, []player.ItemStack{wheat, wheat, wheat}, furnaceInput, 0, 1},
			{blockname.BrewingStand, cube.FaceEast, []player.ItemStack{log}, brewIngredient, 0, 4},
			{blockname.DecoratedPot, cube.FaceEast, []player.ItemStack{log}, 0, 4, 0},
			{blockname.Composter, cube.FaceEast, []player.ItemStack{wheat, wheat, wheat}, 0, 0, 1},
			{blockname.Composter, cube.FaceDown, []player.ItemStack{wheat, wheat, wheat}, 0, 0, 0},
		} {
			states, front := down, m.at.Side(c.face)
			if c.face == cube.FaceEast {
				states = east
			}
			m.Set(t, m.r, front, blockname.Air, nil)
			m.Set(t, m.r, front, c.name, nil)
			m.Set(t, m.r, m.at, blockname.Air, nil)
			m.fire(t, blockname.Crafter, states, c.items...)
			got := uint8(0)
			if to := m.Host.ChestAt(m.r, front); to != nil {
				got = to.Inventory(m.r).Item(c.slot).Count
			} else if pot, ok := player.DecoratedPotAt(m.r, front); ok {
				got = pot.Item().Count
			}
			if got != c.gets || m.thrown != c.thrown {
				t.Errorf("%s from the %v: slot %d got %d, threw %d; want %d and %d", c.name, c.face, c.slot, got, m.thrown, c.gets, c.thrown)
			}
			m.Set(t, m.r, front, blockname.Air, nil)
		}
	})
}

// TestDropperFillsCart checks a dropper facing a cart with a chest puts the item in the cart.
func TestDropperFillsCart(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenPool(t)
	at := cube.Pos{10, y, 10}
	cart := w.Host.SpawnMinecart(w.Dim, entityname.ChestMinecart, mgl32.Vec3{float32(at[0]) + 1.5, float32(at[1]), float32(at[2]) + 0.5})
	w.Wait(t, func(r *world.Region) bool {
		return cart.Entity().Region() == r && playertest.Minecart(cart).Cart.OnGround
	})
	w.Run(func(r *world.Region) {
		m := &machineScene{World: w, r: r, at: at}
		m.fire(t, blockname.Dropper, map[string]any{statename.FacingDirection: int32(cube.FaceEast)}, player.ItemStack{Name: itemname.Emerald, Count: 5})
		if in := cart.Chest().Inventory(r).Item(0); in.Name != itemname.Emerald || in.Count != 1 {
			t.Errorf("the cart holds %+v", in)
		}
	})
}
