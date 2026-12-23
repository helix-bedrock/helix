package player

import (
	"maps"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Minecarts, from BDS 1.26.60's Minecart classes and movement systems, and their
// definitions in the behaviour pack.
const (
	nameMinecart       = "minecraft:minecart"
	nameChestMinecart  = "minecraft:chest_minecart"
	nameHopperMinecart = "minecraft:hopper_minecart"
	nameTNTMinecart    = "minecraft:tnt_minecart"

	// cartHalfWidth is half its 0.98 box, cartHeight its height, cartOffset how far above
	// the bottom of its box its position is.
	cartHalfWidth = 0.49
	cartHeight    = 0.7
	cartOffset    = 0.35
	// cartAboveRail lifts it clear of what the rail stands on.
	cartAboveRail = 0.00001

	cartGravity = 0.04
	// cartMaxSpeed is rail_movement's default, in blocks a tick along one axis.
	cartMaxSpeed = 0.4
	// cartRailSpeedCap stops it gaining speed for ever on the rail.
	cartRailSpeedCap = 2
	// cartRiddenScale slows the move of a cart with a rider, not its speed.
	cartRiddenScale = 0.75
	// cartSlowRidden and cartSlowEmpty are the slowdowns on rails; a cart with slots
	// slows by cartSlowFull plus cartSlowPerSignal for each signal below full.
	cartSlowRidden    = 0.997
	cartSlowEmpty     = 0.96
	cartSlowFull      = 0.98
	cartSlowPerSignal = 0.001
	// cartSlopePush is what a slope adds a tick.
	cartSlopePush = 0.0078125
	// cartBrake halves the speed on a powered rail with no power, down to cartBrakeMin,
	// below which it stops. Those are squared lengths.
	cartBrake    = 0.5
	cartBrakeMin = 0.0009
	// cartBoost is what a powered rail adds, cartBoostFrom the speed it needs to add it,
	// cartKick what it gives a cart at rest against a block.
	cartBoost     = 0.06
	cartBoostFrom = 0.01
	cartKick      = 0.02
	// cartHillGain is the speed gained for each block fallen along the rail.
	cartHillGain = 0.05
	// cartGroundDrag is off rails on the ground.
	cartGroundDrag = 0.5
	// cartBounceKeep is what a cart keeps of a bounce in the tick it lands.
	cartBounceKeep = 0.95
	// cartPushInput is a rider's push when it walks forward, up to cartPushInputLimit
	// (a squared speed).
	cartPushInput      = 0.1
	cartPushInputLimit = 0.01
	// cartPush is pushable_by_entity's legacy_minecart strength times its push_scale_self;
	// cartPushMin a squared min_distance.
	cartPush    = 0.05
	cartPushMin = 0.0001
	// cartPushReach is how far the box grows for what pushes; cartPushAlong how far along
	// its rail a cart pushes others; cartPushAligned how straight two carts must meet to
	// push each other; cartPushKeep what is left of their speed when they do.
	cartPushReach   = 0.2
	cartPushAlong   = 0.2
	cartPushAligned = 0.8
	cartPushKeep    = 0.2
	// cartTurnFlip is how many degrees of turn in a tick means it now runs backwards.
	cartTurnFlip = 170
	// cartMoved is the squared distance it needs to move to turn.
	cartMoved = 0.001

	// cartNewIntegrity is what a cart starts with and cartIntegrity what it comes back to, a
	// point a tick, once hits took it below; damage counts cartHitScale times. All measured on
	// BDS 1.26.70.
	cartNewIntegrity = 40
	cartIntegrity    = 20
	cartHitScale     = 8
	cartHurtTime     = 10

	// cartDispenseOut is how far from the middle of the block a dispenser puts a cart.
	cartDispenseOut = 0.125
	// cartDropDelay is the pick-up delay of what a broken cart leaves.
	cartDropDelay = 10

	// cartTNTPower is its explosion, cartTNTFuse its fuse in ticks. A fall over cartTNTFall
	// blocks sets it off at once.
	cartTNTPower = 3
	cartTNTFuse  = 80
	cartTNTFall  = 3.5

	// cartSeatY is rideable's seat, from entities/minecart.json.
	cartSeatY = -0.2
	// cartReach is how far a player may be from a cart to use it.
	cartReach = 12
	// cartScan is how far to look for what touches a cart.
	cartScan  = 2
	cartFlags = 1<<protocol.EntityDataFlagHasGravity | 1<<protocol.EntityDataFlagHasCollision | 1<<protocol.EntityDataFlagStackable

	cartKeyFuse = "Fuse"
	cartKeyLit  = "IsFuseLit"
)

// cartSpec is one kind of minecart.
type cartSpec struct {
	id string
	// machine is its slots, if it has any. Its window is what the cart says it holds;
	// opens is the window the client is told to open, which BDS sets apart:
	// a chest cart opens a plain container and a hopper cart a hopper.
	machine *machineSpec
	opens   byte
	rides   bool
	hopper  bool
	tnt     bool
}

var cartSpecs = map[string]*cartSpec{
	nameMinecart:      {id: nameMinecart, rides: true},
	nameChestMinecart: {id: nameChestMinecart, opens: byte(protocol.ContainerTypeContainer), machine: &machineSpec{id: "Chest", size: chestSize, window: byte(protocol.ContainerTypeCartChest)}},
	nameHopperMinecart: {id: nameHopperMinecart, hopper: true, opens: byte(protocol.ContainerTypeHopper),
		machine: &machineSpec{id: "Hopper", size: 5, window: byte(protocol.ContainerTypeCartHopper)}},
	nameTNTMinecart: {id: nameTNTMinecart, tnt: true},
}

// Minecart is any of the four minecarts. Its numbers are its own, so a plugin can change
// them: see [Minecart.SetMaxSpeed]. Runs: owner of its entity.
type Minecart struct {
	// awayIDs are the mobs that rode the cart when it was saved, for awayTicks more ticks:
	// each gets back on once it is loaded too.
	awayIDs   []int64
	awayTicks int32

	s      *Host
	spec   *cartSpec
	entity *world.Entity
	vel    mgl32.Vec3
	// next is the move its think step worked out.
	next thought

	maxSpeed float32
	onGround bool
	gone     bool
	flipped  bool

	seats              *ride.Vehicle
	moved              mgl32.Vec3
	hurtTime, hurtSide int32
	integrity          int32

	// chest is its slots, a [Chest] with no block behind it.
	chest *Chest
	// hopperOff is an activator rail having stopped its hopper; hopperWait the ticks to
	// its next go.
	hopperOff  bool
	hopperWait int32
	// lit and fuse are a TNT cart's.
	lit  bool
	fuse int32

	// saved is what a saved cart held that Helix does not read, written back unchanged.
	saved map[string]any
	// near is pushes' list of the entities around the cart, kept between ticks.
	near []*world.Entity
	// stacked is moveBy's list of the entities around the cart while it thinks, and
	// stackedAt the boxes of the other stackable entities (carts and boats) among them.
	stacked   []*world.Entity
	stackedAt []stackSolid
	// stay keeps it from going straight back through the nether portal it came out of.
	stay portalStay
	// fall is how far it has fallen (countFall).
	fall float32
}

// Entity returns the cart's entity.
func (m *Minecart) Entity() *world.Entity { return m.entity }

// Velocity returns its speed in blocks a tick.
func (m *Minecart) Velocity() mgl32.Vec3 { return m.vel }

// SetVelocity sets its speed in blocks a tick.
func (m *Minecart) SetVelocity(v mgl32.Vec3) { m.vel = v }

// SetMaxSpeed sets how fast it may go along one axis.
func (m *Minecart) SetMaxSpeed(blocksPerTick float32) { m.maxSpeed = blocksPerTick }

// Rider returns who rides it, if anyone.
func (m *Minecart) Rider() *Player { return m.rider() }

// rider is who sits in it, if anyone.
func (m *Minecart) rider() *Player {
	if m.seats == nil {
		return nil
	}
	p, _ := m.seats.First().(*Player)
	return p
}

// Chest returns its slots, nil for a plain or TNT cart.
func (m *Minecart) Chest() *Chest { return m.chest }

// IsCartItem reports whether the item called name is a minecart.
func IsCartItem(name string) bool { _, ok := cartSpecs[name]; return ok }

// SpawnMinecart adds the cart whose entity and item is called id. Nil if there is none
// by that name. Runs: any goroutine.
func (s *Host) SpawnMinecart(d *world.Dimension, id string, pos mgl32.Vec3) *Minecart {
	m := s.newCart(id)
	if m == nil {
		return nil
	}
	// Set before the entity goes live: its region may tick it before Add returns.
	m.entity = d.NewEntity(m.config(s.newUniqueID(), s.runtimeIDs.Add(1), pos, world.Rotation{}))
	d.Add(m.entity)
	return m
}

func (s *Host) newCart(id string) *Minecart {
	spec, ok := cartSpecs[id]
	if !ok {
		return nil
	}
	m := &Minecart{s: s, spec: spec, maxSpeed: cartMaxSpeed, integrity: cartNewIntegrity}
	if spec.rides {
		m.seats = ride.New(cartRideRules())
	}
	if spec.machine != nil {
		m.chest = &Chest{s: s, lead: true, machine: spec.machine, cart: m}
	}
	return m
}

func (m *Minecart) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: m, Spawn: m.spawnPackets, Move: m.movePacket, Think: m.think, Input: m.tick, Save: m.saveEntity,
	}
}

