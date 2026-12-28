package player

import (
	"maps"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// How loose things fall, those that are no mob: a dropped item, an experience orb, lit TNT and
// a falling block.
const (
	// LooseGravity is taken from the upward speed each tick, in blocks per tick.
	LooseGravity = 0.04
	// looseDrag is the share of the speed kept each tick.
	looseDrag = 0.98
	// blockGroundDrag and blockBounce are what a block sized one (TNT, a falling block) keeps on
	// the ground of its speed along it, and what turns its fall back up.
	blockGroundDrag = 0.7
	blockBounce     = -0.5
)

// BDS 1.26.60's falling block actor (FallingBlockActor; its tick is
// FallingBlockNormalTickSystem,; breaking into an item; saving
// and loading).
const (
	fallingBlockID = "minecraft:falling_block"
	// fallingHalf is half of its 0.98 box; its position is the box's middle.
	fallingHalf = 0.49

	// fallingMaxTime is how long it falls before it breaks into its item; after
	// fallingVoidTime ticks it is removed below the bottom of the world.
	fallingMaxTime  = 600
	fallingVoidTime = 100
	// fallingRemoveAfter is how many ticks a placed falling block stays before it goes.
	fallingRemoveAfter = 2
	// fallingPickupDelay is the pick-up delay of the item it breaks into.
	fallingPickupDelay = 10

	fallingFlags = 1<<protocol.EntityDataFlagHasGravity | 1<<protocol.EntityDataFlagHasCollision

	fallingKeyBlock = "FallingBlock"
	fallingKeyTime  = "Time"
)

// FallingBlock is a block falling as an entity: BDS's FallingBlockActor. Runs: owner of its
// entity.
type FallingBlock struct {
	// water is whether it is in water, for the splash it makes getting in.
	water  waterEntry
	s      *Host
	entity *world.Entity
	vel    mgl32.Vec3
	block  uint32
	time   int32
	// landed is set once it put its block down; it goes fallingRemoveAfter ticks later.
	landed bool
	wait   int32
	// noDrop is BDS's flag for one that vanishes instead of breaking into its item.
	noDrop bool
	gone   bool
	// next is the move its think step worked out.
	next  thought
	saved map[string]any
	// moves is what those who see it were last told of its movement.
	moves actorMoves
	// fallen is how far it has fallen, as an actor's fall distance.
	fallen float32
	// hurtPerBlock is what each block fallen hurts the mobs it lands in, 0 for none, with
	// hurtCause the cause; shatters breaks it where it lands (a stalactite). See block_dripstone.go.
	hurtPerBlock float32
	hurtCause    DamageCause
	shatters     bool
	found        []*world.Entity
	// anvil is set for a falling anvil, broken once its landing wore it out (combat_anvil_fall.go).
	anvil, broken bool
	// crumbles is set for suspicious sand and gravel, which break where they land and never
	// leave an item.
	crumbles bool
	// mover is what its move through the blocks keeps from tick to tick.
	mover shape.Loose
}

// Entity returns its entity.
func (f *FallingBlock) Entity() *world.Entity { return f.entity }

// depenetration returns its depenetration state (see depenKeeper).
func (f *FallingBlock) depenetration() *physics.Depenetration { return f.mover.Depen() }

// Block returns the block it carries.
func (f *FallingBlock) Block() uint32 { return f.block }

// SetNoDrop makes it vanish where it cannot land instead of breaking into its item.
func (f *FallingBlock) SetNoDrop(v bool) { f.noDrop = v }

// SetFalling gives the Host the falling rules; without them nothing lands. Set before any
// player joins.
func (s *Host) SetFalling(t *fall.Table) { s.falling = t }

// BlockFallEvent is a block about to start falling. Cancel it to keep the block where it is.
// Runs: owner of the region.
type BlockFallEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	Block  uint32
}

// OnBlockFall listens to blocks starting to fall.
func OnBlockFall(s *Setup, fn func(e *BlockFallEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.blockFallEv, fn, p, opts...)
}

// StartFalling turns block at pos into a falling block, as BDS's startFalling: the entity in
// the middle of the block, then the block taken away. False if a BlockFallEvent listener
// stopped it. Runs: owner of the region.
func (s *Host) StartFalling(r *world.Region, pos cube.Pos, block uint32) bool {
	_, ok := s.startFallingBlock(r, pos, block)
	return ok
}

