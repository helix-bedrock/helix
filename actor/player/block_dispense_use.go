package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob/golem"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// What a dispenser does with the items a player uses on a block: it lights, places, waxes and
// charges the block in front, and puts boats and mobs there. Matches BDS 1.26.70.

const (
	// dispenseBoatOut is how far past the dispense point a boat appears, along the way the dispenser
	// faces sideways; dispenseBoatOutUp is that for one facing up or down.
	dispenseBoatOut   = 0.8
	dispenseBoatOutUp = 0.3
	// dispenseBoatUp is how far above the dispense point the position of a boat, BoatOffset above
	// its bottom, is.
	dispenseBoatUp = 1.0
	// dispenseMobGap is how far from the middle of the dispenser the side of a dispensed mob's box
	// is: half a block, so the mob stands against the dispenser.
	dispenseMobGap = 0.5
)

// dispenseBoatYaw is which way a boat dispensed through face is turned, in degrees.
func dispenseBoatYaw(face cube.Face) float32 {
	switch face {
	case cube.FaceNorth:
		return -90
	case cube.FaceSouth:
		return 90
	case cube.FaceWest:
		return 180
	}
	return 0
}

// isAir reports air and nothing else in the main layer of the block at pos.
func (s *Host) isAir(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && b == s.reg.Blocks.Air()
}

// dispenseFlint is flint and steel in a dispenser: it lights the block in front (igniteFront) and
// wears by one. When there is nothing to light it fails with the failed click and stays as it is.
// False for any other item.
func (s *Host) dispenseFlint(d dispense) bool {
	it := d.c.items[d.slot]
	if it.Name != itemname.FlintAndSteel {
		return false
	}
	event, lit := s.igniteFront(d)
	if !lit {
		d.sound(packet.SoundEventBlockClickFail, -1)
		return true
	}
	if changed, _ := s.game.wearStack(&it, 1, rolls{d.r.Rand()}); changed {
		d.c.Inventory(d.r).SetItem(d.slot, it)
	}
	d.sound(packet.SoundEventBlockClick, -1)
	if event != 0 {
		s.postBlockGameEvent(d.r, event, d.front, nil, 0, false)
	}
	return true
}

// igniteFront lights the block in front of a dispenser: fire (or a nether portal in an empty
// frame) in air, or TNT, a campfire, a candle or a candle cake that is not lit. It gives the game
// event of what was lit, 0 for TNT, and false if nothing was. Unlike a player's, the fire needs
// nothing to stand on: the fire's own rules put it out again.
func (s *Host) igniteFront(d dispense) (gameevent.ID, bool) {
	b, ok := d.r.Block(d.front, 0)
	if !ok {
		return 0, false
	}
	switch {
	case b == s.reg.Blocks.Air():
		return gameevent.BlockPlace, s.igniteAllowed(d.r, d.front, IgniteFlintAndSteel, d.pos, nil) && s.setFire(d.r, d.front)
	case s.reg.Blocks.Name(b) == nameTNT:
		return 0, s.PrimeBlock(d.r, d.front, nil)
	case s.fire == nil:
		return 0, false
	case s.fire.IsCampfire(b):
		return gameevent.BlockChange, s.fire.LightCampfire(d.r, d.front)
	case s.fire.IsCandle(b):
		return gameevent.BlockChange, s.fire.LightCandle(d.r, d.front)
	}
	return 0, false
}

// setFire puts fire in the air at pos with nobody setting it, or a nether portal when pos is in
// an empty obsidian frame. False if it did neither.
func (s *Host) setFire(r *world.Region, pos cube.Pos) bool {
	if s.lightPortal(r, pos) {
		return true
	}
	fire, ok := s.reg.Blocks.Block(blockname.Fire)
	return ok && s.placeFire(r, pos, fire)
}

