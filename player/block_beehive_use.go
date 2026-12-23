package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Harvesting and breaking hives, matching BDS 1.26.60's beehive block: shears take three
// honeycomb and a glass bottle takes a honey bottle from a full hive, angering the bees inside
// unless a lit campfire smokes it from below; breaking a hive without Silk Touch angers them
// too, and a burning hive lets them out. Bees sensing their hive broken is the block_sensor
// (blockBrokenNearMobs).
//
// A hive item keeps its bees and honey (block_beehive_item.go), and dispensers harvest full hives too
// (dispenseShears, bottleHive).

// The numbers of harvesting a hive.
const (
	// hiveCombs is how many honeycomb shears take.
	hiveCombs = 3
	// hiveSmokeDepth is how far below a hive a campfire smokes it.
	hiveSmokeDepth = 5
	// gameEventShear is the shear game event.
	gameEventShear int32 = 59
	// soundHoneyBottle is the sound BDS plays for a honey bottle taken (level sound 90).
	soundHoneyBottle = packet.SoundEventBucketFillWater
)

// hiveSoundOffset is where BDS plays the harvest sounds: the block's corner plus one on each
// axis, half added twice.
var hiveSoundOffset = mgl32.Vec3{1, 1, 1}

// useBeehive is the hive's use: shears or a glass bottle on a full hive harvest it. Anything
// else leaves the click to the held item.
func (p *Player) useBeehive(r *world.Region, u *BlockUse) bool {
	held := u.Item
	if held.Name != itemname.Shears && held.Name != itemname.GlassBottle {
		return false
	}
	level, _ := p.s.reg.Blocks.States(u.Block)[statename.HoneyLevel].(int32)
	if level < hiveHoneyMax {
		return false
	}
	pos := u.Pos
	if !p.s.hiveSmoked(r, pos) {
		if h, ok := BeehiveAt(r, pos); ok {
			h.evictAll(r, pos, true)
		}
	}
	if held.Name == itemname.Shears {
		p.shearHive(r, pos)
		p.s.setHoneyLevel(r, pos, 0)
		return true
	}
	p.bottleHoney(r, pos)
	p.s.setHoneyLevel(r, pos, 0)
	p.sendFact(&protocol.ExtractHoneyEvent{})
	return true
}

// shearHive throws out three honeycomb, wears the shears and plays the shear sound.
func (p *Player) shearHive(r *world.Region, pos cube.Pos) {
	p.s.dropHoneycomb(r, pos)
	p.hurtHeld(1)
	playSound(r, pos, soundEvent{name: packet.SoundEventBeehiveShear, pos: blockVec(pos).Add(hiveSoundOffset), extra: -1}, nil)
	p.s.postBlockGameEvent(r, gameEventShear, pos, p, 0, false)
}

// dropHoneycomb throws out a sheared hive's three honeycomb, one at a time, as BDS does.
func (s *Host) dropHoneycomb(r *world.Region, pos cube.Pos) {
	if !s.rules().DoTileDrops {
		return
	}
	if comb, ok := s.NewItem(itemname.Honeycomb, 1, 0); ok {
		for range hiveCombs {
			s.throwBlockDrop(r, NewBlockDrop(pos, comb))
		}
	}
}

// throwBlockDrop spawns a block drop as an item.
func (s *Host) throwBlockDrop(r *world.Region, d BlockDrop) {
	s.spawnItemFor(r, d.Stack, d.Pos, d.Velocity, d.PickupDelay, 0)
}

// bottleHoney swaps one glass bottle for a honey bottle (creative keeps the bottle).
func (p *Player) bottleHoney(r *world.Region, pos cube.Pos) {
	playSound(r, pos, soundEvent{name: soundHoneyBottle, pos: blockVec(pos).Add(hiveSoundOffset), extra: -1}, nil)
	if honey, ok := p.s.NewItem(itemname.HoneyBottle, 1, 0); ok {
		(&cauldronUse{p: p}).give(honey, 1)
	}
	p.s.postBlockGameEvent(r, gameEventFluidPickup, pos, p, 0, false)
	p.flush()
}

// hiveSmoked is BDS's campfire check: going down from the block under the hive through air,
// up to five blocks, the first other block is a lit campfire or soul campfire.
func (s *Host) hiveSmoked(r *world.Region, pos cube.Pos) bool {
	air := s.reg.Blocks.Air()
	for i := 1; i <= hiveSmokeDepth; i++ {
		b, ok := r.Block(pos.Add(cube.Pos{0, -i, 0}), 0)
		if !ok {
			return false
		}
		if b == air {
			continue
		}
		if !isCampfireName(s.reg.Blocks.Name(b)) {
			return false
		}
		out, _ := s.reg.Blocks.States(b)[statename.Extinguished].(uint8)
		return out == 0
	}
	return false
}

// hiveWillDestroy is the hive's playerWillDestroy: a survival player breaking it without Silk
// Touch (or holding an enchanted book) angers every bee inside.
func (p *Player) hiveWillDestroy(r *world.Region, pos cube.Pos, block uint32) {
	if !isHiveName(p.s.reg.Blocks.Name(block)) || p.creative() {
		return
	}
	held := p.inventory.main[p.inventory.held]
	if held.Name != itemname.EnchantedBook && hasEnchant(held, enchantSilkTouch) {
		return
	}
	if h, ok := BeehiveAt(r, pos); ok {
		h.evictAll(r, pos, true)
	}
}

// BlockBurning is fire about to burn the block away: a hive lets its bees out, fleeing it, as
// BDS's fire does. Runs: owner of the region.
func (s *Host) BlockBurning(r *world.Region, pos cube.Pos, block uint32) {
	if !isHiveName(s.reg.Blocks.Name(block)) {
		return
	}
	if h, ok := BeehiveAt(r, pos); ok {
		h.evictAll(r, pos, false)
	}
}

// blockBrokenNearMobs tells the mobs near a broken block, for their minecraft:block_sensor:
// a bee hears its hive broken.
func (s *Host) blockBrokenNearMobs(r *world.Region, pos cube.Pos, by *Player) {
	const reach = 32 // wider than any vanilla sensor radius (16)
	sc := s.scratch()
	defer sc.done()
	c := blockCenter(pos)
	sc.list = r.AppendActorsTouching(sc.list, c.Sub(mgl32.Vec3{reach, reach, reach}), c.Add(mgl32.Vec3{reach, reach, reach}), 0)
	var src behavior.Actor
	if by != nil {
		src = actorOf(by.entity)
	}
	p := behavior.Pos{X: int32(pos[0]), Y: int32(pos[1]), Z: int32(pos[2])} //nolint:gosec // block coordinates fit int32
	for _, e := range sc.list {
		if o, ok := e.Owner().(*Mob); ok && !o.gone {
			o.m.BlockBroken(r, p, src)
		}
	}
}
