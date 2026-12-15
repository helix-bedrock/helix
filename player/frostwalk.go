package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/block/frostedice"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Frost Walker, matching BDS 1.26.70: boots with it freeze still water under a mob or player
// walking on the ground.
//
//   - It runs for a mob or player on the ground that rides nothing, on a
//     tick its feet moved into another block, or the tick it landed (it was not on the
//     ground the tick before). Standing still or jumping does nothing. A spectator player
//     is skipped, its last block and ground kept as they were.
//   - The radius is the enchantment level plus 2, at most 16. Every block in the layer under
//     the feet whose centre is less than the radius from the feet, counted across only (x
//     and z), turns into frosted ice when it is water with depth 0 (not waterlogged), air is
//     above it, and nothing that blocks building is in it (as placing a block checks).
//   - The ice then ticks and melts by itself (the frostedice package): CrackFrostedIce.

const (
	nameFrostedIce = frostedice.Name
	// frostWalkMaxRadius is the largest radius, whatever the level.
	frostWalkMaxRadius = 16
	// frostWalkBaseRadius is added to the level.
	frostWalkBaseRadius = 2
	// materialWater is BDS's water MaterialType.
	materialWater = 5
)

// frostWalk is what an entity's Frost Walker keeps between ticks: the block its feet were in
// and whether it was on the ground (BDS's previous position and was-on-ground flag), and a
// scratch list for the building check.
type frostWalk struct {
	block          cube.Pos
	onGround, seen bool
	near           []*world.Entity
}

// step runs Frost Walker for an entity with its feet at feet this tick. Every tick, on the
// ground or not, so the last tick's block and ground are known. Runs: owner of the region.
func (s *Host) frostWalkStep(r *world.Region, f *frostWalk, feet mgl32.Vec3, onGround, riding bool, boots ItemStack) {
	block := world.BlockAt(feet)
	// BDS starts an entity on the ground with its last position where it is.
	moved := f.seen && block != f.block
	was := !f.seen || f.onGround
	f.block, f.onGround, f.seen = block, onGround, true
	if !onGround || riding || !moved && was {
		return
	}
	lvl, ok := firstEnchantLevel(boots, enchantFrostWalker)
	if !ok {
		return
	}
	radius := min(int(lvl)+frostWalkBaseRadius, frostWalkMaxRadius)
	if radius <= 0 {
		return
	}
	s.freezeWater(r, f, feet, radius)
}

// freezeWater turns the still water in the layer under feet within radius into frosted ice.
func (s *Host) freezeWater(r *world.Region, f *frostWalk, feet mgl32.Vec3, radius int) {
	blocks := s.reg.Blocks
	ice, ok := blocks.Block(nameFrostedIce)
	if !ok {
		return
	}
	air := blocks.Air()
	fx, fz := int(math.Floor(float64(feet[0]))), int(math.Floor(float64(feet[2])))
	y := int(math.Floor(float64(feet[1]))) - 1
	r2 := float32(radius * radius)
	for x := fx - radius; x <= fx+radius; x++ {
		for z := fz - radius; z <= fz+radius; z++ {
			dx, dz := float32(x)+0.5-feet[0], float32(z)+0.5-feet[2]
			if dx*dx+dz*dz >= r2 {
				continue
			}
			pos := cube.Pos{x, y, z}
			if above, ok := r.Block(pos.Side(cube.FaceUp), 0); !ok || above != air {
				continue
			}
			if b, ok := r.Block(pos, 0); !ok || !s.stillWater(b) {
				continue
			}
			if s.obstructedIn(r, pos, ice, &f.near) {
				continue
			}
			if r.SetBlock(pos, 0, ice) {
				r.UpdateNeighbours(pos)
			}
		}
	}
}

// stillWater reports water of depth 0: BDS's water material with liquid_depth 0.
func (s *Host) stillWater(b uint32) bool {
	if s.reg.Blocks.Properties(b).Material != materialWater {
		return false
	}
	depth, _ := s.reg.Blocks.States(b)[statename.LiquidDepth].(int32)
	return depth == 0
}

// firstEnchantLevel is the level of the first enchantment id on s, ok false without it.
func firstEnchantLevel(s ItemStack, id int16) (int16, bool) {
	l, _ := unpacked(s.Tag[nbtkey.Ench]).([]any)
	for _, x := range l {
		e, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if v, _ := e[nbtkey.ID].(int16); v == id {
			lvl, _ := e[nbtkey.EnchLevel].(int16)
			return lvl, true
		}
	}
	return 0, false
}

// CrackFrostedIce implements frostedice.Ice: the shared crack step, melting into water.
// Runs: owner of the region.
func (s *Host) CrackFrostedIce(r *world.Region, pos cube.Pos, block uint32) {
	age, ok := s.iceAge(block, nameFrostedIce)
	if !ok {
		return
	}
	water, ok := s.reg.Blocks.Block(blockname.Water)
	if !ok {
		return
	}
	s.crackIce(r, pos, block, age, true, nameFrostedIce, water)
}

// iceLeft is plain and frosted ice's shared playerWillDestroy, matching BDS 1.26.70: a player
// who is not in creative mining it, without Silk Touch (Silk Touch on an enchanted book does not
// count), outside the Nether, leaves water when the block under it is liquid or blocks
// motion. ok is false when it leaves the usual air.
func (p *Player) iceLeft(r *world.Region, pos cube.Pos, block uint32) (water uint32, ok bool) {
	blocks := p.s.reg.Blocks
	if name := blocks.Name(block); name != nameFrostedIce && name != blockname.Ice || p.creative() {
		return 0, false
	}
	if held := p.inventory.main[p.inventory.held]; held.Name != itemname.EnchantedBook && hasEnchant(held, enchantSilkTouch) {
		return 0, false
	}
	if r.Dimension() == p.s.nether {
		return 0, false
	}
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok || blocks.Properties(below).MaterialFlags&(data.MaterialLiquid|data.MaterialBlocksMotion) == 0 {
		return 0, false
	}
	return blocks.Block(blockname.Water)
}

// tickFrostWalk is a player's Frost Walker. A spectator (by its own or the default game
// mode) is skipped entirely, so the last block and ground are kept from before, matching
// BDS 1.26.70. Runs: the player's region, once a tick.
func (p *Player) tickFrostWalk(r *world.Region) {
	if p.spectating() {
		return
	}
	on := p.entity.OnGround()
	p.s.frostWalkStep(r, &p.frost, p.feet(), on, p.vehicle != nil, p.inventory.armor[armorFeet])
}

// tickFrostWalk is a mob's Frost Walker. Runs: Apply.
func (m *Mob) tickFrostWalk(r *world.Region, feet mgl32.Vec3, onGround bool) {
	boots, _ := m.m.Equipment(mob.EquipFeet).Data.(ItemStack)
	m.s.frostWalkStep(r, &m.frost, feet, onGround && !m.Dead(), m.m.Vehicle() != behavior.NoID, boots)
}
