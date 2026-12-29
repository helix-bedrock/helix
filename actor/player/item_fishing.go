package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
)

// Fishing as BDS 1.26.60 does it: the rod casts and reels in, and the hook runs its tick
// (floating, hooking entities, the fish coming and biting), its retrieve (what reeling in
// does) and its pull ([PullVelocity]).
const (

	// hookWaterSlices is how many slices of its box the water share is counted in.
	hookWaterSlices = 5

	// hookDrag is what is left of its speed each tick, hookDragTouching when it is on the
	// ground or against a wall; hookDragWater takes a further share in water.
	hookDrag         = 0.92
	hookDragTouching = 0.5
	hookDragWater    = 0.9
	// hookSink is what each tick adds downward out of water and upward fully in it.
	hookSink = 0.04
	// hookBobStep, hookBobSize: the bobbing wave on the surface.
	hookBobStep = 0.1
	hookBobSize = 0.035
	// hookFullWater is the float height when the block above is water too.
	hookFullWater = 1.01
	// hookFloatPull and hookFloatMost: how fast it rises to its float height, at most
	// hookFloatMost above its fall slowed by hookFloatSlow.
	hookFloatPull = 0.15
	hookFloatSlow = 0.8
	hookFloatMost = 0.05

	// hookOwnerReach2 is the squared distance from its angler at which it is gone.
	hookOwnerReach2 = 1024
	// hookOwnerAge is how many ticks it must fly before it can hook its own angler.
	hookOwnerAge = 5
	// hookTargetGrow is how much a target's box grows for the hit check, hookScanGrow how
	// far around its path it looks.
	hookTargetGrow = 0.3
	hookScanGrow   = 1
	// hookTargetHeight is how high up its target's body it hangs.
	hookTargetHeight = 0.8
	radianToDegrees  = 57.295776

	hookFlags = 1 << protocol.EntityDataFlagHasCollision
)

// FishingHook is a cast fishing hook: BDS's FishingHook actor. It belongs to the player who
// cast it, floats where it lands in water, hooks entities it hits, and catches what the
// fishing loot table gives when reeled in while a fish bites. Runs: owner of its entity.
type FishingHook struct {
	s      *Host
	entity *world.Entity
	owner  *Player
	// target is what it hooked, nil for nothing.
	target Hookable
	vel    mgl32.Vec3
	rot    world.Rotation
	moves  actorMoves
	// table is its loot table, picked by the biome it was cast in.
	table string

	age                     int32
	bob, fishAngle          float32
	untilHooked, untilLured int32
	biting, lureSpeed       int32
	// inGround is set by the projectile pass of the tick that ran it into a block, and only for
	// that tick: BDS runs the hook's own step again every tick, which moves it out.
	inGround, onGround, against bool
	gravity, gone               bool
	// depen is its depenetration state, which its own move uses and changes.
	depen physics.Depenetration
	found []*world.Entity
}

// Entity returns its entity.
func (h *FishingHook) Entity() *world.Entity { return h.entity }

// Owner returns the player who cast it.
func (h *FishingHook) Owner() *Player { return h.owner }

// Target returns what it hooked: a *Player or *Mob, or nil.
func (h *FishingHook) Target() Hookable { return h.target }

// Biting reports a fish on the hook: reeling in now catches something.
func (h *FishingHook) Biting() bool { return h.biting > 0 }

// FishingHook returns the hook the player has out, or nil. Runs: the player's region.
func (p *Player) FishingHook() *FishingHook { return p.fishHook }

// useFishingRod matches BDS: with a hook out it reels in and the rod wears by
// what that did; without one it casts a hook. Runs: the player's region.
func (p *Player) useFishingRod() bool {
	if p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	now := r.CurrentTick()
	// A click on a block and a click on the air may both arrive for one use.
	if now == p.thrownAt {
		return true
	}
	p.thrownAt = now
	if h := p.fishHook; h != nil {
		p.fishHook = nil
		if h.entity != nil && h.entity.Region() != nil && h.entity.Region() != r {
			// Left behind in another region a moment ago: it goes by itself (ownerHolds).
			return true
		}
		if wear := h.retrieve(r); wear > 0 && !p.creative() {
			p.hurtHeld(wear)
		}
		return true
	}
	p.fishHook = p.s.castHook(r, p)
	playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventThrow, pos: p.AttachPos(AttachDrop), extra: -1, entity: entityname.Player}, nil)
	return true
}