// spawnPackets show it to a player. Not yet compared with what BDS sends.
func (m *Minecart) spawnPackets(e *world.Entity) []packet.Packet {
	meta := protocol.EntityMetadata{
		protocol.EntityDataKeyFlags: int64(m.flags()), protocol.EntityDataKeyWidth: float32(2 * cartHalfWidth),
		protocol.EntityDataKeyHeight: float32(cartHeight), protocol.EntityDataKeyScale: float32(1),
		protocol.EntityDataKeyStructuralIntegrity: m.integrity,
	}
	if spec := m.spec.machine; spec != nil {
		meta[protocol.EntityDataKeyContainerType] = spec.window
		meta[protocol.EntityDataKeyContainerSize] = int32(spec.size) //nolint:gosec // small
	}
	if m.lit {
		meta[protocol.EntityDataKeyFuseTime] = m.fuse
	}
	add := &packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: m.spec.id,
		Position: e.Position(), Velocity: m.vel, Yaw: e.Rotation().Yaw, EntityMetadata: meta,
	}
	if m.seats != nil {
		add.EntityLinks = m.seats.Links(e.UniqueID())
	}
	return []packet.Packet{add}
}

func (m *Minecart) flags() uint64 {
	f := uint64(cartFlags)
	if m.lit {
		f |= 1 << protocol.EntityDataFlagIgnited
	}
	return f
}

