package player

import (
	"slices"

	"maps"
	"math/bits"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// BDS's names and numbers for a crafter.
const (
	crafterSize        = 9
	crafterGridWidth   = 3
	disabledSlotsTag   = "disabled_slots"
	allCrafterSlots    = 1<<crafterSize - 1
	crafterEjectHeight = 0.3
)

// crafterOrientations is BDS's orientation state, in its order: the first part is the way
// the crafter faces.
var crafterOrientations = [...]string{
	statename.ValueDownEast, statename.ValueDownNorth, statename.ValueDownSouth, statename.ValueDownWest, statename.ValueUpEast, statename.ValueUpNorth, statename.ValueUpSouth, statename.ValueUpWest,
	statename.ValueWestUp, statename.ValueEastUp, statename.ValueNorthUp, statename.ValueSouthUp,
}

// Which of a side's orientations a crafter is placed in: looking down at it or up at it
// from close by turns the crafter to the player, with the top as the way the player faces.
var (
	crafterDownOf = map[cube.Face]int{cube.FaceNorth: 1, cube.FaceSouth: 2, cube.FaceWest: 3, cube.FaceEast: 0}
	crafterUpOf   = map[cube.Face]int{cube.FaceNorth: 5, cube.FaceSouth: 6, cube.FaceWest: 7, cube.FaceEast: 4}
	crafterSideOf = map[cube.Face]int{cube.FaceNorth: 10, cube.FaceSouth: 11, cube.FaceWest: 8, cube.FaceEast: 9}
)

// crafter is BDS's getPlacementBlock for a crafter. Its table is by the opposite of the way
// the player looks.
func (s *placeState) crafter() {
	face := direction.FromYaw(s.yaw).Opposite().Face()
	table := crafterSideOf
	if at := s.pl.Player.entity.Position(); absInt(int(floorInt(at[0]))-s.pl.Pos[0]) <= 1 && absInt(int(floorInt(at[2]))-s.pl.Pos[2]) <= 1 {
		y := float32(s.pl.Pos[1])
		switch {
		case s.feet > y:
			table = crafterUpOf
		case y > s.feet+playerHeight:
			table = crafterDownOf
		}
	}
	s.states[statename.Orientation] = crafterOrientations[table[face]]
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// crafterFace is the way a crafter faces, down if its state is not one of BDS's.
func (s *Host) crafterFace(block uint32) cube.Face {
	name, _ := s.reg.Blocks.States(block)[statename.Orientation].(string)
	first, _, _ := strings.Cut(name, "_")
	face, _ := direction.ParseFace(first)
	return face
}

// crafterTakes is BDS's canPlaceItem for a crafter: never a disabled slot, an empty one
// always, and a slot holding the same item only if it is not full and no later enabled slot
// is empty or holds less of it. That spreads items evenly over the grid.
func (c *Chest) crafterTakes(slot int, s ItemStack) bool {
	if c.slotDisabled(slot) {
		return false
	}
	cur := c.items[slot]
	if cur.Empty() {
		return true
	}
	if !cur.StacksWith(s) || cur.Count >= cur.MaxStack(c.s.reg) {
		return false
	}
	for i := slot + 1; i < crafterSize; i++ {
		if c.slotDisabled(i) {
			continue
		}
		if later := c.items[i]; later.Empty() || cur.Count > later.Count && later.StacksWith(cur) {
			return false
		}
	}
	return true
}

// crafterSlotOff reports whether the player has a crafter open whose slot is turned off.
// Runs: the player's region.
func (p *Player) crafterSlotOff(slot byte) bool {
	if p.window.kind != ContainerCrafter || p.entity == nil || slot >= crafterSize {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	c := p.windowChest(r)
	return c != nil && c.machine != nil && c.machine.crafter && c.slotDisabled(int(slot))
}

// slotDisabled says the crafter's slot is turned off.
func (c *Chest) slotDisabled(slot int) bool { return c.disabled&(1<<slot) != 0 }

// crafterSignal is BDS's comparator reading of a crafter: disabled slots and filled ones.
func (c *Chest) crafterSignal() int32 {
	if c.disabled&allCrafterSlots == allCrafterSlots {
		return crafterSize
	}
	n := bits.OnesCount16(c.disabled & allCrafterSlots)
	for i := range crafterSize {
		if !c.items[i].Empty() {
			n++
		}
	}
	return int32(n) //nolint:gosec // at most 18
}

// setBlockState changes one state of the block at pos, telling no neighbours: BDS's flag 2.
func (c *Chest) setBlockState(r *world.Region, pos cube.Pos, key string, v any) {
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	blocks := c.s.reg.Blocks
	states := maps.Clone(blocks.States(block))
	if _, has := states[key]; !has {
		return
	}
	states[key] = v
	if next, ok := blocks.StateID(blocks.Name(block), states); ok {
		r.SetBlock(pos, 0, next)
	}
}

// tickCrafter takes a crafter out of the look it has after crafting.
func (c *Chest) tickCrafter(r *world.Region, pos cube.Pos) {
	if c.crafting <= 0 {
		return
	}
	c.crafting--
	if c.crafting == 0 {
		c.setBlockState(r, pos, statename.Crafting, uint8(0))
	}
}

// crafterResults is what the grid makes once: the first recipe of a crafting table that
// fits it, or else the first special recipe that does. None for no recipe.
func (c *Chest) crafterResults() []ItemStack {
	s, items := c.s, c.items[:crafterSize]
	if !slices.ContainsFunc(items, func(it ItemStack) bool { return !it.Empty() }) {
		return nil
	}
	grid := crafting.Grid{Items: make([]crafting.Item, crafterSize), Width: crafterGridWidth}
	for i := range items {
		grid.Items[i] = s.craftItem(items[i])
	}
	var made []ItemStack
	if recipe := s.Recipes().Find(craftingTableRecipes, grid); recipe != nil {
		for _, out := range recipe.Output {
			made = append(made, item.FromNetwork(s.reg, out))
		}
		if recipe.KeepsData {
			s.keepData(made, items)
		}
		return made
	}
	s.Recipes().FindSpecial(func(id uuid.UUID) bool {
		works := gridRecipeOf(id)
		if works == nil {
			return false
		}
		results := works(s, items)
		if len(results) != 0 {
			made = results
		}
		return len(results) != 0
	})
	return made
}

// craft is BDS's crafter tick: the grid's recipe goes into the container in front, and
// what has no room flies out with smoke and a sound. Each filled slot then loses one. A grid
// with no recipe only makes the fail sound.
func (c *Chest) craft(r *world.Region, pos cube.Pos, block uint32) {
	s := c.s
	made := c.crafterResults()
	if len(made) == 0 {
		playSound(r, pos, soundEvent{name: packet.SoundEventCrafterFail, pos: blockVec(pos), extra: -1}, nil)
		return
	}
	face := s.crafterFace(block)
	front := pos.Side(face)
	to, hasTarget := s.machineTargetAt(r, front)
	results := make([]ItemStack, 0, len(made))
	for _, out := range made {
		left := s.freshStack(out)
		for hasTarget && !left.Empty() && c.giveOne(r, to, left) {
			left.Count--
		}
		if !hasTarget && face == cube.FaceDown && s.farm != nil {
			left.Count -= uint8(s.farm.Compost(r, front, left.Name, int(left.Count))) //nolint:gosec // at most the count
		}
		if !left.Empty() {
			results = append(results, left)
		}
	}
	if len(results) != 0 {
		c.throwResults(r, pos, face, results)
	}
	for i := range crafterSize {
		if it := c.items[i]; !it.Empty() {
			it.Count--
			c.Inventory(r).SetItem(i, it)
		}
	}
	c.crafting = c.s.redstone.Get().Crafter.ShowTicks
	c.setBlockState(r, pos, statename.Crafting, uint8(1))
}

// throwResults throws what a crafter made out of its front.
func (c *Chest) throwResults(r *world.Region, pos cube.Pos, face cube.Face, results []ItemStack) {
	dir := faceVec(face)
	at := blockVec(pos).Add(mgl32.Vec3{0.5, crafterEjectHeight, 0.5}).Add(dir.Mul(ejectReach))
	levelEvent(r, pos, at, packet.LevelEventParticlesShootWhiteSmoke, int32(dir[0])+3*int32(dir[2])+4)
	playSound(r, pos, soundEvent{name: packet.SoundEventCrafterCraft, pos: blockVec(pos), extra: -1}, nil)
	for _, stack := range results {
		c.s.eject(r, stack, pos, dir, at)
		if stack.Name == blockname.Crafter && c.s.keepsAchievements() {
			awardCrafter(r, pos)
		}
	}
}

// handleToggleCrafterSlot is BDS's handler for turning a crafter's slot on or off: the
// crafter must be the one this player has open, and a filled slot cannot be turned off.
func handleToggleCrafterSlot(p *Player, pk *packet.PlayerToggleCrafterSlotRequest) {
	if p.entity == nil || !p.window.open || p.window.inv == nil || !p.abilities.Flag(AbilityOpenContainers) {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	pos := cube.Pos{int(pk.PosX), int(pk.PosY), int(pk.PosZ)}
	c := p.windowChest(r)
	if c == nil || c.pos != pos || c.machine == nil || !c.machine.crafter || pk.Slot >= crafterSize {
		return
	}
	if pk.Disabled && !c.items[pk.Slot].Empty() {
		return
	}
	was := c.slotDisabled(int(pk.Slot))
	if was == pk.Disabled {
		return
	}
	c.disabled ^= 1 << pk.Slot
	c.changed = true
	r.SaveBlockEntity(pos)
}
