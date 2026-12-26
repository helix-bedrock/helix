package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// crafterEjectHeight is how far above the bottom of a crafter what it throws out starts.
const crafterEjectHeight = 0.3

// crafter turns a crafter as BDS places it. Its side is the opposite of the way
// the player looks: looking down at it or up at it from close by turns the crafter to the
// player, with the top as the way the player faces.
func (s *placeState) crafter() {
	face := direction.FromYaw(s.yaw).Opposite().Face()
	tilt := container.CrafterLevel
	if at := s.pl.Player.entity.Position(); absInt(int(floorInt(at[0]))-s.pl.Pos[0]) <= 1 && absInt(int(floorInt(at[2]))-s.pl.Pos[2]) <= 1 {
		y := float32(s.pl.Pos[1])
		switch {
		case s.feet > y:
			tilt = container.CrafterUp
		case y > s.feet+playerHeight:
			tilt = container.CrafterDown
		}
	}
	s.states[statename.Orientation] = container.CrafterOrientation(face, tilt)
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
	return container.CrafterFront(name)
}

// crafterSlotOff reports whether the player has a crafter open whose slot is turned off.
// Runs: the player's region.
func (p *Player) crafterSlotOff(slot byte) bool {
	if p.window.kind != ContainerCrafter || p.entity == nil || slot >= container.CrafterSize {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	c := p.windowChest(r)
	return c != nil && c.machine != nil && c.machine.crafter && c.crafter.SlotOff(int(slot))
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
	s, items := c.s, c.items[:container.CrafterSize]
	if container.SlotsEmpty(items) {
		return nil
	}
	grid := crafting.Grid{Items: make([]crafting.Item, container.CrafterSize), Width: container.CrafterGridWidth}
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
	for i := range container.CrafterSize {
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
	if c == nil || c.pos != pos || c.machine == nil || !c.machine.crafter || pk.Slot >= container.CrafterSize {
		return
	}
	if pk.Disabled && !c.items[pk.Slot].Empty() {
		return
	}
	was := c.crafter.SlotOff(int(pk.Slot))
	if was == pk.Disabled {
		return
	}
	c.crafter.Toggle(int(pk.Slot))
	c.changed = true
	r.SaveBlockEntity(pos)
}