func (m *Minecart) movePacket(e *world.Entity) packet.Packet {
	rot := e.Rotation()
	var flags byte
	if e.OnGround() {
		flags = packet.MoveFlagOnGround
	}
	return &packet.MoveActorAbsolute{
		EntityRuntimeID: e.RuntimeID(), Flags: flags, Position: e.Position(), Rotation: mgl32.Vec3{rot.Pitch, rot.Yaw, rot.HeadYaw},
	}
}

// tick is one tick of the cart in BDS's order: hurt and gravity, the rail systems, what
// it touches, then what kind of cart it is.
func (m *Minecart) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || m.gone {
		return
	}
	if m.s.checkVoid(e); m.gone {
		return
	}
	m.settleRiders()
	checkRidden(m, r)
	lo, hi := cartBox(e.Position())
	if len(m.awayIDs) != 0 {
		// A saved rider that does not show up soon after the cart loads lost its seat.
		if m.awayTicks--; m.awayTicks <= 0 {
			m.awayIDs = nil
		}
	}
	m.s.carryMobs(m, lo, hi, &m.awayIDs)
	m.dropGoneViewers(r)
	start := e.Position()
	m.preTick(e)
	if !m.next.ok {
		m.think(e)
	}
	pos := m.next.pos
	m.next = thought{}
	m.moved = pos.Sub(start)
	rot := m.turn(start, pos, e.Rotation())
	if !e.Apply(world.Movement{Pos: pos, Rot: rot, OnGround: m.onGround, Tick: e.Tick()}) {
		m.vel = mgl32.Vec3{}
		pos = start
	}
	m.pushes(r, e, pos)
	if h := m.s.circuits.CartOnRail; h != nil {
		h(r, world.BlockAt(pos))
	}
	m.railSensor(r, pos)
	lo, hi = cartBox(pos)
	if (m.seats == nil || len(m.seats.Riders()) == 0) && m.s.vehiclePortal(r, e, lo, hi, &m.stay) {
		return
	}
	if burn := m.s.vehicleFire(r, lo, hi); burn > 0 {
		if m.spec.tnt {
			m.Burn()
		} else if m.Hurt(r, burn, nil) {
			return
		}
	}
	m.countFall(r, pos)
	switch {
	case m.spec.hopper:
		m.tickHopper(r, pos)
	case m.spec.tnt:
		m.tickFuse(r, e, start)
	}
}

