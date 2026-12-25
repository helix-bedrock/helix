package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
)

const (
	// bottleCloudReach is how far past the player's box, on x and z, a glass bottle looks
	// for a dragon's breath cloud. The box is not grown upward or downward.
	bottleCloudReach = 10
	// cloudHeight is a cloud's box height, as BDS sizes it: radius*2 wide and this tall.
	cloudHeight = 0.5
)

// fillBottle is BDS's glass bottle used on a block: a dragon's breath cloud whose current
// radius covers the click point on x and z gives a bottle of dragon's breath and shrinks by
// its pickup change; failing that, a still water block clicked gives a water bottle and is
// left as it was. One bottle is used (not with instant build) and the filled one replaces
// it, or goes into the inventory, or drops. False if nothing was filled.
func (p *Player) fillBottle(r *world.Region, clicked cube.Pos, click mgl32.Vec3) bool {
	if !p.inReach(clicked) {
		return false
	}
	// A cauldron takes the bottle itself; a bottle used on one fills nothing here.
	if b, ok := r.Block(clicked, 0); ok && p.s.reg.Blocks.Name(b) == blockname.Cauldron {
		return false
	}
	at := mgl32.Vec3{float32(clicked[0]) + click[0], float32(clicked[1]) + click[1], float32(clicked[2]) + click[2]}
	filled, sound := itemname.DragonBreath, packet.SoundEventBottleDragonBreath
	if c := p.breathCloudAt(r, at); c != nil {
		c.pickupCount++
		c.entity.Send(actorData(c.entity.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyDataPickupCount: c.pickupCount}))
	} else {
		b, ok := r.Block(clicked, 0)
		if !ok || p.s.reg.Blocks.Name(b) != blockname.Water {
			return false
		}
		filled, sound = itemname.Potion, packet.SoundEventBottleFill
	}
	p.giveFilledBottle(ItemStack{Name: filled, Count: 1})
	p.s.postGameEvent(r, gameevent.FluidPickup, at, p, 0, false)
	playSound(r, clicked, soundEvent{name: sound, pos: p.AttachPos(AttachBody), extra: -1}, nil)
	return true
}

// breathCloudAt is the first dragon's breath cloud in the player's box grown by
// bottleCloudReach on x and z whose current radius reaches at on x and z, nil if none.
func (p *Player) breathCloudAt(r *world.Region, at mgl32.Vec3) *AreaEffectCloud {
	lo, hi, ok := p.BlastBox()
	if !ok {
		return nil
	}
	lo[0], lo[2] = lo[0]-bottleCloudReach, lo[2]-bottleCloudReach
	hi[0], hi[2] = hi[0]+bottleCloudReach, hi[2]+bottleCloudReach
	breath := projectile.CloudParticle(dragonBreathName)
	found := r.AppendEntitiesIn(nil, lo[0], lo[2], hi[0], hi[2])
	for _, e := range found {
		c, ok := e.Owner().(*AreaEffectCloud)
		if !ok || c.gone || c.particle != breath {
			continue
		}
		radius := c.currentRadius(max(r.CurrentTick()-c.spawnTick, 0))
		pos := e.Position()
		if !shape.Overlaps(lo, hi, mgl32.Vec3{pos[0] - radius, pos[1], pos[2] - radius}, mgl32.Vec3{pos[0] + radius, pos[1] + cloudHeight, pos[2] + radius}) {
			continue
		}
		dx, dz := at[0]-pos[0], at[2]-pos[2]
		if dx*dx+dz*dz <= radius*radius {
			return c
		}
	}
	return nil
}

// muddyBlocks are the blocks a water bottle turns into mud.
var muddyBlocks = map[string]bool{blockname.Dirt: true, blockname.CoarseDirt: true, blockname.DirtWithRoots: true}

// makeMud turns the block at pos into mud if water does so, as BDS. False if it does not.
func (s *Host) makeMud(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	if !ok || !muddyBlocks[s.reg.Blocks.Name(b)] {
		return false
	}
	mud, ok := s.reg.Blocks.Block(blockname.Mud)
	if !ok || !r.SetBlock(pos, 0, mud) {
		return false
	}
	r.UpdateNeighbours(pos)
	return true
}

// pourBottle is BDS's water bottle, also a splash or lingering one, used on any side of a block
// that turns into mud: the bottle is left empty. False if nothing was poured.
func (p *Player) pourBottle(u *itemUseOn) bool {
	if u.held.Meta != potionWater || !p.inReach(u.clicked) || !p.s.makeMud(u.r, u.clicked) {
		return false
	}
	p.giveFilledBottle(ItemStack{Name: itemname.GlassBottle, Count: 1})
	p.s.postBlockGameEvent(u.r, gameevent.FluidPlace, u.clicked, p, 0, false)
	playSound(u.r, u.clicked, soundEvent{name: packet.SoundEventBottleEmpty, pos: blockVec(u.clicked), extra: -1}, nil)
	return true
}

// dispenseBottle is BDS's dispenser with a glass bottle facing still water, which fills it, or
// with a water bottle facing a block that turns into mud, which empties it. The changed bottle
// goes into the dispenser, or out of it when there is no room. False for anything else, so the
// item is dispensed as usual.
func (s *Host) dispenseBottle(d dispense) bool {
	changed := ""
	switch it := d.c.items[d.slot]; {
	case it.Name == itemname.GlassBottle:
		if b, ok := d.r.Block(d.front, 0); !ok || s.reg.Blocks.Name(b) != blockname.Water {
			return false
		}
		changed = itemname.Potion
		s.postBlockGameEvent(d.r, gameevent.FluidPickup, d.front, nil, 0, false)
	case it.Name == itemname.Potion && it.Meta == potionWater && s.makeMud(d.r, d.front):
		changed = itemname.GlassBottle
		s.postBlockGameEvent(d.r, gameevent.FluidPlace, d.front, nil, 0, false)
	default:
		return false
	}
	d.swapOne(ItemStack{Name: changed, Count: 1})
	playSound(d.r, d.pos, soundEvent{name: packet.SoundEventBlockClick, pos: d.mouth(), extra: -1}, nil)
	return true
}

// giveFilledBottle uses one held bottle, unless the player builds instantly, and gives
// filled, the bottle it became: in the bottle's place when that was the last one, else into the inventory or,
// when full, dropped.
func (p *Player) giveFilledBottle(filled ItemStack) {
	filled = p.s.freshStack(filled)
	inv := &p.inventory
	if !p.abilities.Flag(AbilityInstantBuild) && inv.main[inv.held].Count <= 1 {
		inv.main[inv.held] = filled
		p.sendHeld()
		p.sendEquipment()
		return
	}
	if !p.abilities.Flag(AbilityInstantBuild) {
		p.useHeld()
	}
	p.giveOrDrop(filled)
}
