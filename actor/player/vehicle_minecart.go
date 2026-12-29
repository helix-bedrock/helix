package player

import (
	"maps"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/commandblock"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/internal/nbtnum"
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

	// cartDispenseOut is how far from the middle of the block a dispenser puts a cart.
	cartDispenseOut = 0.125
	// cartDropDelay is the pick-up delay of what a broken cart leaves.
	cartDropDelay = 10

	// cartTNTPower is its explosion. A fall over cartTNTFall blocks sets it off at once.
	cartTNTPower = 3
	// CartTNTFuse is the fuse of a TNT cart lit by a player or a rail, in ticks.
	CartTNTFuse = 80
	cartTNTFall = 3.5

	// CartSeatY is how high rideable's seat is above the cart's position, from entities/minecart.json.
	CartSeatY = -0.2
	// cartReach is how far a player may be from a cart to use it.
	cartReach = 12
	// cartScan is how far to look for what touches a cart.
	cartScan  = 2
	cartFlags = 1<<protocol.EntityDataFlagHasGravity | 1<<protocol.EntityDataFlagHasCollision | 1<<protocol.EntityDataFlagStackable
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
	// command is a cart with a command block in it.
	command bool
}

var cartSpecs = map[string]*cartSpec{
	nameMinecart:      {id: nameMinecart, rides: true},
	nameChestMinecart: {id: nameChestMinecart, opens: byte(protocol.ContainerTypeContainer), machine: &machineSpec{id: "Chest", size: chestSize, window: byte(protocol.ContainerTypeCartChest)}},
	nameHopperMinecart: {id: nameHopperMinecart, hopper: true, opens: byte(protocol.ContainerTypeHopper),
		machine: &machineSpec{id: "Hopper", size: 5, window: byte(protocol.ContainerTypeCartHopper)}},
	nameTNTMinecart:                 {id: nameTNTMinecart, tnt: true},
	entityname.CommandBlockMinecart: {id: entityname.CommandBlockMinecart, command: true},
}

// Minecart is any of the five minecarts. Its numbers are its own, so a plugin can change
// them: see [Minecart.SetMaxSpeed]. Runs: owner of its entity.
type Minecart struct {
	// awayIDs are the mobs that rode the cart when it was saved, for awayTicks more ticks:
	// each gets back on once it is loaded too.
	awayIDs   []int64
	awayTicks int32

	s      *Host
	spec   *cartSpec
	entity *world.Entity
	// cart is its movement: speed, top speed, on the ground, turned round.
	cart vehicle.Cart
	// next is the move its think step worked out.
	next thought

	gone bool

	seats *ride.Vehicle
	moved mgl32.Vec3
	// hull is how much more hits it takes, and how it shakes.
	hull vehicle.Hull
	// depen is its depenetration state; a minecart has always one-way collision.
	depen physics.Depenetration

	// chest is its slots, a [Chest] with no block behind it.
	chest *Chest
	// hopperOff is an activator rail having stopped its hopper; hopperWait the ticks to
	// its next go.
	hopperOff  bool
	hopperWait int32
	// lit and fuse are a TNT cart's.
	lit  bool
	fuse int32
	// command is a command block minecart's command block, nil for the others.
	command *commandblock.Cart
	// shown is what clients were last told of its command block.
	shown protocol.EntityMetadata
	// start is where this tick's move began: a TNT cart goes off there.
	start mgl32.Vec3

	// saved is what a saved cart held that Helix does not read, written back unchanged.
	saved map[string]any
	// near is pushes' list of the entities around the cart, kept between ticks.
	near []*world.Entity
	// stacked is moveBy's list of the entities around the cart while it thinks, and
	// stackedAt the boxes of the other stackable entities (carts and boats) among them.
	stacked   []*world.Entity
	stackedAt []vehicle.Solid
	// stay keeps it from going straight back through the nether portal it came out of.
	stay portalStay
	// water is whether it is in water, for the splash it makes getting in.
	water waterEntry
	noise vehicle.Noise
	// fall is how far it has fallen (countFall).
	fall float32
}

