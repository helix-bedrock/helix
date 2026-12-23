package player

import (
	"maps"
	"math"

	"github.com/helix-bedrock/helix/server/plugin"

	"github.com/helix-bedrock/entity/behavior"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// An item actor's numbers, from BDS 1.26.60.
const (
	itemHalfSize = 0.125
	// itemLifetime is how many ticks an item stays in the world.
	itemLifetime = 6000
	// itemMergeInterval is how often, in ticks, an item looks for items to
	// join.
	itemMergeInterval = 25
	// itemMergeReach is how far past its box an item joins others.
	itemMergeReach = 0.5
	// itemNeverPickedUp is a pick-up delay that never counts down.
	itemNeverPickedUp = 0xFFFF
	// itemRestSpeed is the squared speed under which an item on the ground
	// moves only every fourth tick.
	itemRestSpeed = 0.0001
	itemRestTicks = 4

	itemGravity        = 0.04
	itemAirDrag        = 0.98
	itemGroundDrag     = 0.58800006
	itemWaterDrag      = 0.99
	itemLavaDrag       = 0.95
	itemBuoyancyTarget = 0.06
	itemBuoyancyAdd    = 0.0005
	itemBuoyancyRate   = 0.01

	// itemFlags are an item's actor flags.
	itemFlags = 1<<protocol.EntityDataFlagHasGravity | 1<<protocol.EntityDataFlagHasCollision
	// itemViewInterval is how often, in ticks, an item's name tag is updated.
	itemViewInterval = 20

	// itemIdentifier is what an item is saved as; itemHealth is the health
	// BDS gives a new one.
	itemIdentifier = "minecraft:item"
	itemHealth     = 5

	// liquidFalling is the bit of liquid_depth that marks a falling liquid.
	liquidFalling = 8
)

// ItemActor is an item lying in the world. Its stack is the server's: it was
// taken from a slot the server checked and is never replaced by anything a
// client sends. Runs: owner of its entity.
type ItemActor struct {
	s      *Host
	entity *world.Entity
	stack  ItemStack
	vel    mgl32.Vec3

	age, pickupDelay, throwTime int32
	onGround, taken             bool
	// noClip is its collision being off while it rises out of closed-in blocks.
	noClip bool
	// thinking is set in its think step, when a change of noClip waits for Input to be sent
	// (flagsDirty); next is the move the step worked out.
	thinking, flagsDirty bool
	next                 thought
	// saved keeps what BDS saved for the item that Helix does not use (its
	// health, owner and the actor fields), written back as it was.
	saved map[string]any
	// health is what explosions and fire take from.
	health int32
	// burnTicks is its on-fire timer; burnShown whether those who see it were told.
	burnTicks int32
	burnShown bool
	// rule and view are a plugin's: who sees the item and what they are shown.
	rule func(p *Player) bool
	view func(p *Player, v *ItemView)
	// lifetime is the age this item vanishes at; 0 is the server's.
	lifetime int32
	// thrower is the player who dropped the item, NoID for none (not saved): admiring and
	// bartering mobs read it.
	thrower behavior.ID
	// fished is that a fishing rod caught the item, which clients are told.
	fished bool
	// start is where it spawns, kept for its ItemSpawnEvent before it is in the world.
	start mgl32.Vec3
	// stay keeps it from going straight back through the nether portal it came out of.
	stay portalStay
}

// ItemLifetimeForever is a lifetime that never ends.
const ItemLifetimeForever int32 = -1

// Stack returns the item's stack.
func (i *ItemActor) Stack() ItemStack { return i.stack }

// Entity returns the item's entity.
func (i *ItemActor) Entity() *world.Entity { return i.entity }

// SpawnItem adds stack to the dimension as an item lying at pos, moving at vel blocks per
// tick, which may be picked up after the drop delay a player's drop has. Runs: anywhere.
func (s *Host) SpawnItem(d *world.Dimension, stack ItemStack, pos, vel mgl32.Vec3) *ItemActor {
	return s.spawnItem(d, stack, pos, vel, dropPickupDelay, 0)
}

// spawnItem adds an item to the dimension. It fires no ItemSpawnEvent: see spawnItemFor.
func (s *Host) spawnItem(d *world.Dimension, stack ItemStack, pos, vel mgl32.Vec3, pickupDelay, throwTime int32) *ItemActor {
	i := s.newItem(stack, vel, pickupDelay, throwTime)
	d.Add(i.enter(d, pos, world.Rotation{}))
	return i
}

// spawnItemFor is spawnItem in r's dimension with the item's ItemSpawnEvent: nothing spawns
// if a listener refused it or left it empty.
func (s *Host) spawnItemFor(r *world.Region, stack ItemStack, pos, vel mgl32.Vec3, pickupDelay, throwTime int32) {
	s.placeItem(r, s.newItem(stack, vel, pickupDelay, throwTime), pos)
}

// placeItem adds i, which newItem built, to r's dimension at pos after its ItemSpawnEvent.
func (s *Host) placeItem(r *world.Region, i *ItemActor, pos mgl32.Vec3) {
	i.start = pos
	if !i.spawnAllowed(r, pos) || i.stack.Empty() || i.taken {
		return
	}
	r.Add(i.enter(r.Dimension(), pos, world.Rotation{}))
}

// newItem builds an item that is not in the world yet.
func (s *Host) newItem(stack ItemStack, vel mgl32.Vec3, pickupDelay, throwTime int32) *ItemActor {
	// A stack in the world has no slot, so no network ID the client names.
	stack.netID = 0
	s.offload(stack)
	return &ItemActor{s: s, stack: stack, vel: vel, pickupDelay: pickupDelay, throwTime: throwTime, health: itemHealth, thrower: behavior.NoID}
}

// enter makes the item's entity, to be added to the dimension.
func (i *ItemActor) enter(d *world.Dimension, pos mgl32.Vec3, rot world.Rotation) *world.Entity {
	// Random, since items saved by an earlier run keep their IDs.
	// Set before the entity goes live: its region may tick it before Add returns.
	i.entity = d.NewEntity(i.config(i.s.newUniqueID(), i.s.runtimeIDs.Add(1), pos, rot))
	return i.entity
}

// config is the item's entity.
func (i *ItemActor) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: i, Spawn: i.spawnPackets, Move: i.movePacket, Think: i.think, Input: i.tick, Save: i.saveEntity,
		VisibleTo: i.visibleFunc(), SpawnFor: i.spawnForFunc(),
	}
}