// preTick is BDS's preNormalTick: the hurt counters, gravity, and slowing down on a rail.
// think works out the cart's move along the rails or through the blocks (see thought):
// gravity, the rail's slow down, speed and boost, and the collision. It reads its riders,
// who do not change while entities think.
func (m *Minecart) think(e *world.Entity) {
	r := e.Region()
	if r == nil || m.gone {
		return
	}
	start := e.Position()
	m.prePhysics(r, start)
	m.next = thought{pos: m.move(r, start), ok: true}
}

func (m *Minecart) preTick(e *world.Entity) {
	changed := false
	if m.hurtTime > 0 {
		m.hurtTime--
		changed = true
	}
	if m.integrity < cartIntegrity {
		m.integrity++
		changed = true
	}
	if changed {
		m.sendHurt(e)
	}
}

// prePhysics is the start of the cart's move: gravity and the slow down on rails.
func (m *Minecart) prePhysics(r *world.Region, pos mgl32.Vec3) {
	m.vel[1] -= cartGravity
	at := world.BlockAt(pos)
	if !m.s.railBlock(r, at) && m.s.railBlock(r, at.Side(cube.FaceDown)) {
		at = at.Side(cube.FaceDown)
	}
	if m.s.railBlock(r, at) {
		m.slowDown(r)
	}
}

// slowDown is applyNaturalSlowdown: a rider barely slows it, slots slow it by how full
// they are. It also takes away what gravity gave it.
func (m *Minecart) slowDown(r *world.Region) {
	scale := float32(cartSlowEmpty)
	switch {
	case m.chest != nil:
		scale = cartSlowFull + float32(fullPower-m.chest.ComparatorSignal(r, cube.Pos{}))*cartSlowPerSignal
	case m.rider() != nil:
		scale = cartSlowRidden
	}
	m.vel = mgl32.Vec3{m.vel[0] * scale, 0, m.vel[2] * scale}
}

// fullPower is the strongest signal a comparator reads.
const fullPower = 15

// solidBlock matches BDS as far as Helix has it.
func (s *Host) solidBlock(b uint32) bool {
	return s.attach != nil && s.attach.Solid(b)
}

// move is the rail systems around one actor move, in BDS's order: on to the rail, the
// speed along it, the move itself, back on to the rail and what a powered rail does.
func (m *Minecart) move(r *world.Region, start mgl32.Vec3) mgl32.Vec3 {
	rail, block, snapped := m.findRail(r, start)
	if !snapped {
		m.vel[0] = clampAbs(m.vel[0], m.maxSpeed)
		m.vel[2] = clampAbs(m.vel[2], m.maxSpeed)
		if m.onGround {
			m.vel[0] *= cartGroundDrag
			m.vel[2] *= cartGroundDrag
		}
		return m.moveBy(r, start, m.vel)
	}
	// BDS puts a cart on its rail through the world-wide position pass, which checks every
	// entity's chunk each tick a cart is on a rail (world.Dimension.CheckEntityChunks).
	r.Dimension().CheckEntityChunks()
	blocks := m.s.reg.Blocks
	states := blocks.States(block)
	dir := railDir(states)
	pos := railLine(rail, dir, start)
	golden := blocks.Name(block) == blockname.GoldenRail
	powered := golden && railBit(states)
	brake := golden && !powered
	step := m.railSpeed(dir, &brake)
	pos = m.moveBy(r, pos, step)
	pos = m.afterRail(r, rail, start, dir, pos)
	if powered && !brake {
		m.boost(r, rail, dir)
	}
	return pos
}