// Entity returns the cart's entity.
func (m *Minecart) Entity() *world.Entity { return m.entity }

// depenetration returns its depenetration state (see depenKeeper).
func (m *Minecart) depenetration() *physics.Depenetration { return &m.depen }

// Velocity returns its speed in blocks a tick.
func (m *Minecart) Velocity() mgl32.Vec3 { return m.cart.Vel }

// SetVelocity sets its speed in blocks a tick.
func (m *Minecart) SetVelocity(v mgl32.Vec3) { m.cart.Vel = v }

// SetMaxSpeed sets how fast it may go along one axis.
func (m *Minecart) SetMaxSpeed(blocksPerTick float32) { m.cart.MaxSpeed = blocksPerTick }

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

// ridden reports whether anyone sits in it, a player or a mob.
func (m *Minecart) ridden() bool { return m.seats != nil && len(m.seats.Riders()) != 0 }

// Chest returns its slots, nil for a plain or TNT cart.
func (m *Minecart) Chest() *Chest { return m.chest }

// IsCartItem reports whether the item called name is a minecart.
func IsCartItem(name string) bool { _, ok := cartSpecs[name]; return ok }

// SpawnMinecart adds the cart whose entity and item is called id. Nil if there is none
// by that name. Runs: as w's Add does.
func (s *Host) SpawnMinecart(w world.Place, id string, pos mgl32.Vec3) *Minecart {
	m := s.newCart(id)
	if m == nil {
		return nil
	}
	// Set before the entity goes live: its region may tick it before Add returns.
	m.entity = w.NewEntity(m.config(s.newUniqueID(), s.runtimeIDs.Add(1), pos, world.Rotation{}))
	w.Add(m.entity)
	return m
}

func (s *Host) newCart(id string) *Minecart {
	spec, ok := cartSpecs[id]
	if !ok {
		return nil
	}
	m := &Minecart{s: s, spec: spec, cart: vehicle.Cart{MaxSpeed: vehicle.CartMaxSpeed}, hull: vehicle.CartHull(), depen: alwaysOneWay()}
	if spec.rides {
		m.seats = ride.New(cartRideRules())
	}
	if spec.command {
		m.command = commandblock.NewCart()
		m.showCommand()
	}
	if spec.machine != nil {
		m.chest = &Chest{s: s, lead: true, machine: spec.machine, cart: m}
	}
	return m
}

func (m *Minecart) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: m, Target: targetKind(m), Spawn: m.spawnPackets, Move: m.movePacket, Think: m.think, Input: m.tick, Fuse: m.burnFuse, Primed: m.lit, Save: m.saveEntity,
	}
}