// castHook shoots a hook as any projectile along p's look, from p's drop attach point plus p's
// speed, which moves only the start, as on BDS 1.26.70.
func (s *Host) castHook(r *world.Region, p *Player) *FishingHook {
	start := p.AttachPos(AttachDrop).Add(p.move.velocity)
	spec, _ := s.projectileSpec(entityname.FishingHook, "")
	h := &FishingHook{s: s, owner: p, vel: projectile.Aim(s.Rand(), p.entity.Rotation().Direction(), spec.Power, spec.UncertaintyBase), gravity: true, table: s.hookTable(r, start)}
	h.rot = projectile.Facing(h.vel)
	s.addHook(r, h, start)
	return h
}

// addHook adds the hook h to w at pos.
func (s *Host) addHook(w world.Place, h *FishingHook, pos mgl32.Vec3) {
	// Set before the entity goes live: its region may tick it before Add returns.
	h.entity = w.NewEntity(h.config(s.newUniqueID(), s.runtimeIDs.Add(1), pos, h.rot))
	w.Add(h.entity)
}

func (h *FishingHook) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	spec, isProjectile := h.s.projectileSpec(entityname.FishingHook, "")
	dropped, far := spec.MoveDroppedTicks, spec.MoveFarDistance
	if dropped == 0 {
		dropped, far = projectile.MoveDropped, projectile.MoveFar
	}
	h.moves.start(pos, rot, dropped, far)
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: h, Spawn: h.spawnPackets, Move: h.movePacket, Input: h.tick, Save: h.saveEntity,
		Projectile: isProjectile,
	}
}

// saveEntity saves nothing: the hook's definition is minecraft:transient.
func (h *FishingHook) saveEntity(*world.Entity) (chunk.Entity, bool) { return chunk.Entity{}, false }

func (h *FishingHook) flags() int64 {
	f := int64(hookFlags)
	if h.gravity {
		f |= 1 << protocol.EntityDataFlagHasGravity
	}
	return f
}

func (h *FishingHook) targetID() int64 {
	if h.target == nil {
		return 0
	}
	if e := h.target.hookEntity(); e != nil {
		return e.UniqueID()
	}
	return 0
}

// spawnPackets show it to a player, with its angler as owner so the line is drawn. Not yet
// compared with what BDS sends.
func (h *FishingHook) spawnPackets(e *world.Entity) []packet.Packet {
	spec, _ := h.s.projectileSpec(entityname.FishingHook, "")
	meta := protocol.EntityMetadata{
		protocol.EntityDataKeyFlags: h.flags(), protocol.EntityDataKeyWidth: spec.Width,
		protocol.EntityDataKeyHeight: spec.Height, protocol.EntityDataKeyScale: float32(1),
		protocol.EntityDataKeyTarget: h.targetID(),
	}
	if h.owner != nil && h.owner.entity != nil {
		meta[protocol.EntityDataKeyOwner] = h.owner.entity.UniqueID()
	}
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: entityname.FishingHook,
		Position: e.Position(), Velocity: h.vel, Pitch: h.rot.Pitch, Yaw: h.rot.Yaw, HeadYaw: h.rot.HeadYaw,
		EntityMetadata: meta,
	}}
}

func (h *FishingHook) movePacket(e *world.Entity) packet.Packet {
	h.moves.update(e, h.vel)
	return nil
}

// remove takes it out of the world and from its angler.
func (h *FishingHook) remove() {
	if h.gone {
		return
	}
	h.gone = true
	if h.owner != nil {
		var r *world.Region
		if h.entity != nil {
			r = h.entity.Region()
		}
		// The angler may be in another region by now, which is why the hook goes.
		h.owner.runFrom(r, func(p *Player) {
			if p.fishHook == h {
				p.fishHook = nil
			}
		})
	}
	if h.entity != nil && h.entity.Region() != nil {
		h.entity.Remove()
	}
}