// startFallingBlock is StartFalling, with the falling block it made.
func (s *Host) startFallingBlock(r *world.Region, pos cube.Pos, block uint32) (*FallingBlock, bool) {
	if s.game != nil && s.game.blockFallEv.Has() {
		e := BlockFallEvent{Region: r, Pos: pos, Block: block}
		s.game.blockFallEv.fire(&e)
		if e.Cancelled() {
			return nil, false
		}
	}
	f := s.SpawnFallingBlock(r, blockCenter(pos), block)
	if s.falling != nil {
		s.falling.Lift(r, pos)
	} else {
		r.SetBlock(pos, 0, s.reg.Blocks.Air())
		r.UpdateNeighbours(pos)
	}
	return f, true
}

// DestroySnow removes a snow layer left with nothing to lie on, with the break particles.
// Not compared with BDS's destroy call (its drops are not known), so nothing drops. Runs:
// owner of the region.
func (s *Host) DestroySnow(r *world.Region, pos cube.Pos, block uint32) {
	r.SetBlock(pos, 0, s.reg.Blocks.Air())
	r.UpdateNeighbours(pos)
	levelEvent(r, pos, blockCenter(pos), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(block))) //nolint:gosec // hashes are sent as int32
}

// SpawnFallingBlock adds a falling block carrying block with its middle at pos. Runs: as w's Add does.
func (s *Host) SpawnFallingBlock(w world.Place, pos mgl32.Vec3, block uint32) *FallingBlock {
	f := &FallingBlock{s: s, block: block}
	// Set before the entity goes live: its region may tick it before Add returns.
	f.entity = w.NewEntity(f.config(s.newUniqueID(), s.runtimeIDs.Add(1), pos, world.Rotation{}))
	w.Add(f.entity)
	return f
}

func (f *FallingBlock) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	f.setupKind()
	f.moves.start(pos, rot, actorMoveDropped, actorMoveFar)
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: f, Target: targetKind(f), Spawn: f.spawnPackets, Move: f.movePacket, Think: f.think, Input: f.tick, Save: f.saveEntity,
	}
}

// spawnPackets show it: the client draws the block its variant names. Not yet compared
// with what BDS sends.
func (f *FallingBlock) spawnPackets(e *world.Entity) []packet.Packet {
	meta := protocol.EntityMetadata{
		protocol.EntityDataKeyFlags:   int64(fallingFlags),
		protocol.EntityDataKeyVariant: int32(f.s.reg.Blocks.Hash(f.block)), //nolint:gosec // hashes are sent as int32
		protocol.EntityDataKeyWidth:   float32(2 * fallingHalf), protocol.EntityDataKeyHeight: float32(2 * fallingHalf),
		protocol.EntityDataKeyScale: float32(1),
	}
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: fallingBlockID,
		Position: e.Position(), Velocity: f.vel, EntityMetadata: meta,
	}}
}

// movePacket sends its move as BDS's actor movement sync does: clients fall it themselves
// from AddActor's velocity and their gravity, and get MoveActorDelta when it moved. Nil: the
// sync sends its own.
func (f *FallingBlock) movePacket(e *world.Entity) packet.Packet {
	f.moves.update(e, f.vel)
	return nil
}