// spawnPackets show it to a player. Not yet compared with what BDS sends.
func (m *Minecart) spawnPackets(e *world.Entity) []packet.Packet {
	meta := protocol.EntityMetadata{
		protocol.EntityDataKeyFlags: int64(m.flags()), protocol.EntityDataKeyWidth: float32(2 * vehicle.CartHalfWidth),
		protocol.EntityDataKeyHeight: float32(vehicle.CartHeight), protocol.EntityDataKeyScale: float32(1),
		protocol.EntityDataKeyStructuralIntegrity: m.hull.Integrity(),
	}
	if spec := m.spec.machine; spec != nil {
		meta[protocol.EntityDataKeyContainerType] = spec.window
		meta[protocol.EntityDataKeyContainerSize] = int32(spec.size) //nolint:gosec // small
	}
	m.commandData(meta)
	if m.lit {
		meta[protocol.EntityDataKeyFuseTime] = m.fuse
	}
	add := &packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: m.spec.id,
		Position: e.Position(), Velocity: m.cart.Vel, Yaw: e.Rotation().Yaw, EntityMetadata: meta,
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
	lo, hi := vehicle.CartBox(e.Position())
	if len(m.awayIDs) != 0 {
		// A saved rider that does not show up soon after the cart loads lost its seat.
		if m.awayTicks--; m.awayTicks <= 0 {
			m.awayIDs = nil
		}
	}
	m.s.carryMobs(m, lo, hi, &m.awayIDs)
	m.dropGoneViewers(r)
	start := e.Position()
	m.start = start
	m.preTick(e)
	if !m.next.ok {
		m.think(e)
	}
	pos := m.next.pos
	m.next = thought{}
	m.moved = pos.Sub(start)
	rot := m.cart.Turn(start, pos, e.Rotation())
	if !moveVehicle(m, world.Movement{Pos: pos, Rot: rot, OnGround: m.cart.OnGround, Tick: e.Tick()}) {
		m.cart.Vel = mgl32.Vec3{}
		pos = start
	}
	m.pushes(r, e, pos)
	if h := m.s.circuits.CartOnRail; h != nil {
		h(r, world.BlockAt(pos))
	}
	m.railSensor(r, pos)
	lo, hi = vehicle.CartBox(pos)
	inWater := m.s.bodyInWater(r, lo, hi)
	m.water.look(m.s, e, inWater, lo.Add(hi).Mul(0.5), m.cart.Vel)
	m.s.vehicleHeard(r, m, &m.noise, vehicle.BottomOf(lo, hi), m.moved[1],
		vehicle.Footing{Ground: m.cart.OnGround, Rail: vehicle.OnRail(m.s.vehicles(), r, pos), Water: inWater, Vertical: true})
	if m.cart.OnGround {
		m.s.restOnOre(r, pos, lo[1])
	}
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
	if m.spec.hopper {
		m.tickHopper(r, pos)
	}
	if m.command != nil {
		m.tickCommand(r, pos)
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
	w := m.s.vehicles()
	if m.cart.Fall(w, r, start) {
		m.cart.Slow(m.slowDown(r))
	}
	st := m.cart.Start(w, r, start, m.riderInput())
	lo, hi := vehicle.CartBox(st.Pos)
	m.stacked, m.stackedAt = appendStacked(r, e, m.stacked, m.stackedAt, lo, hi)
	m.next = thought{pos: m.cart.Finish(w, r, st, m.stackedAt), ok: true}
}

// slowDown is what the cart keeps of its speed on a Rail: a rider barely slows it, slots
// slow it by how full they are.
func (m *Minecart) slowDown(r *world.Region) float32 {
	switch {
	case m.chest != nil:
		return vehicle.SlowFilled(m.chest.ComparatorSignal(r, cube.Pos{}))
	case m.command != nil:
		return vehicle.SlowFilled(0)
	case m.ridden():
		return vehicle.SlowRidden
	}
	return vehicle.SlowEmpty
}

// riderInput is what whoever is on the cart does to its move: a mob weighs it down as a player does, a
// player steers it too.
func (m *Minecart) riderInput() vehicle.Rider {
	in := vehicle.Rider{On: m.ridden()}
	if p := m.rider(); p != nil && p.entity != nil {
		in.Forward, in.Yaw = p.move.forward, p.entity.Rotation().Yaw
	}
	return in
}

func (m *Minecart) preTick(e *world.Entity) {
	if m.hull.Mend() {
		m.sendHurt(e)
	}
}

// solidBlock matches BDS as far as Helix has it.
func (s *Host) solidBlock(b uint32) bool {
	return s.attach != nil && s.attach.Solid(b)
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
	lo, hi := vehicle.CartBox(pos)
	centre := world.BlockAt(mgl32.Vec3{pos[0], (lo[1] + hi[1]) / 2, pos[2]})
	if !container.SlotsFull(m.s.reg, m.chest.items[:m.chest.halfSize()]) && m.chest.pullOrCollect(r, centre, &m.s.redstone.Get().Hopper) != container.HopperIdle {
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
	data[nbtkey.Motion] = []float32{m.cart.Vel[0], m.cart.Vel[1], m.cart.Vel[2]}
	data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	if m.chest != nil {
		items := []any{}
		for i, s := range m.chest.items {
			if !s.Empty() {
				items = append(items, s.NBT(i, true))
			}
		}
		data[nbtkey.Items] = items
	}
	if m.spec.tnt {
		data[fuseKey] = uint8(min(max(m.fuse, 0), math.MaxUint8)) //nolint:gosec // clamped
		data[fuseLitKey] = nbtnum.Bool(m.lit)
	}
	if m.command != nil {
		m.saveCommand(data)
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
		m.cart.Vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	var rot world.Rotation
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		rot = world.Rotation{Yaw: v[0], Pitch: v[1], HeadYaw: v[0]}
	}
	if m.chest != nil {
		for _, item := range item.Compounds(saved.Data[nbtkey.Items]) {
			slot, _ := item[nbtkey.Slot].(uint8)
			if int(slot) < m.chest.halfSize() {
				m.chest.items[slot] = s.loadedItem(item)
			}
		}
		delete(m.saved, nbtkey.Items)
	}
	if m.spec.tnt {
		fuse, _ := saved.Data[fuseKey].(uint8)
		lit, _ := saved.Data[fuseLitKey].(uint8)
		m.fuse, m.lit = int32(fuse), lit != 0
	}
	if m.command != nil {
		m.command = commandblock.LoadCart(saved.Data)
		m.showCommand()
	}
	m.entity = r.AddLoadedEntity(at, m.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, rot))
	return true
}

// pushes is what touches the cart: players walking into it push it (as BDS, from the
// player's side), and it pushes other carts it runs into along its rail.
func (m *Minecart) pushes(r *world.Region, e *world.Entity, pos mgl32.Vec3) {
	lo, hi := vehicle.CartBox(pos)
	along := m.s.vehicles().PushAlong(r, pos)
	m.near = r.AppendEntitiesIn(m.near[:0], pos[0]-cartScan, pos[2]-cartScan, pos[0]+cartScan, pos[2]+cartScan)
	for _, o := range m.near {
		if o == e {
			continue
		}
		switch owner := o.Owner().(type) {
		case *Player:
			if owner == m.rider() || owner.dead() || owner.spectating() {
				continue
			}
			pLo, pHi, _, ok := m.s.EntityBox(o)
			if !ok || !shape.Overlaps(lo.Sub(mgl32.Vec3{vehicle.CartPushReach, 0, vehicle.CartPushReach}), hi.Add(mgl32.Vec3{vehicle.CartPushReach, 0, vehicle.CartPushReach}), pLo, pHi) {
				continue
			}
			m.cart.PushedByWalker(pos, o.Position())
		case *Minecart:
			oLo, oHi := vehicle.CartBox(o.Position())
			if owner.gone || !shape.Overlaps(lo.Sub(along), hi.Add(along), oLo, oHi) {
				continue
			}
			owner.cart.PushedBy(&m.cart, o.Position(), o.Rotation().Yaw, pos)
		}
	}
}

// activator reports whether the activator rail the cart at pos is on has power, false for ok when it is
// on none: the rail in the block below counts before the cart's own.
func (m *Minecart) activator(r *world.Region, pos mgl32.Vec3) (on, ok bool) {
	at := world.BlockAt(pos)
	if m.s.vehicles().IsRail(r, at.Side(cube.FaceDown)) {
		at = at.Side(cube.FaceDown)
	}
	b, here := r.Block(at, 0)
	if !here || m.s.reg.Blocks.Name(b) != blockname.ActivatorRail {
		return false, false
	}
	return vehicle.RailOn(m.s.reg.Blocks.States(b)), true
}

// railSensor is RailActivatorSystem: every tick on an activator rail, with no edge. Power
// throws out a rider, stops a hopper and lights TNT; a rail with no power starts a hopper
// again. Other blocks do nothing: no vanilla cart sets check_block_types.
func (m *Minecart) railSensor(r *world.Region, pos mgl32.Vec3) {
	on, ok := m.activator(r, pos)
	if !ok {
		return
	}
	switch {
	case m.spec.rides:
		if on {
			letOffAll(m)
			m.activatorShake()
		}
	case m.spec.hopper:
		m.hopperOff = on
	case m.spec.tnt:
		if on {
			// A rail lights it without a sound, as measured on BDS 1.26.70.
			m.light(CartTNTFuse)
		}
	}
}