// tick is the hook's tick in its order: floating and sinking, then hanging
// on its target, or the hit check and the move with the fish in water, then the angler
// checks, and last its place on its target.
func (h *FishingHook) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || h.gone {
		return
	}
	if h.s.checkVoid(e); e.Region() == nil {
		h.remove()
		return
	}
	h.age++
	pos := e.Position()
	if h.float(r, pos) {
		return
	}
	if h.target != nil {
		var ok bool
		if pos, ok = h.hangOnTarget(r); !ok {
			h.remove()
			return
		}
		// BDS hits its target again every tick it hangs on it, and each hit tells the block
		// at 0 0 0: a bell there rings every tick.
		h.hitOrigin(r, pos)
	} else {
		pos = h.flyOrFish(r, pos)
	}
	if !h.ownerHolds(r, pos) {
		h.remove()
		return
	}
	if h.target != nil {
		if lo, hi, ok := h.target.hookBox(); ok {
			te := h.target.hookEntity().Position()
			pos = mgl32.Vec3{te[0], lo[1] + (hi[1]-lo[1])*hookTargetHeight, te[2]}
		}
	}
	e.Apply(world.Movement{Pos: pos, Rot: h.rot, OnGround: h.onGround, Tick: e.Tick()})
}

// hangOnTarget follows the entity the hook is in: its position, rotation and speed. False
// if the target is gone, dead or in another region.
func (h *FishingHook) hangOnTarget(r *world.Region) (mgl32.Vec3, bool) {
	te := h.target.hookEntity()
	if _, _, ok := h.target.hookBox(); !ok || te == nil || te.Region() != r {
		return mgl32.Vec3{}, false
	}
	h.rot = te.Rotation()
	h.vel = h.target.Velocity()
	return te.Position(), true
}

// flyOrFish is the free hook's part of the tick: the hit check, then, if it hit nothing,
// the move and, in water, fishing. It returns where the hook is now.
func (h *FishingHook) flyOrFish(r *world.Region, pos mgl32.Vec3) mgl32.Vec3 {
	start := pos
	h.setGravity(true)
	h.inGround = false
	if moved := h.hitCheck(r, pos); !moved {
		pos = h.move(r, pos)
		if h.waterShare(r, pos) > 0 {
			h.fish(r, pos)
		}
	} else if h.target != nil {
		return pos
	}
	return h.fly(r, pos, start)
}

// fly is every projectile's move after the hook's own (BDS runs both each tick): to the first
// block in the way, stuck in it at rest for this tick, else drag and gravity, with the liquid's
// drag when the middle of its box was in water at start, where the tick began. One on the
// ground stops, and stays on it only while a block holds it from below, as on BDS 1.26.70.
func (h *FishingHook) fly(r *world.Region, from, start mgl32.Vec3) mgl32.Vec3 {
	spec, _ := h.s.projectileSpec(entityname.FishingHook, "")
	if h.onGround {
		h.vel = mgl32.Vec3{}
		lo, hi := h.box(from)
		h.onGround = h.s.shapes().Sweep(r, lo, hi, 1, -spec.Gravity) != -spec.Gravity
		return from
	}
	pos := from.Add(h.vel)
	if at, block, _, _, ok := h.s.clipBlocks(r, from, pos); ok {
		pos = from.Add(h.vel.Mul(float32(at)))
		h.s.projectileHitBlock(r, block, pos, false, false, h.owner, entityname.FishingHook)
		h.s.stuckIn(r, block)
		h.vel, h.onGround, h.inGround = mgl32.Vec3{}, true, true
		return pos
	}
	inertia := spec.Inertia
	if h.s.inWater(r, start.Add(mgl32.Vec3{0, spec.Height / 2, 0})) {
		inertia = spec.LiquidInertia
	}
	h.vel = h.vel.Mul(inertia)
	h.vel[1] -= spec.Gravity
	return pos
}