// tick is BDS's falling block tick: once placed it waits two ticks and goes; otherwise it
// falls, and when it stops it lands or breaks into its item.
func (f *FallingBlock) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || f.gone {
		return
	}
	if f.landed {
		f.wait++
		if f.wait > fallingRemoveAfter {
			f.remove(e)
		}
		return
	}
	if f.s.checkVoid(e); f.gone || e.Region() == nil {
		return
	}
	f.time++
	fromY := e.Position()[1]
	onGround := f.move(r, e)
	pos := e.Position()
	// BDS takes its speed before the drag, unlike an item's or primed TNT's.
	lo, hi := cubeBox(pos, fallingHalf)
	f.water.look(f.s, e, f.s.bodyInWater(r, lo, hi), pos, f.vel)
	f.vel = f.vel.Mul(looseDrag)
	if dy := pos[1] - fromY; dy < 0 {
		f.fallen -= dy
	}
	if onGround {
		f.s.restOnOre(r, pos, lo[1])
	}
	at := world.BlockAt(pos)
	if f.s.falling != nil && f.s.falling.HardensFalling(r, at, f.block) {
		f.remove(e)
		return
	}
	if f.s.falling != nil && f.s.falling.StopsFalling(r, at, f.block, onGround) {
		f.vel = mgl32.Vec3{f.vel[0] * blockGroundDrag, f.vel[1] * blockBounce, f.vel[2] * blockGroundDrag}
		if onGround {
			f.hurtLanding(r, e)
			f.fallen = 0
		}
		if f.noDrop || f.broken {
			f.remove(e)
			return
		}
		// One of nothing, as a spawner makes, breaks and puts nothing down.
		if f.block != f.s.reg.Blocks.Air() && f.s.falling.Land(r, at, f.block) {
			f.landed, f.wait, f.vel = true, 0, mgl32.Vec3{}
			if f.shatters {
				f.shatter(r, at)
			}
			if f.anvil {
				anvilLanded(r, at)
			}
			if f.crumbles {
				f.crumble(r, at)
			}
			return
		}
		f.breakApart(r, e, at)
		return
	}
	if f.time > fallingMaxTime {
		f.breakApart(r, e, at)
		return
	}
	if f.time > fallingVoidTime && pos[1] < float32(r.Dimension().Range()[0]) {
		f.remove(e)
	}
}

// move applies gravity and moves through the blocks' collision boxes. It reports whether
// it stands on something.
// think works out the fall through the blocks (see thought).
func (f *FallingBlock) think(e *world.Entity) {
	r := e.Region()
	if r == nil || f.gone || f.landed {
		return
	}
	f.vel[1] -= LooseGravity
	var stops bool
	f.vel, stops = f.s.slowedMove(r, e.Position(), fallingHalf, f.vel)
	pos, hitY := f.s.shapes().Steps(r, e.Position(), fallingHalf, &f.vel, &f.mover)
	f.next = thought{pos: pos, hitY: hitY, ok: true, stops: stops}
}

// cubeBox is the box of something half as wide and high as half whose middle is at.
func cubeBox(at mgl32.Vec3, half float32) (lo, hi mgl32.Vec3) {
	h := mgl32.Vec3{half, half, half}
	return at.Sub(h), at.Add(h)
}

// slowedMove is what the cobwebs and powder snow that something of half's size at pos is in leave
// of its move by vel, and whether it stops after it: dropped items, experience orbs, primed TNT
// and falling blocks alike, as measured on BDS 1.26.70. A sweet berry bush slows none of them.
func (s *Host) slowedMove(r *world.Region, pos mgl32.Vec3, half float32, vel mgl32.Vec3) (left mgl32.Vec3, stops bool) {
	var slow shape.Slowdown
	lo, hi := cubeBox(pos, half)
	slow.Add(s.shapes(), r, lo, hi)
	return slow.Take(vel)
}

func (f *FallingBlock) move(r *world.Region, e *world.Entity) bool {
	if !f.next.ok {
		f.think(e)
	}
	pos, hitY, stops := f.next.pos, f.next.hitY, f.next.stops
	f.next = thought{}
	onGround := hitY && f.vel[1] < 0
	if hitY {
		f.vel[1] = 0
	}
	if stops {
		f.vel = mgl32.Vec3{}
	}
	if !e.Apply(world.Movement{Pos: pos, Rot: e.Rotation(), OnGround: onGround, Tick: e.Tick()}) {
		f.vel = mgl32.Vec3{}
	}
	f.breakFrogSpawn(r, e.Position())
	return onGround
}

// breakApart is BDS's breakBlock: the block's item where it is (a snow layer's drops
// instead), the break particles, and it goes.
func (f *FallingBlock) breakApart(r *world.Region, e *world.Entity, at cube.Pos) {
	s := f.s
	var items []ItemStack
	if s.falling != nil && s.falling.Kind(f.block) == fall.Snow {
		drops := vanillaDrops
		if s.game != nil && s.game.sys.Drops != nil {
			drops = s.game.sys.Drops
		}
		items, _ = drops(s, f.block, &loot.Context{Rand: r.Rand()})
	} else if it, ok := s.pickedItem(f.block); ok && !f.crumbles {
		items = []ItemStack{it}
	}
	pos := e.Position()
	for _, it := range items {
		s.spawnItemFor(r, it, pos, mgl32.Vec3{}, fallingPickupDelay, 0)
	}
	levelEvent(r, at, pos, packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(f.block))) //nolint:gosec // hashes are sent as int32
	f.remove(e)
}

