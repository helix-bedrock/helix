package player

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/server/particle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Shears on blocks, from BDS 1.26.60. Mining speed and wear are block_mining.go's and
// item_durability.go's, cutting trip wire circuit's. The item's use on a block
// carves pumpkins. Honeycomb from hives is block_beehive_use.go, shearing mobs their
// minecraft:interact (mob_interact.go) and shears in a dispenser item_shears.go.

// carvedFacing is BDS's table from the face clicked to the carved face: the
// face carved looks out of the side clicked. The top and bottom have none, and BDS then
// places the carved pumpkin's default state.
var carvedFacing = [...]string{cube.FaceNorth: "north", cube.FaceSouth: "south", cube.FaceWest: "west", cube.FaceEast: "east"}

// useShearsOn is ShearsItem's use on a block: a pumpkin becomes a carved pumpkin facing the
// clicked side and throws out one pumpkin seed; the shears wear by 1 and the carve sound
// plays at the block's centre. False for any other block.
func (p *Player) useShearsOn(r *world.Region, clicked cube.Pos, face int32) bool {
	blocks := p.s.reg.Blocks
	b, ok := r.Block(clicked, 0)
	if !ok || blocks.Name(b) != blockname.Pumpkin {
		return false
	}
	carved, ok := blocks.Block(blockname.CarvedPumpkin)
	if !ok {
		return false
	}
	if f := int(face); f >= 0 && f < len(carvedFacing) && carvedFacing[f] != "" {
		states := map[string]any{}
		for k, v := range blocks.States(carved) {
			states[k] = v
		}
		states[statename.CardinalDirection] = carvedFacing[f]
		if id, ok := blocks.StateID(blockname.CarvedPumpkin, states); ok {
			carved = id
		}
	}
	if r.SetBlock(clicked, 0, carved) {
		r.UpdateNeighbours(clicked)
	}
	if seed, ok := p.s.NewItem(itemname.PumpkinSeeds, 1, 0); ok {
		d := NewBlockDrop(clicked, seed)
		p.s.spawnItemFor(r, d.Stack, d.Pos, d.Velocity, d.PickupDelay, 0)
	}
	p.hurtHeld(1)
	playSound(r, clicked, soundEvent{name: packet.SoundEventPumpkinCarve, pos: blockCenter(clicked), extra: -1}, nil)
	return true
}

// Shears in a dispenser, measured on BDS 1.26.70. One firing does the first of these that
// applies to the block in front:
//
//   - a full beehive or bee nest gives its three honeycomb (its bees stay inside);
//   - the first entity there on a lead, or holding leads (a mob, a boat, a player, a fence's
//     knot), has all of them cut, each lead dropping at what was tied;
//   - the first mob there that can be sheared is, like a player shearing it: a sheep, a snow
//     golem, a mooshroom, a bogged or a sulfur cube, not a baby and not sheared already. A
//     sulfur cube counts even when it carries no block.
//
// The shears then wear by 1, vanishing without a sound when they break. When nothing applies
// they stay in the dispenser as they are, and only the smoke shows: BDS never throws shears
// out. Two dispensers firing at one mob in the same tick both shear it, as on BDS, since the
// mob counts as sheared from its next tick.

// The numbers of shears in a dispenser.
const (
	// shearSearchGrow widens the chunks searched for entities, so one standing in the next
	// chunk but reaching into the block is found. The widest vanilla mobs reach 2 blocks from
	// their middle, but for the ender dragon, which can be neither led nor sheared.
	shearSearchGrow = 2
	// cutLeadUp is how far above a mob's or boat's position its cut lead drops.
	cutLeadUp = 1
	// mooshroomBurstParticle is the particle type of the burst as a mooshroom becomes a cow.
	mooshroomBurstParticle = "largeexplode"
	// variantBrownMooshroom is the brown mooshroom's variant.
	variantBrownMooshroom = 1
)