// saveEntity is the item as BDS saves it: the actor's fields, then Health, Age
// and the Item. The pick-up delays are not saved, so they end on a reload.
func (i *ItemActor) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if i.taken || i.stack.Empty() {
		return chunk.Entity{}, false
	}
	data := maps.Clone(i.saved)
	if data == nil {
		data = map[string]any{nbtkey.Health: int16(itemHealth)}
	}
	pos, rot := e.Position(), e.Rotation()
	var onGround uint8
	if i.onGround {
		onGround = 1
	}
	data[nbtkey.Health] = int16(i.health) //nolint:gosec // at most what it was saved with
	data[nbtkey.Identifier] = itemIdentifier
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{i.vel[0], i.vel[1], i.vel[2]}
	data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	data[nbtkey.OnGround] = onGround
	data[nbtkey.Age] = int16(min(i.age, math.MaxInt16)) //nolint:gosec // clamped: a plugin's lifetime can outlast the saved field
	data[nbtkey.Item] = i.stack.nbt(0, false)
	i.stay.save(data)
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// loadEntity is the world's EntityLoader: it brings back every entity kind the engine
// runs, each from its BDS save. Anything else stays saved until the engine runs it.
func (s *Host) loadEntity(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	if !s.loadKind(r, at, saved) {
		return false
	}
	if tags := world.LoadTags(saved.Data); len(tags) > 0 {
		for _, e := range r.AppendEntities(nil) {
			if e.UniqueID() == saved.ID {
				e.SetTags(tags)
			}
		}
	}
	return true
}

