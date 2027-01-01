package player

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// bucketLiquid is what a bucket pours and the sound it makes.
type bucketLiquid struct {
	block, sound string
	kind         liquid.Kind
}

// bucketLiquids are the buckets that pour a liquid.
var bucketLiquids = map[string]bucketLiquid{
	itemname.WaterBucket: {blockname.Water, packet.SoundEventBucketEmptyWater, liquid.Water},
	itemname.LavaBucket:  {blockname.Lava, packet.SoundEventBucketEmptyLava, liquid.Lava},
}

// bucketFills are what an empty bucket takes, by the material of the block, with the
// bucket that makes and the sound.
var bucketFills = map[uint8]bucketFill{
	registry.MaterialWater:      {itemname.WaterBucket, packet.SoundEventBucketFillWater},
	registry.MaterialLava:       {itemname.LavaBucket, packet.SoundEventBucketFillLava},
	registry.MaterialPowderSnow: {itemname.PowderSnowBucket, packet.SoundEventBucketFillPowderSnow},
}

// bucketFill is what an empty bucket becomes and the sound of it.
type bucketFill struct{ item, sound string }

// bucketSource is the source at pos a bucket takes, the second layer first: its layer and
// block, and the bucket it fills. False if there is none: a liquid that is not a source
// stays (powder snow always is one).
func (s *Host) bucketSource(r *world.Region, pos cube.Pos) (layer uint8, b uint32, fill bucketFill, ok bool) {
	blocks := s.reg.Blocks
	layer = 1
	if b, ok = r.Block(pos, layer); !ok {
		return 0, 0, bucketFill{}, false
	}
	if b == blocks.Air() {
		layer = 0
		b, _ = r.Block(pos, layer)
	}
	material := blocks.Properties(b).Material
	if fill, ok = bucketFills[material]; !ok {
		return 0, 0, bucketFill{}, false
	}
	if material != registry.MaterialPowderSnow {
		if depth, _ := blocks.States(b)[statename.LiquidDepth].(int32); depth != 0 {
			return 0, 0, bucketFill{}, false
		}
	}
	return layer, b, fill, true
}

// takeLiquid removes the source at pos (bucketSource) and tells what bucket it fills. False
// if there is none.
func (s *Host) takeLiquid(r *world.Region, pos cube.Pos) (bucketFill, bool) {
	layer, _, fill, ok := s.bucketSource(r, pos)
	if !ok || !r.SetBlock(pos, layer, s.reg.Blocks.Air()) {
		return bucketFill{}, false
	}
	r.UpdateNeighbours(pos)
	return fill, true
}

// fillBucket is BDS's empty bucket: the liquid at the clicked block, the second layer
// first, must be a source (powder snow always is). The BucketFillEvent is asked; then it
// goes, the sound plays, and the bucket becomes the filled one; a stack of buckets gives one
// up and the filled one goes to the inventory, or the ground when full. False if nothing was
// taken.
func (p *Player) fillBucket(clicked cube.Pos) bool {
	r := p.entity.Region()
	if r == nil || !p.inReach(clicked) {
		return false
	}
	layer, b, fill, ok := p.s.bucketSource(r, clicked)
	if !ok || !p.bucketFillAllowed(clicked, b, fill.item) || !r.SetBlock(clicked, layer, p.s.reg.Blocks.Air()) {
		return false
	}
	r.UpdateNeighbours(clicked)
	playSound(r, clicked, soundEvent{name: fill.sound, pos: blockCenter(clicked), extra: -1}, nil)
	if p.creative() {
		return true
	}
	filled := ItemStack{Name: fill.item, Count: 1, NetID: p.s.nextStackID()}
	inv := &p.inventory
	if inv.main[inv.held].Count <= 1 {
		inv.main[inv.held] = filled
		p.sendHeld()
		p.sendEquipment()
		return true
	}
	p.useHeld()
	p.giveOrDrop(filled)
	return true
}