// mobShear is what a dispenser's shears do to one mob type.
type mobShear struct {
	// event is the event of the mob's file that shears it.
	event string
	// table is the loot table thrown out, none for a mob whose event drops the item itself.
	table string
}

// dispensedShear is what a dispenser's shears do to the mob, false for a mob they do nothing
// to.
func dispensedShear(o *Mob) (mobShear, bool) {
	switch o.m.Type() {
	case entityname.Sheep:
		return mobShear{event: "minecraft:on_sheared", table: "loot_tables/entities/sheep_shear.json"}, true
	case entityname.SnowGolem:
		return mobShear{event: "minecraft:on_sheared", table: "loot_tables/entities/snow_golem_shear.json"}, true
	case entityname.Bogged:
		return mobShear{event: "be_sheared", table: "loot_tables/entities/bogged_shear.json"}, true
	case entityname.SulfurCube:
		return mobShear{event: "minecraft:on_sheared"}, true
	case entityname.Mooshroom:
		if o.m.Variant() == variantBrownMooshroom {
			return mobShear{event: "become_cow", table: "loot_tables/entities/brown_mooshroom_shear.json"}, true
		}
		return mobShear{event: "become_cow", table: "loot_tables/entities/mooshroom_shear.json"}, true
	}
	return mobShear{}, false
}

// dispenseShears is shears fired from a dispenser. False if the item is not shears; shears
// are always dealt with here, so never thrown out.
func (s *Host) dispenseShears(d dispense) bool {
	it := d.c.items[d.slot]
	if it.Name != itemname.Shears {
		return false
	}
	sound := packet.SoundEventShear
	switch {
	case s.shearFullHive(d.r, d.front):
		sound = packet.SoundEventBeehiveShear
	case s.shearInFront(d):
	default:
		return true
	}
	if changed, _ := s.game.wearStack(&it, 1, lootRandom{}); changed {
		d.c.Inventory(d.r).SetItem(d.slot, it)
	}
	playSound(d.r, d.front, soundEvent{name: sound, pos: d.mouth(), extra: -1}, nil)
	playSound(d.r, d.front, soundEvent{name: packet.SoundEventBlockClick, pos: blockCenter(d.front), extra: -1}, nil)
	s.postBlockGameEvent(d.r, gameEventShear, d.front, nil, 0, false)
	return true
}

// fullHive reports a beehive or bee nest at pos full of honey.
func (s *Host) fullHive(r *world.Region, pos cube.Pos) bool {
	block, ok := r.Block(pos, 0)
	if !ok || !isHiveName(s.reg.Blocks.Name(block)) {
		return false
	}
	level, _ := s.reg.Blocks.States(block)[statename.HoneyLevel].(int32)
	return level >= hiveHoneyMax
}

// shearFullHive takes the honeycomb out of the hive at pos, if it is full.
func (s *Host) shearFullHive(r *world.Region, pos cube.Pos) bool {
	if !s.fullHive(r, pos) {
		return false
	}
	s.dropHoneycomb(r, pos)
	s.setHoneyLevel(r, pos, 0)
	return true
}

// shearInFront cuts the leads of the first entity in the block in front that has any, or
// else shears the first mob there that can be. False if there was neither.
func (s *Host) shearInFront(d dispense) bool {
	lo := blockVec(d.front)
	hi := lo.Add(mgl32.Vec3{1, 1, 1})
	found := d.r.AppendActorsTouching(nil, lo, hi, shearSearchGrow)
	for _, e := range found {
		if entityTouches(e, lo, hi) && s.cutLeads(d.r, e) {
			return true
		}
	}
	for _, e := range found {
		if o, ok := e.Owner().(*Mob); ok && entityTouches(e, lo, hi) && s.shearMob(d.r, o) {
			return true
		}
	}
	return false
}