// loadKind brings a saved entity back by its type.
func (s *Host) loadKind(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	id, _ := saved.Data[nbtkey.Identifier].(string)
	switch {
	case id == itemIdentifier:
		return s.loadItem(r, at, saved)
	case id == entityname.XpOrb:
		return s.loadOrb(r, at, saved)
	case id == nameTNT:
		return s.loadTNT(r, at, saved)
	case id == fallingBlockID:
		return s.loadFallingBlock(r, at, saved)
	case IsCartItem(id):
		return s.loadCart(r, at, saved, id)
	case id == entityname.Boat || id == entityname.ChestBoat:
		return s.loadBoat(r, at, saved, id)
	case id == entityname.Cushion:
		return s.loadCushion(r, at, saved)
	case id == itemname.Painting:
		return s.loadPainting(r, at, saved)
	case id == leashKnotID:
		return s.loadKnot(r, at, saved)
	case id == entityname.FishingHook:
		// Its definition is minecraft:transient: a saved one does not come back.
		return true
	case s.isProjectile(id):
		return s.loadProjectile(r, at, saved, id)
	case id == entityname.EnderCrystal:
		return s.loadEndCrystal(r, at, saved)
	case id == nameEvokerFang:
		return s.loadFang(r, at, saved)
	case id == entityname.AreaEffectCloud:
		return s.loadCloud(r, at, saved)
	case id == entityname.OminousItemSpawner:
		return s.loadOminousItemSpawner(r, at, saved)
	case s.CanSpawnMob(id):
		return s.loadMob(r, at, saved, id)
	}
	return false
}

// loadItem brings back an item entity, as BDS loads its Age and Item, with no pick-up
// delays.
func (s *Host) loadItem(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	_, ok := s.restoreItem(r, at, saved)
	return ok
}

// restoreItem is loadItem returning the item it brought back, nil and false if the save
// holds none.
func (s *Host) restoreItem(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) (*ItemActor, bool) {
	item, ok := saved.Data[nbtkey.Item].(map[string]any)
	pos, okPos := floats(saved.Data[nbtkey.Pos])
	if !ok || !okPos || len(pos) != 3 {
		return nil, false
	}
	stack := itemFromNBT(item)
	if stack.Empty() {
		return nil, false
	}
	// The stack holds the item now, packed; keeping the decoded copy too held every dropped
	// shulker box of books twice, once as millions of map entries and strings. saveEntity
	// writes Item from the stack again.
	delete(saved.Data, nbtkey.Item)
	s.offload(stack)
	i := &ItemActor{s: s, stack: stack, saved: saved.Data, health: itemHealth}
	i.stay.load(saved.Data)
	if h, isShort := saved.Data[nbtkey.Health].(int16); isShort {
		i.health = int32(h)
	}
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		i.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	var rot world.Rotation
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		rot = world.Rotation{Yaw: v[0], Pitch: v[1], HeadYaw: v[0]}
	}
	age, _ := saved.Data[nbtkey.Age].(int16)
	i.age = int32(age)
	onGround, _ := saved.Data[nbtkey.OnGround].(uint8)
	i.onGround = onGround != 0
	i.entity = r.AddLoadedEntity(at, i.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, rot))
	if s.game != nil && s.game.itemLoadEv.Has() {
		s.game.itemLoadEv.fire(&ItemLoadEvent{Item: i, Region: r, Pos: mgl32.Vec3{pos[0], pos[1], pos[2]}})
	}
	return i, true
}

// spawnPackets show the item to a player. The data is a first pass, not yet
// checked against what BDS sends.
func (i *ItemActor) spawnPackets(e *world.Entity) []packet.Packet {
	return []packet.Packet{i.addPacket(e, ItemView{Stack: i.stack})}
}

// TicksLeft returns how many ticks of being loaded the item has before it
// vanishes, or ItemLifetimeForever if it never does. Runs: owner of its entity.
func (i *ItemActor) TicksLeft() int32 {
	lifetime := i.lifetimeTicks()
	if lifetime == ItemLifetimeForever {
		return ItemLifetimeForever
	}
	return max(lifetime-i.age, 0)
}

// SetLifetime sets how many ticks old this item vanishes at, whatever the
// server's lifetime is; ItemLifetimeForever keeps it until it is picked up, and
// 0 goes back to the server's. An item already that old vanishes on its next
// tick. Like visibility rules it is not saved: set it again in [ItemLoadEvent].
// Runs: owner of the item's entity, or in an [ItemDropEvent].
func (i *ItemActor) SetLifetime(ticks int32) { i.lifetime = ticks }