// float is the start of the tick (BDS's _updateGravity inlined): the drag, lava taking the
// hook back, and in water the rise to the surface with its bobbing. True if it is gone.
func (h *FishingHook) float(r *world.Region, pos mgl32.Vec3) bool {
	drag := float32(hookDrag)
	if h.onGround || h.against {
		drag = hookDragTouching
	}
	h.bob += hookBobStep
	at := world.BlockAt(pos)
	here, _ := liquid.MaterialAt(h.s.reg.Blocks, r, at)
	if here == registry.MaterialLava {
		h.retrieve(r)
		return true
	}
	var level, dip float32
	if here == registry.MaterialWater {
		if above, _ := liquid.MaterialAt(h.s.reg.Blocks, r, at.Add(cube.Pos{0, 1, 0})); above == registry.MaterialWater {
			level = hookFullWater
		} else {
			level = float32(at[1]) - pos[1] + 1
			dip = (float32(math.Sin(float64(h.bob))) + 1) * hookBobSize
		}
	}
	vy := (h.waterShare(r, pos)*2-1)*hookSink + h.vel[1]
	if level != 0 {
		drag *= hookDragWater
		vy = min((level-dip)*hookFloatPull, vy*hookFloatSlow+hookFloatMost)
	}
	h.vel = mgl32.Vec3{h.vel[0] * drag, vy * drag, h.vel[2] * drag}
	return false
}

// box is its collision box from its definition, at pos, its feet.
func (h *FishingHook) box(pos mgl32.Vec3) (lo, hi mgl32.Vec3) {
	spec, _ := h.s.projectileSpec(entityname.FishingHook, "")
	half := spec.Width / 2
	return mgl32.Vec3{pos[0] - half, pos[1], pos[2] - half}, mgl32.Vec3{pos[0] + half, pos[1] + spec.Height, pos[2] + half}
}

// waterShare is _getWaterPercentage: of hookWaterSlices slices of its box from
// the bottom, the share that touch water.
func (h *FishingHook) waterShare(r *world.Region, pos mgl32.Vec3) float32 {
	lo, hi := h.box(pos)
	var share float32
	step := (hi[1] - lo[1]) / hookWaterSlices
	for n := range hookWaterSlices {
		sLo, sHi := lo, hi
		sLo[1], sHi[1] = lo[1]+float32(n)*step, lo[1]+float32(n+1)*step
		if h.s.boxTouchesWater(r, sLo, sHi) {
			share += 1.0 / hookWaterSlices
		}
	}
	return share
}

// boxTouchesWater reports water in any block the box lo..hi overlaps.
func (s *Host) boxTouchesWater(r *world.Region, lo, hi mgl32.Vec3) bool {
	for x := itemFloor(lo[0]); x <= itemFloor(hi[0]); x++ {
		for y := itemFloor(lo[1]); y <= itemFloor(hi[1]); y++ {
			for z := itemFloor(lo[2]); z <= itemFloor(hi[2]); z++ {
				if m, _ := liquid.MaterialAt(s.reg.Blocks, r, cube.Pos{x, y, z}); m == registry.MaterialWater {
					return true
				}
			}
		}
	}
	return false
}

// setGravity shows the gravity flag: on flying free, off hanging on an entity.
func (h *FishingHook) setGravity(on bool) {
	if h.gravity == on {
		return
	}
	h.gravity = on
	h.entity.Send(actorData(h.entity.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyFlags: h.flags()}))
}