// pourBucket is BDS's bucket emptying for water and lava: pourLiquid, the empty sound,
// and an empty bucket outside creative. Water in the Nether boils away instead, and the
// bucket is still emptied. False if nothing was poured.
func (p *Player) pourBucket(clicked cube.Pos, face int32, held ItemStack) bool {
	liq, ok := bucketLiquids[held.Name]
	r := p.entity.Region()
	if !ok || r == nil || !p.inReach(clicked) {
		return false
	}
	kind := pourLiquid
	if liq.kind == liquid.Water {
		kind = pourWater
	}
	pos, boiled, ok := p.pourLiquid(r, clicked, face, liq, kind, held.Name)
	if !ok {
		return false
	}
	if !boiled {
		playSound(r, pos, soundEvent{name: liq.sound, pos: blockCenter(pos), extra: -1}, nil)
	}
	p.emptyHeldBucket()
	return true
}

// emptyHeldBucket turns the held bucket into an empty one outside creative.
func (p *Player) emptyHeldBucket() {
	if p.creative() {
		return
	}
	inv := &p.inventory
	inv.main[inv.held] = ItemStack{Name: itemname.Bucket, Count: 1, NetID: p.s.nextStackID()}
	p.sendHeld()
}

// bucketPour is what a bucket empties, as far as where it goes is concerned.
type bucketPour uint8

const (
	pourLiquid bucketPour = iota
	// pourWater is water, which goes into a block that can hold it.
	pourWater
	// pourFish is a water animal's bucket, which goes into the water clicked.
	pourFish
	// pourLand is a land animal's bucket, which leaves snow layers alone.
	pourLand
)

// bucketTarget is where BDS 1.26.60 empties a bucket: the neighbour on the clicked face,
// never the clicked block built over, except water clicked on a block that can hold it and a
// water animal's bucket clicked on water or lava, which go in the clicked block. A snow layer
// right under that spot is where the bucket empties instead (not for a land animal's
// bucket): snow is set, and breakSnow breaks it once the bucket empties.
func (p *Player) bucketTarget(r *world.Region, clicked cube.Pos, face int32, kind bucketPour) (pos cube.Pos, snow bool) {
	blocks := p.s.reg.Blocks
	pos = clicked.Side(cube.Face(face))
	if c, ok := r.Block(clicked, 0); ok {
		props := blocks.Properties(c)
		switch {
		case kind == pourFish && (props.Material == registry.MaterialWater || props.Material == registry.MaterialLava):
			pos = clicked
		case kind == pourWater && props.CanContainLiquid:
			pos = clicked
		}
	}
	if kind == pourLand {
		return pos, false
	}
	below := pos.Side(cube.FaceDown)
	if b, ok := r.Block(below, 0); ok && blocks.Name(b) == blockname.SnowLayer {
		return below, true
	}
	return pos, false
}

// evaporate plays what water poured into an ultra-warm dimension does instead of going in:
// the fizz sound at the block's middle and the water_evaporation_bucket_emitter particle at
// its corner.
func evaporate(r *world.Region, pos cube.Pos) {
	playSound(r, pos, soundEvent{name: packet.SoundEventFizz, pos: blockCenter(pos), extra: -1}, nil)
	r.SpawnParticle(particle.WaterEvaporationBucketEmitter, blockVec(pos))
}