// lifetimeTicks is the age this item vanishes at: its own, else the server's.
func (i *ItemActor) lifetimeTicks() int32 {
	if i.lifetime != 0 {
		return i.lifetime
	}
	if i.s.game == nil {
		return itemLifetime
	}
	if v := i.s.game.itemLifetime.Get(); v != 0 {
		return v
	}
	return itemLifetime
}

// SetItemLifetime changes how many ticks old items vanish at, for every item
// without its own lifetime, also those already in the world. Vanilla's is
// 6000; ItemLifetimeForever keeps them. by is the plugin that asks, nil for the
// server: a plugin's change goes when it is disabled. Runs: anywhere.
func (s *Host) SetItemLifetime(by *plugin.Owner, ticks int32) {
	s.game.itemLifetime.Set(by, "lifetime", func(v *int32) { *v = ticks })
}

// movePacket moves the item for the players who see it.
func (i *ItemActor) movePacket(e *world.Entity) packet.Packet {
	rot := e.Rotation()
	var flags byte
	if e.OnGround() {
		flags = packet.MoveFlagOnGround
	}
	return &packet.MoveActorAbsolute{
		EntityRuntimeID: e.RuntimeID(), Flags: flags, Position: e.Position(), Rotation: mgl32.Vec3{rot.Pitch, rot.Yaw, rot.HeadYaw},
	}
}

// tick is BDS's item actor tick: delays, liquids, merging, movement, age.
func (i *ItemActor) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || i.taken {
		return
	}
	if i.s.checkVoid(e); i.taken {
		return
	}
	if i.pickupDelay > 0 && i.pickupDelay != itemNeverPickedUp {
		i.pickupDelay--
	}
	if i.throwTime > 0 {
		i.throwTime--
	}
	if !i.next.ok {
		i.think(e)
	}
	st := i.next
	i.next = thought{}
	i.sendNoClip(e)
	if i.tickBurning(r, e, st.inWater); i.taken {
		return
	}
	if i.age > 0 && i.age%itemMergeInterval == 0 {
		i.mergeNearby(r, e.Position())
	}
	if i.taken {
		return
	}
	if !st.rest {
		i.place(r, e, st.pos, st.hitY)
		i.itemStickyBlocks(r, e.Position(), st.inWater)
	}
	// An item at rest is on something solid, so only a moving one can get into a portal.
	if (!st.rest || i.stay.cooldown > 0) && i.itemPortal(r, e) {
		return
	}
	if i.onGround {
		// An item on a big dripleaf tips it, moving or at rest, as any actor standing on one does.
		i.s.standOnDripleaf(r, e.Position().Sub(mgl32.Vec3{0, itemHalfSize, 0}))
	}
	i.sendViews(e)
	i.age++
	if lifetime := i.lifetimeTicks(); lifetime != ItemLifetimeForever && i.age >= lifetime {
		if !i.despawnAllowed(r) {
			// Kept: another lifetime from now.
			i.age = 0
			return
		}
		i.taken = true
		i.s.entityRemoved(e, RemoveDespawned)
		e.Remove()
	}
}

// liquidForces applies water's and lava's pull to the velocity. It returns
// whether gravity applies and whether the item is in water.
func (i *ItemActor) liquidForces(r *world.Region, pos mgl32.Vec3) (gravity, inWater bool) {
	at := world.BlockAt(pos)
	k, falling := liquidAt(i.s.reg, r, at)
	if k == 0 || falling {
		return true, k == registry.MaterialWater
	}
	drag := float32(itemWaterDrag)
	if k == registry.MaterialLava {
		drag = itemLavaDrag
	}
	y := i.vel[1] + itemBuoyancyAdd
	i.vel = mgl32.Vec3{i.vel[0] * drag, (itemBuoyancyTarget-y)*itemBuoyancyRate + y, i.vel[2] * drag}
	return false, k == registry.MaterialWater
}

// liquidAt returns the Material of the liquid at pos (0 for none) and
// whether it is falling, in either block layer.
func liquidAt(reg *registry.Registry, r *world.Region, pos cube.Pos) (material uint8, falling bool) {
	var cc world.ChunkCache
	return cachedLiquidAt(reg, r, &cc, pos)
}