// crumble breaks suspicious sand or gravel just put down at pos: the break particles and
// sound, and the block is gone with what was in it. Measured on BDS 1.26.70.
func (f *FallingBlock) crumble(r *world.Region, pos cube.Pos) {
	blocks := f.s.reg.Blocks
	shown, ok := blocks.Block(blocks.Name(f.block))
	if !ok {
		shown = f.block
	}
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesDestroyBlock, int32(blocks.Hash(shown))) //nolint:gosec // hashes are sent as int32
	if r.SetBlock(pos, 0, blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
}

func (f *FallingBlock) remove(e *world.Entity) {
	f.gone = true
	e.Remove()
}

// BuildBox is its box: a falling block keeps blocks from being placed where it is, as BDS's
// FallingBlockActor sets its blocks-building flag. A placed one waiting to go does not.
func (f *FallingBlock) BuildBox() (lo, hi mgl32.Vec3, ok bool) {
	if f.gone || f.landed || f.entity == nil {
		return lo, hi, false
	}
	at := f.entity.Position()
	half := mgl32.Vec3{fallingHalf, fallingHalf, fallingHalf}
	return at.Sub(half), at.Add(half), true
}

// OutOfWorld removes it in the void.
func (f *FallingBlock) OutOfWorld(_ *Host, e *world.Entity) { f.remove(e) }

func (f *FallingBlock) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if f.gone || f.landed {
		return chunk.Entity{}, false
	}
	data := maps.Clone(f.saved)
	if data == nil {
		data = map[string]any{}
	}
	blocks := f.s.reg.Blocks
	pos, rot := e.Position(), e.Rotation()
	data[nbtkey.Identifier] = fallingBlockID
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{f.vel[0], f.vel[1], f.vel[2]}
	data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	data[fallingKeyBlock] = map[string]any{nbtkey.BlockName: blocks.Name(f.block), nbtkey.States: blocks.States(f.block), nbtkey.Version: blocks.Version(f.block)}
	data[fallingKeyTime] = uint8(min(max(f.time, 0), math.MaxUint8)) //nolint:gosec // clamped, BDS saves a byte
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// loadFallingBlock brings back a saved falling block from its FallingBlock compound.
func (s *Host) loadFallingBlock(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	nbt, _ := saved.Data[fallingKeyBlock].(map[string]any)
	name, _ := nbt[nbtkey.BlockName].(string)
	states, _ := nbt[nbtkey.States].(map[string]any)
	block, ok := s.reg.Blocks.StateID(name, states)
	if !ok {
		return false
	}
	f := &FallingBlock{s: s, block: block, saved: saved.Data}
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		f.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	var rot world.Rotation
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		rot = world.Rotation{Yaw: v[0], Pitch: v[1], HeadYaw: v[0]}
	}
	t, _ := saved.Data[fallingKeyTime].(uint8)
	f.time = int32(t)
	f.mover.Loaded()
	f.entity = r.AddLoadedEntity(at, f.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, rot))
	return true
}

// Entities that move by physics work their move out in their think step (EntityConfig.Think),
// which in a crowded region runs on idle cores while other entities think: only block reads
// and their own fields. Input then applies the move and does everything that touches the
// world or other entities, one entity at a time in the region's order (EntityConfig.Input). An entity
// added during this tick's Input phase had no think step and works its move out in Input.

// thought is a move worked out in an entity's think step, applied in its Input.
type thought struct {
	pos  mgl32.Vec3
	hitY bool
	ok   bool
	// lava is an XP orb thrown up by lava, whose fizz is played in Input.
	lava bool
	// rest is an item resting on the ground, which does not move this tick.
	rest bool
	// inWater is an item in water, which puts out its fire.
	inWater bool
	// stops is a move through a cobweb or powder snow, after which it stands still.
	stops bool
}