// placeFire sets the fire block at pos and tells its neighbours, false if the world refused it.
func (s *Host) placeFire(r *world.Region, pos cube.Pos, fire uint32) bool {
	if !r.SetBlock(pos, 0, fire) {
		return false
	}
	r.UpdateNeighbours(pos)
	return true
}

// lightPortal makes a nether portal of the empty obsidian frame around pos, false if there is none.
func (s *Host) lightPortal(r *world.Region, pos cube.Pos) bool {
	return s.portals != nil && s.portals.Light(r, mcdb.Dimension(s.dimensionID(r.Dimension())), pos)
}

// dispenseShulker is a shulker box in a dispenser: it is placed in front, in air or water, with
// what it holds and its name, and makes no click. Anywhere else it stays in the dispenser. False
// for any other item.
func (s *Host) dispenseShulker(d dispense) bool {
	it := d.c.items[d.slot]
	if !item.ShulkerBox(it.Name) {
		return false
	}
	b, ok := d.r.Block(d.front, 0)
	if !ok || b != s.reg.Blocks.Air() && s.reg.Blocks.Properties(b).Material != registry.MaterialWater {
		return true
	}
	box, ok := s.reg.Blocks.Block(it.Name)
	if !ok || !d.r.SetBlock(d.front, 0, box) {
		return true
	}
	if c := s.chestAt(d.r, d.front); c != nil {
		c.placedFrom(d.r, &Placement{Pos: d.front, Face: int32(s.shulkerSide(d)), Item: it, Block: box})
		d.r.SendBlockEntity(d.front)
	}
	d.r.UpdateNeighbours(d.front)
	d.takeOne()
	return true
}

// shulkerSide is the way a dispensed shulker box opens: away from the first solid block next to it
// that has none on its other side, looked for in the order of the faces, else back at the dispenser.
func (s *Host) shulkerSide(d dispense) cube.Face {
	solid := func(f cube.Face) bool {
		b, ok := d.r.Block(d.front.Side(f), 0)
		return ok && s.solidBlocking(b)
	}
	for f := cube.FaceDown; f <= cube.FaceEast; f++ {
		if solid(f) && !solid(f.Opposite()) {
			return f.Opposite()
		}
	}
	return d.face.Opposite()
}

// dispenseBoat is a boat, chest boat or raft in a dispenser: it goes on water in front, or on water
// below the air in front. False for anything else, and the item is thrown out.
func (s *Host) dispenseBoat(d dispense) bool {
	it := d.c.items[d.slot]
	wood, chest, ok := boatItem(it.Name)
	if !ok {
		return false
	}
	water := func(pos cube.Pos) bool {
		b, ok := d.r.Block(pos, 0)
		return ok && s.reg.Blocks.Properties(b).Material == registry.MaterialWater
	}
	if !water(d.front) && (!s.isAir(d.r, d.front) || !water(d.front.Side(cube.FaceDown))) {
		return false
	}
	at := d.at.Add(mgl32.Vec3{d.dir[0] * dispenseBoatOut, d.dir[1]*dispenseBoatOutUp + dispenseBoatUp, d.dir[2] * dispenseBoatOut})
	b := s.newBoat(wood, chest)
	b.name = it.CustomName()
	b.add(d.r, at.Sub(mgl32.Vec3{0, vehicle.BoatOffset, 0}), dispenseBoatYaw(d.face))
	d.sound(packet.SoundEventBlockClick, -1)
	s.postEntityGameEvent(d.r, gameevent.EntityPlace, at, b)
	d.takeOne()
	return true
}