// cachedLiquidAt is liquidAt, finding the chunk through cc first.
func cachedLiquidAt(reg *registry.Registry, r *world.Region, cc *world.ChunkCache, pos cube.Pos) (material uint8, falling bool) {
	for layer := uint8(0); layer < 2; layer++ {
		b, ok := r.CachedBlock(cc, pos, layer)
		if !ok {
			continue
		}
		m := reg.Blocks.Properties(b).Material
		if m == registry.MaterialWater || m == registry.MaterialLava {
			depth, _ := reg.Blocks.States(b)[statename.LiquidDepth].(int32)
			return m, depth&liquidFalling != 0
		}
	}
	return 0, false
}

// mergeNearby joins the item with the items around it.
func (i *ItemActor) mergeNearby(r *world.Region, pos mgl32.Vec3) {
	// Both boxes count: BDS grows this item's box by the reach and takes every item
	// whose box it touches.
	reach := float32(2*itemHalfSize + itemMergeReach)
	// A pooled buffer: a pile of items holds far more than a stack buffer, and items
	// think in parallel. A merge removes entities, so the scan works on a copy.
	sc := i.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, pos[0]-reach, pos[2]-reach, pos[0]+reach, pos[2]+reach)
	for _, o := range sc.list {
		other, ok := o.Owner().(*ItemActor)
		if !ok || other == i || other.taken {
			continue
		}
		if p := o.Position(); boxesApart(pos, p, reach) {
			continue
		}
		if i.merge(r, other) && i.taken {
			return
		}
	}
}

// boxesApart reports whether two item positions are further apart than d on
// any axis.
func boxesApart(a, b mgl32.Vec3, d float32) bool {
	for n := range 3 {
		if diff := a[n] - b[n]; diff > d || diff < -d {
			return true
		}
	}
	return false
}

// merge joins two items as BDS does: the larger stack stays, the other on a
// tie, if the stacks match and fit one slot. Items a plugin set apart never
// merge (see setApart), nor do those an ItemMergeEvent listener keeps apart.
func (i *ItemActor) merge(r *world.Region, o *ItemActor) bool {
	keep, gone, ok := i.mergeable(o)
	if !ok || !i.mergeAllowed(r, gone, keep) {
		return false
	}
	// A listener may have changed either stack or taken either item away.
	if keep, gone, ok = i.mergeable(o); !ok || keep.taken || gone.taken {
		return false
	}
	keep.stack.Count += gone.stack.Count
	keep.pickupDelay = max(keep.pickupDelay, gone.pickupDelay)
	keep.age = min(keep.age, gone.age)
	gone.taken = true
	gone.entity.ItemsMoved()
	keep.entity.ItemsMoved()
	gone.entity.Remove()
	if keep.view == nil && gone.view != nil {
		keep.SetView(gone.view)
		return true
	}
	keep.showCount()
	return true
}

// mergeable reports whether the item and o may join, and which of them stays.
func (i *ItemActor) mergeable(o *ItemActor) (keep, gone *ItemActor, ok bool) {
	if i.setApart(o) || i.pickupDelay == itemNeverPickedUp || o.pickupDelay == itemNeverPickedUp || !o.stack.stacksWith(i.stack) {
		return nil, nil, false
	}
	keep, gone = o, i
	if o.stack.Count < i.stack.Count {
		keep, gone = i, o
	}
	if int(keep.stack.Count)+int(gone.stack.Count) > int(keep.stack.maxStack(i.s.reg)) {
		return nil, nil, false
	}
	return keep, gone, true
}

// think works out the item's move from the blocks alone (see host_clip_steps.go): the liquid's pull,
// the push out of blocks, gravity and the collision. BDS does these after the item burns
// and merges; neither changes the speed.
func (i *ItemActor) think(e *world.Entity) {
	r := e.Region()
	if r == nil || i.taken {
		return
	}
	i.thinking = true
	pos := e.Position()
	i.applyFlow(r, pos)
	gravity, inWater := i.liquidForces(r, pos)
	// BDS looks from the bottom of the box; its position is half the box above that.
	i.pushOut(r, e, mgl32.Vec3{pos[0], pos[1] - itemHalfSize, pos[2]}, pos)
	st := thought{ok: true, inWater: inWater}
	st.rest = i.onGround && i.vel.Dot(i.vel) <= itemRestSpeed && !inWater && i.age%itemRestTicks != 0
	if !st.rest {
		if gravity {
			i.vel[1] -= itemGravity
		}
		st.pos, st.hitY = i.collide(r, pos)
	}
	i.thinking = false
	i.next = st
}