// hitCheck is the hook's look along this tick's flight: a block first, then the nearest
// thing it can catch (Hookable) whose box, grown by hookTargetGrow, the flight enters before that block.
// A hit entity becomes its target (the block at 0 0 0 reacts as to any hit); a block first in the
// way is left to fly. Neither moves it. The angler's vehicle and riders are flown past. True if it hit.
func (h *FishingHook) hitCheck(r *world.Region, from mgl32.Vec3) bool {
	to := from.Add(h.vel)
	limit := 2.0
	hitBlock := false
	if at, _, _, _, ok := h.s.clipBlocks(r, from, to); ok {
		limit, hitBlock = at, true
	}
	lo, hi := minVec(from, to), maxVec(from, to)
	h.found = r.AppendEntitiesIn(h.found[:0], lo[0]-hookScanGrow, lo[2]-hookScanGrow, hi[0]+hookScanGrow, hi[2]+hookScanGrow)
	grow := mgl32.Vec3{hookTargetGrow, hookTargetGrow, hookTargetGrow}
	var best Hookable
	for _, o := range h.found {
		l, ok := o.Owner().(Hookable)
		if !ok || l == Hookable(h.owner) && h.age < hookOwnerAge || h.ridesWithOwner(r, o) {
			continue
		}
		bLo, bHi, ok := l.hookBox()
		if !ok {
			continue
		}
		bLo, bHi = bLo.Sub(grow), bHi.Add(grow)
		at := 0.0
		if !shape.Contains(from, bLo, bHi) {
			var enters bool
			if at, enters = shape.Enters(from, to, bLo, bHi); !enters {
				continue
			}
		}
		if at < limit {
			limit, best = at, l
		}
	}
	switch {
	case best != nil:
		// BDS flies the hook as a projectile, so the block of its hit is told of it, and a hit
		// on an entity names no block, which leaves the one at 0 0 0: a bell there rings.
		h.hitOrigin(r, from.Add(h.vel.Mul(float32(limit))))
		h.target = best
		h.setGravity(false)
		h.entity.Send(actorData(h.entity.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyTarget: h.targetID()}))
		best.hookedBy(h, r)
		return true
	case hitBlock:
		return true
	}
	return false
}

// ridesWithOwner reports that o carries the angler or rides on them: the hook flies past both,
// as BDS's hit check leaves them out.
func (h *FishingHook) ridesWithOwner(r *world.Region, o *world.Entity) bool {
	if h.owner == nil || h.owner.entity == nil || h.owner.entity.Region() != r {
		return false
	}
	return h.s.vehicleOf(h.owner.entity) == o.UniqueID() || h.s.vehicleOf(o) == h.owner.uniqueID
}

// hitOrigin tells the block at 0 0 0 of the hook's hit on an entity. The hook may be far
// from there, in another region: the block is told where it lives, if its chunk is loaded.
func (h *FishingHook) hitOrigin(r *world.Region, at mgl32.Vec3) {
	if _, ok := r.Block(cube.Pos{}, 0); ok {
		h.s.projectileHitBlock(r, cube.Pos{}, at, false, false, h.owner, entityname.FishingHook)
		return
	}
	s := h.s
	r.Dimension().RunIfLoaded(world.ChunkPos(0, 0), func(o *world.Region) {
		if _, ok := o.Block(cube.Pos{}, 0); ok {
			s.projectileHitBlock(o, cube.Pos{}, at, false, false, h.owner, entityname.FishingHook)
		}
	})
}

// move is BDS's actor move by its speed through the blocks' boxes (shape.Push): y then x then z,
// first out of a block its box is in, the shortest way, while its depenetration state allows it.
// An axis that went other than its speed touched something and loses its speed; a downward move
// that is stopped lands it, and one with no up or down part keeps what it was.
func (h *FishingHook) move(r *world.Region, pos mgl32.Vec3) mgl32.Vec3 {
	lo, hi := h.box(pos)
	done, loaded := h.s.shapes().Push(r, lo, hi, h.vel, &h.depen)
	if !loaded {
		done = mgl32.Vec3{}
	}
	h.onGround = done[1] != h.vel[1] && h.vel[1] < 0 || h.onGround && done[1] == h.vel[1] && h.vel[1] == 0
	h.against = false
	for axis := range 3 {
		if done[axis] == h.vel[axis] {
			continue
		}
		h.against = h.against || axis != 1
		h.vel[axis] = 0
	}
	return pos.Add(done)
}

// ownerHolds is the check that ends the tick: the angler must be alive in this region,
// holding a fishing rod, within hookOwnerReach2 of the hook.
func (h *FishingHook) ownerHolds(r *world.Region, pos mgl32.Vec3) bool {
	p := h.owner
	if p == nil || p.entity == nil || p.dead() || p.entity.Region() != r || p.fishHook != h {
		return false
	}
	if p.inventory.Held().Name != itemname.FishingRod {
		return false
	}
	d := pos.Sub(p.feet())
	return d.Dot(d) <= hookOwnerReach2
}