// entityTouches reports an entity a dispenser's shears can act on whose box touches lo to hi.
func entityTouches(e *world.Entity, lo, hi mgl32.Vec3) bool {
	var blo, bhi mgl32.Vec3
	switch o := e.Owner().(type) {
	case *Mob:
		var ok bool
		if blo, bhi, ok = o.mobBox(); !ok || o.gone {
			return false
		}
	case *Boat:
		if o.gone {
			return false
		}
		blo, bhi = vehicle.BoatBox(e.Position())
	case *LeashKnot:
		if o.gone {
			return false
		}
		b := knotActor{pos: vec(e.Position())}.Box()
		blo, bhi = mglVec(b.Min), mglVec(b.Max)
	case *Player:
		if o.spectating() {
			return false
		}
		at := e.Position()
		blo = mgl32.Vec3{at[0] - playerHalfWidth, at[1] - posHeight, at[2] - playerHalfWidth}
		bhi = mgl32.Vec3{at[0] + playerHalfWidth, blo[1] + playerHeight, at[2] + playerHalfWidth}
	default:
		return false
	}
	return boxesTouch(lo, hi, blo, bhi)
}

// cutLeads cuts the entity's own lead and every lead it holds; each drops cutLeadUp above
// what was tied. False if there were none.
func (s *Host) cutLeads(r *world.Region, e *world.Entity) bool {
	cut := false
	switch o := e.Owner().(type) {
	case *Mob:
		cut = s.cutMobLead(r, o)
	case *Boat:
		cut = s.cutBoatLead(r, o)
	}
	id := behavior.ID(e.UniqueID())
	for _, o := range s.leashedTo(r, id) {
		cut = s.cutMobLead(r, o) || cut
	}
	for _, b := range s.boatsLeashedTo(r, id) {
		cut = s.cutBoatLead(r, b) || cut
	}
	return cut
}

// cutMobLead takes the mob off its lead, which drops above it. False if it is on none.
func (s *Host) cutMobLead(r *world.Region, o *Mob) bool {
	holder := o.m.LeashHolder()
	if holder == behavior.NoID {
		return false
	}
	o.m.Unleash(false)
	s.dropCutLead(r, o.entity.Position(), holder)
	return true
}

// cutBoatLead takes the boat off its lead, which drops above it. False if it is on none.
func (s *Host) cutBoatLead(r *world.Region, b *Boat) bool {
	holder := b.leashHolder
	if holder == behavior.NoID {
		return false
	}
	b.setLeashHolder(behavior.NoID)
	s.dropCutLead(r, b.entity.Position(), holder)
	return true
}

// dropCutLead drops a cut lead above at, and breaks the knot that held it, with its sound,
// once nothing is tied there any more.
func (s *Host) dropCutLead(r *world.Region, at mgl32.Vec3, holder behavior.ID) {
	s.spawnMobDrop(r, ItemStack{Name: itemname.Lead, Count: 1}, at.Add(mgl32.Vec3{0, cutLeadUp, 0}))
	if k := s.knotByID(r, holder); k != nil && len(s.leashedTo(r, holder)) == 0 && len(s.boatsLeashedTo(r, holder)) == 0 {
		k.Break(r)
	}
}

// shearMob shears the mob as a dispenser does: the event of its file, then the same loot a
// player shearing it gets. False if it cannot be sheared now.
func (s *Host) shearMob(r *world.Region, o *Mob) bool {
	how, ok := dispensedShear(o)
	if !ok || o.m.Baby() || o.m.Flag(protocol.EntityDataFlagSheared) {
		return false
	}
	o.RunEvent(how.event)
	s.throwInteractLoot(r, o, how.table, spawnItemsYOffset)
	if o.m.Type() == entityname.Mooshroom {
		if id, ok := particle.TypeID(mooshroomBurstParticle); ok {
			at := mglVec(boxCentre(o.m.Box()))
			levelEvent(r, world.BlockAt(at), at, packet.LevelEventParticleGenericSpawn, id)
		}
	}
	return true
}