// sendNoClip tells those who see the item that its think step turned its collision on or off.
func (i *ItemActor) sendNoClip(e *world.Entity) {
	if !i.flagsDirty {
		return
	}
	i.flagsDirty = false
	// An item with a view keeps its flags with its name; an orb never sent any.
	if i.entity == e && i.view == nil {
		i.sendFlags(e)
	}
}

// place puts the item where its move took it and applies the drag.
func (i *ItemActor) place(r *world.Region, e *world.Entity, pos mgl32.Vec3, hitY bool) {
	onGround := hitY && i.vel[1] < 0
	if hitY {
		i.vel[1] = i.s.landingBounce(r, pos.Sub(mgl32.Vec3{0, itemHalfSize, 0}), i.vel[1])
	}
	i.onGround = onGround
	if !e.Apply(world.Movement{Pos: pos, Rot: e.Rotation(), OnGround: onGround, Tick: e.Tick()}) {
		i.vel = mgl32.Vec3{}
		return
	}
	drag := float32(itemAirDrag)
	if hitY {
		drag = itemGroundDrag
		below := cube.Pos{itemFloor(pos[0]), itemFloor(pos[1]-itemHalfSize) - 1, itemFloor(pos[2])}
		if b, ok := r.Block(below, 0); ok && b != i.s.reg.Blocks.Air() {
			drag = i.s.reg.Blocks.Properties(b).Friction * itemAirDrag
		}
	}
	i.vel = mgl32.Vec3{i.vel[0] * drag, i.vel[1] * itemAirDrag, i.vel[2] * drag}
}

// collide returns where the item ends up, clipping y, then x, then z against
// the blocks, and stops the velocity on x and z where it hit. hitY reports a
// hit on the y axis; the caller still needs the velocity's sign.
func (i *ItemActor) collide(r *world.Region, pos mgl32.Vec3) (out mgl32.Vec3, hitY bool) {
	if i.noClip {
		return pos.Add(i.vel), false
	}
	pos, pushed := i.s.depenetrate(r, pos, itemHalfSize)
	hitY = pushed[1]
	for _, axis := range [...]int{0, 2} {
		if pushed[axis] {
			i.vel[axis] = 0
		}
	}
	for _, axis := range [...]int{1, 0, 2} {
		d := i.clip(r, pos, axis, i.vel[axis])
		if d != i.vel[axis] {
			if axis == 1 {
				hitY = true
			} else {
				i.vel[axis] = 0
			}
		}
		pos[axis] += d
	}
	return pos, hitY
}

// depenetrateLimit is the deepest overlap with a block's box, in blocks on each axis,
// that the move pushes an item out of at once, as BDS's move does.
const depenetrateLimit = 1.0

// depenetrate moves a box half across around pos out of the block boxes it is inside,
// as BDS's move does before it sweeps: each box it overlaps on all three axes pushes it
// the shortest way out (x before y before z on a tie), boxes taken from the last to the
// first, each seeing where the earlier ones moved it. So an item dropped into the lower
// half of a stair is pushed off the step onto the slab instead of falling through.
// pushed reports the axes it was moved along.
func (s *Host) depenetrate(r *world.Region, pos mgl32.Vec3, half float32) (out mgl32.Vec3, pushed [3]bool) {
	lo := mgl32.Vec3{pos[0] - half, pos[1] - half, pos[2] - half}
	hi := mgl32.Vec3{pos[0] + half, pos[1] + half, pos[2] + half}
	// One block lower too, for the 1.5 high boxes of fences and walls.
	for x := itemFloor(hi[0]); x >= itemFloor(lo[0]); x-- {
		for y := itemFloor(hi[1]); y >= itemFloor(lo[1])-1; y-- {
			for z := itemFloor(hi[2]); z >= itemFloor(lo[2]); z-- {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				origin := mgl32.Vec3{float32(x), float32(y), float32(z)}
				boxes := s.boxesFor(r, cube.Pos{x, y, z}, b, lo, hi)
				for n := len(boxes) - 1; n >= 0; n-- {
					axis, by := exitBox(lo, hi, origin, boxes[n])
					if by == 0 {
						continue
					}
					lo[axis] += by
					hi[axis] += by
					pos[axis] += by
					pushed[axis] = true
				}
			}
		}
	}
	return pos, pushed
}