// breakSnow breaks the snow layer at pos a bucket empties into, with its particles and no
// drops.
func (p *Player) breakSnow(r *world.Region, pos cube.Pos) {
	blocks := p.s.reg.Blocks
	b, _ := r.Block(pos, 0)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesDestroyBlock, int32(blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
	if r.SetBlock(pos, 0, blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
}

// pourLiquid puts a bucket's liquid in at bucketTarget: water goes in the second layer of a
// block that can hold it; otherwise the liquid replaces air or a block whose material is
// not solid, a block whose liquid reaction is popped throwing out its drops first.
// Neighbours are told and the liquid is ticked after its delay. Water in the Nether boils
// away instead (BDS checks the dimension's ultrawarm flag, which only the Nether has): the
// fizz sound at the block's middle and the water_evaporation_bucket_emitter particle at its
// corner, and boiled is set. The BucketEmptyEvent of the bucket called bucket is asked
// before anything changes. False if nothing was poured.
func (p *Player) pourLiquid(r *world.Region, clicked cube.Pos, face int32, liq bucketLiquid, kind bucketPour, bucket string) (pos cube.Pos, boiled, ok bool) {
	blocks := p.s.reg.Blocks
	block, ok := blocks.Block(liq.block)
	if !ok {
		return cube.Pos{}, false, false
	}
	pos, snow := p.bucketTarget(r, clicked, face, kind)
	target := blocks.Air()
	if !snow {
		target, _ = r.Block(pos, 0)
	}
	tp := blocks.Properties(target)
	boils := liq.kind == liquid.Water && world.UltraWarm(r.Dimension().ID())
	layer, pop := uint8(0), false
	switch {
	case boils:
	case liq.kind == liquid.Water && target != blocks.Air() && tp.CanContainLiquid:
		layer = 1
	case target != blocks.Air() && tp.SolidMaterial:
		return cube.Pos{}, false, false
	case target != blocks.Air() && tp.LiquidReaction == registry.LiquidPopped:
		pop = true
	}
	if !p.bucketEmptyAllowed(pos, bucket) {
		return cube.Pos{}, false, false
	}
	if snow {
		p.breakSnow(r, pos)
	}
	if boils {
		evaporate(r, pos)
		return pos, true, true
	}
	if pop {
		p.s.PopBlock(r, pos, target)
	}
	if !r.SetBlock(pos, layer, block) {
		return cube.Pos{}, false, false
	}
	r.UpdateNeighbours(pos)
	r.ScheduleTick(pos, block, liquid.TickDelay(liq.kind, r.Dimension().ID()), 0)
	return pos, false, true
}

// BucketFillEvent is a player about to fill an empty bucket with the water, lava or powder
// snow at Pos, which then goes. Cancel it and the block and the bucket stay as they are.
// Runs: the player's region.
type BucketFillEvent struct {
	Cancellable
	Player *Player
	Pos    cube.Pos
	// Block is what the bucket takes, Bucket the name of the bucket it becomes.
	Block  uint32
	Bucket string
}

// OnBucketFill listens to players filling buckets.
func OnBucketFill(s *Setup, fn func(e *BucketFillEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bucketFillEv, fn, p, opts...)
}

// BucketEmptyEvent is a player about to empty the bucket called Bucket at Pos: water (boiling
// away in the Nether), lava or powder snow, or the mob a bucket holds, with its water. Cancel
// it and nothing comes out; the bucket stays full. Runs: the player's region.
type BucketEmptyEvent struct {
	Cancellable
	Player *Player
	Pos    cube.Pos
	Bucket string
}

// OnBucketEmpty listens to players emptying buckets.
func OnBucketEmpty(s *Setup, fn func(e *BucketEmptyEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bucketEmptyEv, fn, p, opts...)
}

// BucketEntityEvent is a player about to catch Mob in a bucket (a fish, an axolotl or a
// tadpole in a water bucket), which becomes the bucket called Bucket. Cancel it and the mob
// stays. Runs: the player's region.
type BucketEntityEvent struct {
	Cancellable
	Player *Player
	Mob    *Mob
	Bucket string
}

// OnBucketEntity listens to players catching mobs in buckets.
func OnBucketEntity(s *Setup, fn func(e *BucketEntityEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bucketEntityEv, fn, p, opts...)
}

// bucketFillAllowed fires the BucketFillEvent of the player taking b at pos into the bucket
// called bucket: false if a listener refused it.
func (p *Player) bucketFillAllowed(pos cube.Pos, b uint32, bucket string) bool {
	ev := &p.s.game.bucketFillEv
	if !ev.Has() {
		return true
	}
	e := BucketFillEvent{Player: p, Pos: pos, Block: b, Bucket: bucket}
	ev.fire(&e)
	return !e.Cancelled()
}

// bucketEmptyAllowed fires the BucketEmptyEvent of the player emptying the bucket called
// bucket at pos: false if a listener refused it.
func (p *Player) bucketEmptyAllowed(pos cube.Pos, bucket string) bool {
	ev := &p.s.game.bucketEmptyEv
	if !ev.Has() {
		return true
	}
	e := BucketEmptyEvent{Player: p, Pos: pos, Bucket: bucket}
	ev.fire(&e)
	return !e.Cancelled()
}

// bucketEntityAllowed fires the BucketEntityEvent of the player catching o in the bucket
// called bucket: false if a listener refused it.
func (p *Player) bucketEntityAllowed(o *Mob, bucket string) bool {
	ev := &p.s.game.bucketEntityEv
	if !ev.Has() {
		return true
	}
	e := BucketEntityEvent{Player: p, Mob: o, Bucket: bucket}
	ev.fire(&e)
	return !e.Cancelled()
}