// box is the cart's box at pos.
func cartBox(pos mgl32.Vec3) (lo, hi mgl32.Vec3) {
	lo = mgl32.Vec3{pos[0] - cartHalfWidth, pos[1] - cartOffset, pos[2] - cartHalfWidth}
	return lo, mgl32.Vec3{pos[0] + cartHalfWidth, lo[1] + cartHeight, pos[2] + cartHalfWidth}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// tickHopper matches BDS, on HopperSystem's timer: the same pull as a
// hopper block from where the cart's middle is, then an item lying at the cart.
func (m *Minecart) tickHopper(r *world.Region, pos mgl32.Vec3) {
	if m.hopperOff || m.chest == nil {
		return
	}
	if m.hopperWait > 0 {
		m.hopperWait--
		return
	}
	m.hopperWait = m.s.redstone.Get().CartHopper.Every - 1
	lo, hi := cartBox(pos)
	centre := world.BlockAt(mgl32.Vec3{pos[0], (lo[1] + hi[1]) / 2, pos[2]})
	if !m.chest.fullSlots(m.chest.halfSize()) && m.chest.pullOrCollect(r, centre, &m.s.redstone.Get().Hopper) != hopperIdle {
		return
	}
	m.pickUpAround(r, lo, hi)
}

// pickUpAround takes the first item lying within reach of the cart's box.
func (m *Minecart) pickUpAround(r *world.Region, lo, hi mgl32.Vec3) {
	reach := m.s.redstone.Get().CartHopper.Reach
	grow := mgl32.Vec3{reach, 0, reach}
	lo, hi = lo.Sub(grow), hi.Add(grow)
	m.near = r.AppendEntitiesIn(m.near[:0], lo[0], lo[2], hi[0], hi[2])
	for _, o := range m.near {
		i, ok := o.Owner().(*ItemActor)
		if !ok || i.taken || i.rule != nil || i.pickupDelay == itemNeverPickedUp {
			continue
		}
		iLo, iHi, _, _ := m.s.EntityBox(o)
		if !shape.Overlaps(lo, hi, iLo, iHi) {
			continue
		}
		left := m.chest.Inventory(r).AddItem(i.stack)
		switch {
		case left.Empty():
			i.taken = true
			i.entity.ItemsMoved()
			i.entity.Remove()
		case left.Count != i.stack.Count:
			i.stack.Count = left.Count
			i.sendStackSize()
		}
		return
	}
}

// remove takes the cart out of the world with its rider and viewers let go.
func (m *Minecart) remove(r *world.Region) {
	m.gone = true
	letOffAll(m)
	if m.chest != nil {
		m.chest.closeViewers(r)
	}
	m.entity.Remove()
}

func (m *Minecart) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if m.gone {
		return chunk.Entity{}, false
	}
	data := maps.Clone(m.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos, rot := e.Position(), e.Rotation()
	data[nbtkey.Identifier] = m.spec.id
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{m.vel[0], m.vel[1], m.vel[2]}
	data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	if m.chest != nil {
		items := []any{}
		for i, s := range m.chest.items {
			if !s.Empty() {
				items = append(items, s.nbt(i, true))
			}
		}
		data[nbtkey.Items] = items
	}
	if m.spec.tnt {
		data[cartKeyFuse] = uint8(min(max(m.fuse, 0), math.MaxUint8)) //nolint:gosec // clamped
		data[cartKeyLit] = boolByte(m.lit)
	}
	// The mobs on board, as BDS's LinksTag. A player's seat is not kept in a cart.
	links := []any{}
	if m.seats != nil {
		for _, r := range m.seats.Riders() {
			if _, isMob := r.(*mob.Mob); isMob {
				links = append(links, map[string]any{linkEntityTag: r.RideID(), linkIDTag: int32(len(links))}) //nolint:gosec // few seats
			}
		}
	}
	if len(links) > 0 {
		data[linksTag] = links
	} else {
		delete(data, linksTag)
	}
	m.stay.save(data)
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// loadCart brings back a saved minecart.
func (s *Host) loadCart(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity, id string) bool {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	m := s.newCart(id)
	if m == nil {
		return false
	}
	m.saved = maps.Clone(saved.Data)
	m.stay.load(saved.Data)
	if m.seats != nil {
		m.awayIDs, m.awayTicks = loadLinks(saved.Data), reseatTicks
	}
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		m.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	var rot world.Rotation
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		rot = world.Rotation{Yaw: v[0], Pitch: v[1], HeadYaw: v[0]}
	}
	if m.chest != nil {
		for _, item := range compounds(saved.Data[nbtkey.Items]) {
			slot, _ := item[nbtkey.Slot].(uint8)
			if int(slot) < m.chest.halfSize() {
				m.chest.items[slot] = s.loadedItem(item)
			}
		}
		delete(m.saved, nbtkey.Items)
	}
	if m.spec.tnt {
		fuse, _ := saved.Data[cartKeyFuse].(uint8)
		lit, _ := saved.Data[cartKeyLit].(uint8)
		m.fuse, m.lit = int32(fuse), lit != 0
	}
	m.entity = r.AddLoadedEntity(at, m.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, rot))
	return true
}