// exitBox returns the shortest way out of a block's box at origin for the box lo..hi:
// the axis and the signed distance, or 0 when lo..hi is not inside it on all three axes
// or the way out is deeper than depenetrateLimit.
func exitBox(lo, hi, origin mgl32.Vec3, box registry.Box) (int, float32) {
	best, by := 0, float32(0)
	for n := range 3 {
		up := origin[n] + box[n+3] - lo[n]
		down := hi[n] - (origin[n] + box[n])
		if up <= clipSkin || down <= clipSkin {
			return 0, 0
		}
		d := up
		if down < up {
			d = -down
		}
		if n == 0 || abs32(d) < abs32(by) {
			best, by = n, d
		}
	}
	if abs32(by) > depenetrateLimit {
		return 0, 0
	}
	return best, by
}

// clip returns how far of d the item's box can move along axis before it
// hits a block. A block not loaded stops it.
func (i *ItemActor) clip(r *world.Region, pos mgl32.Vec3, axis int, d float32) float32 {
	return i.s.clipMove(r, pos, itemHalfSize, axis, d)
}

// clipMove returns how far of d a box half across around pos can move along axis before
// it hits a block. A block not loaded stops it.
func (s *Host) clipMove(r *world.Region, pos mgl32.Vec3, half float32, axis int, d float32) float32 {
	if d == 0 {
		return 0
	}
	lo := mgl32.Vec3{pos[0] - half, pos[1] - half, pos[2] - half}
	hi := mgl32.Vec3{pos[0] + half, pos[1] + half, pos[2] + half}
	return s.clipSweep(r, lo, hi, axis, d)
}

// clipSweep returns how far of d the box from lo to hi can move along axis before it hits
// a block. A block not loaded stops it. It looks one block lower than the box too: a
// fence's, wall's or fence gate's box is 1.5 high and reaches into the block above it.
func (s *Host) clipSweep(r *world.Region, lo, hi mgl32.Vec3, axis int, d float32) float32 {
	sweepLo, sweepHi := lo, hi
	if d < 0 {
		sweepLo[axis] += d
	} else {
		sweepHi[axis] += d
	}
	var cc world.ChunkCache
	for x := itemFloor(sweepLo[0]); x <= itemFloor(sweepHi[0]); x++ {
		for y := itemFloor(sweepLo[1]) - 1; y <= itemFloor(sweepHi[1]); y++ {
			for z := itemFloor(sweepLo[2]); z <= itemFloor(sweepHi[2]); z++ {
				b, ok := r.CachedBlock(&cc, cube.Pos{x, y, z}, 0)
				if !ok {
					return 0
				}
				origin := mgl32.Vec3{float32(x), float32(y), float32(z)}
				for _, box := range s.boxesFor(r, cube.Pos{x, y, z}, b, lo, hi) {
					d = clipBox(lo, hi, origin, box, axis, d)
				}
			}
		}
	}
	return d
}

// clipSkin is how far a box may overlap a block's box and still count as touching it.
// Entities keep their centre, so the box worked out from it is off by float32 rounding:
// TNT lit on a block with its top at y=64 has feet at 63.999996, inside the block,
// which would then not stop it and it fell through.
const clipSkin = 1e-3

// clipBox shortens d if the box lo..hi moving along axis hits box, a block's
// collision box at origin. A box it is already inside, by more than clipSkin, does
// not stop it.
func clipBox(lo, hi, origin mgl32.Vec3, box registry.Box, axis int, d float32) float32 {
	for n := range 3 {
		if n != axis && (hi[n] <= origin[n]+box[n]+clipSkin || lo[n] >= origin[n]+box[n+3]-clipSkin) {
			return d
		}
	}
	if d > 0 {
		if gap := origin[axis] + box[axis] - hi[axis]; gap >= -clipSkin && gap < d {
			return max(gap, 0)
		}
		return d
	}
	if gap := origin[axis] + box[axis+3] - lo[axis]; gap <= clipSkin && gap > d {
		return min(gap, 0)
	}
	return d
}

func itemFloor(f float32) int { return int(math.Floor(float64(f))) }
