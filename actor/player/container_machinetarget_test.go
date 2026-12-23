package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// machineScene is a dropper or crafter high in the air with something in front of it.
type machineScene struct {
	p  *Player
	r  *world.Region
	at cube.Pos
	c  *Chest
	// thrown counts the items it threw out.
	thrown int
}

// fire puts the machine there with items in its slots and runs it once.
func (m *machineScene) fire(t *testing.T, name string, states map[string]any, items ...ItemStack) {
	t.Helper()
	setNamed(t, m.p, m.r, m.at, name, states)
	m.c, m.thrown = m.p.s.chestAt(m.r, m.at), 0
	for i, it := range items {
		m.c.Inventory(m.r).SetItem(i, it)
	}
	block, _ := m.r.Block(m.at, 0)
	m.p.s.Dispense(m.r, m.at, block)
}

// machineSceneOf runs fn with a scene, counting what is thrown out.
func machineSceneOf(t *testing.T, fn func(m *machineScene)) {
	t.Helper()
	m := &machineScene{at: cube.Pos{4, 90, 4}}
	p, d := machineWorldOf(t, func(s *Setup) {
		_ = OnItemSpawn(s, func(e *ItemSpawnEvent) { m.thrown += int(e.Item.stack.Count); e.Cancel() }, Normal)
	})
	m.p = p
	p.s.farm = farm.NewTicker(p.s.reg, nil, nil)
	freeze(d)
	runIn(t, d, func(r *world.Region) { m.r = r; fn(m) })
}

// TestDropperKeepsWhatHasNoRoom checks a dropper facing a full container or a composter throws nothing out, and that one
// facing air does.
func TestDropperKeepsWhatHasNoRoom(t *testing.T) {
	east := map[string]any{statename.FacingDirection: int32(cube.FaceEast)}
	emerald := ItemStack{Name: itemname.Emerald, Count: 5}
	machineSceneOf(t, func(m *machineScene) {
		front := m.at.Side(cube.FaceEast)
		for name, want := range map[string]int{blockname.Air: 1, blockname.Chest: 0, blockname.Composter: 0, blockname.Furnace: 0} {
			setNamed(t, m.p, m.r, front, name, nil)
			if name == blockname.Chest {
				inv := m.p.s.chestAt(m.r, front).Inventory(m.r)
				for i := range inv.Size() {
					inv.SetItem(i, ItemStack{Name: itemname.Stick, Count: 64})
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
		setNamed(t, m.p, m.r, front, blockname.Hopper, nil)
		m.fire(t, blockname.Dropper, map[string]any{statename.FacingDirection: int32(cube.FaceEast)}, ItemStack{Name: itemname.Emerald, Count: 5})
		to := m.p.s.chestAt(m.r, front)
		if want := m.p.s.redstone.Get().Hopper.FirstItemCooldown; to.Inventory(m.r).Item(0).Count != 1 || to.cooldown != want {
			t.Errorf("hopper holds %+v and waits %d, want %d", to.Inventory(m.r).Item(0), to.cooldown, want)
		}
	})
}

// TestCrafterFillsRightSlots checks what a crafter makes goes where a dropper would put it: into a furnace from above as
// what is smelted, from the side only as fuel, into a pot, and into a composter only from above.
func TestCrafterFillsRightSlots(t *testing.T) {
	log, wheat := ItemStack{Name: blockname.OakLog, Count: 1}, ItemStack{Name: blockname.Wheat, Count: 1}
	down, east := map[string]any{statename.Orientation: "down_east"}, map[string]any{statename.Orientation: "east_up"}
	machineSceneOf(t, func(m *machineScene) {
		for _, c := range []struct {
			name   string
			face   cube.Face
			items  []ItemStack
			slot   int
			gets   uint8
			thrown int
		}{
			{blockname.Furnace, cube.FaceDown, []ItemStack{log}, furnaceInput, 4, 0},
			{blockname.Furnace, cube.FaceEast, []ItemStack{log}, furnaceFuel, 4, 0},
			{blockname.Furnace, cube.FaceEast, []ItemStack{wheat, wheat, wheat}, furnaceInput, 0, 1},
			{blockname.BrewingStand, cube.FaceEast, []ItemStack{log}, brewIngredient, 0, 4},
			{blockname.DecoratedPot, cube.FaceEast, []ItemStack{log}, 0, 4, 0},
			{blockname.Composter, cube.FaceEast, []ItemStack{wheat, wheat, wheat}, 0, 0, 1},
			{blockname.Composter, cube.FaceDown, []ItemStack{wheat, wheat, wheat}, 0, 0, 0},
		} {
			states, front := down, m.at.Side(c.face)
			if c.face == cube.FaceEast {
				states = east
			}
			setNamed(t, m.p, m.r, front, blockname.Air, nil)
			setNamed(t, m.p, m.r, front, c.name, nil)
			setNamed(t, m.p, m.r, m.at, blockname.Air, nil)
			m.fire(t, blockname.Crafter, states, c.items...)
			got := uint8(0)
			if to := m.p.s.chestAt(m.r, front); to != nil {
				got = to.Inventory(m.r).Item(c.slot).Count
			} else if pot, ok := DecoratedPotAt(m.r, front); ok {
				got = pot.item.Count
			}
			if got != c.gets || m.thrown != c.thrown {
				t.Errorf("%s from the %v: slot %d got %d, threw %d; want %d and %d", c.name, c.face, c.slot, got, m.thrown, c.gets, c.thrown)
			}
			setNamed(t, m.p, m.r, front, blockname.Air, nil)
		}
	})
}

// TestDropperFillsCart checks a dropper facing a cart with a chest puts the item in the cart.
func TestDropperFillsCart(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	at := cube.Pos{10, y, 10}
	cart := p.s.SpawnMinecart(d, entityname.ChestMinecart, floorCenter(at.Side(cube.FaceEast)))
	waitRegion(t, d, func(r *world.Region) bool { return cart.entity.Region() == r && cart.cart.OnGround })
	runIn(t, d, func(r *world.Region) {
		m := &machineScene{p: p, r: r, at: at}
		m.fire(t, blockname.Dropper, map[string]any{statename.FacingDirection: int32(cube.FaceEast)}, ItemStack{Name: itemname.Emerald, Count: 5})
		if in := cart.chest.Inventory(r).Item(0); in.Name != itemname.Emerald || in.Count != 1 {
			t.Errorf("the cart holds %+v", in)
		}
	})
}