// dispenseSpawnEgg is a spawn egg in a dispenser: its mob, with the egg's name, stands against the
// side fired from, whatever is there. False for any other item and for a mob that may not spawn.
func (s *Host) dispenseSpawnEgg(d dispense) bool {
	it := d.c.items[d.slot]
	typ := spawnEggMob(it.Name)
	if typ == "" || !s.CanSpawnMob(typ) {
		return false
	}
	o, ok := s.newMob(typ, blockCenter(d.front), 0, definition.InitSpawned, "")
	if !ok {
		return false
	}
	o.m.Ready(d.r) // its size is read with its components
	box := o.m.Box()
	half := mglVec(box.Max).Sub(mglVec(box.Min)).Mul(0.5)
	at := blockCenter(d.pos)
	for n := range at {
		at[n] += d.dir[n] * (half[n] + dispenseMobGap)
	}
	if d.dir[1] != 0 {
		at[1] -= half[1]
	}
	o.m.SetPos(vec(at))
	if name := it.CustomName(); name != "" {
		o.m.SetNameTag(name)
	}
	if !o.spawn(d.r, SpawnEgg) {
		return false
	}
	d.sound(packet.SoundEventBlockClick, -1)
	s.postEntityGameEvent(d.r, gameevent.EntityPlace, at, o)
	d.takeOne()
	return true
}

// pourMob empties a mob bucket at front, with water for a water animal, and reports whether it did.
func (s *Host) pourMob(r *world.Region, front cube.Pos, b mobBucket, bucket ItemStack) bool {
	if b.water {
		if !s.machinePour(r, front, bucketLiquids[itemname.WaterBucket]) {
			return false
		}
	} else if at, ok := r.Block(front, 0); !ok || s.reg.Blocks.Properties(at).SolidMaterial {
		return false
	}
	s.spawnBucketMob(r, b, bucket, front)
	return true
}

// dispenseWax is honeycomb in a dispenser: it waxes the copper in front, false if there is none to wax.
func (s *Host) dispenseWax(d dispense) bool {
	if d.c.items[d.slot].Name != itemname.Honeycomb {
		return false
	}
	b, ok := d.r.Block(d.front, 0)
	if !ok {
		return false
	}
	in, ok := s.coppers.Of(b)
	if !ok || in.Waxed {
		return false
	}
	in.Waxed = true
	if !s.SetCopper(d.r, d.front, b, in) {
		return false
	}
	levelEvent(d.r, d.front, blockCenter(d.front), packet.LevelEventWaxOn, 0)
	playSound(d.r, d.front, soundEvent{name: packet.SoundEventBlockClick, pos: blockVec(d.front), extra: -1}, nil)
	d.takeOne()
	return true
}

// dispenseGlowstone is glowstone in a dispenser: it charges the respawn anchor in front, false if
// there is none or it is full.
func (s *Host) dispenseGlowstone(d dispense) bool {
	if d.c.items[d.slot].Name != blockname.Glowstone {
		return false
	}
	b, ok := d.r.Block(d.front, 0)
	if !ok || s.reg.Blocks.Name(b) != blockname.RespawnAnchor {
		return false
	}
	charge, _ := s.reg.Blocks.States(b)[statename.RespawnAnchorCharge].(int32)
	if charge >= anchorMaxCharge {
		return false
	}
	s.setAnchorCharge(d.r, d.front, b, charge+1)
	d.sound(packet.SoundEventBlockClick, -1)
	d.takeOne()
	return true
}

// dispensePumpkin is a carved or lit pumpkin in a dispenser: in air above a golem's body it is
// placed and builds the golem. False for anything else.
func (s *Host) dispensePumpkin(d dispense) bool {
	name := d.c.items[d.slot].Name
	if !golem.Head(name) || !s.isAir(d.r, d.front) || !golem.Body(s.blockNames(d.r), d.front) {
		return false
	}
	head, ok := s.reg.Blocks.Block(name)
	if !ok || !d.r.SetBlock(d.front, 0, head) {
		return false
	}
	d.r.UpdateNeighbours(d.front)
	d.takeOne()
	s.buildGolem(d.r, d.front)
	d.sound(packet.SoundEventBlockClick, -1)
	s.postBlockGameEvent(d.r, gameevent.BlockPlace, d.front, nil, head, true)
	return true
}
