package player

import (
	"maps"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/loose"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// BDS 1.26.60's primed TNT and its definition in the behaviour pack.
const (
	nameTNT = "minecraft:tnt"

	// TNTHalfSize is half of its 0.98 box, tntBlastOffset how far above its feet it
	// explodes.
	TNTHalfSize    = 0.49
	tntBlastOffset = 0.06125
	// A new one hops: up, and a little to a random side.
	tntHop    = 0.2
	tntSpread = 0.02

	// tntBlockCenter is the middle of a block across; tntDispenseUp is how far above the
	// block's floor a dispensed one's feet are.
	tntBlockCenter = 0.5
	tntDispenseUp  = 0.5

	tntFlags = 1<<protocol.EntityDataFlagHasGravity | 1<<protocol.EntityDataFlagHasCollision | 1<<protocol.EntityDataFlagIgnited
)

// PrimedTNT is lit TNT: BDS's PrimedTnt with its explode component. Its numbers are its
// own, so a plugin can make any: see [Host.SpawnTNT]. Runs: owner of its entity.
type PrimedTNT struct {
	s      *Host
	entity *world.Entity
	vel    mgl32.Vec3

	fuse     int32
	lit      bool
	onGround bool
	gone     bool
	// next is the move its think step worked out.
	next thought
	// start is where this tick's move began: it goes off there.
	start mgl32.Vec3
	// power is the explosion's radius; fire whether it sets fires.
	power float32
	fire  bool
	// owner is the player who lit it, if anyone.
	owner *Player
	// fromBlock, block and from are the TNT block it was lit from, if one; not saved.
	fromBlock bool
	block     uint32
	from      cube.Pos
	saved     map[string]any
	// stay keeps it from going straight back through the nether portal it came out of.
	stay portalStay
	// water is whether it is in water, for the splash it makes getting in.
	water waterEntry
	// mover is what its move through the blocks keeps from tick to tick.
	mover shape.Loose
}

// Entity returns the TNT's entity.
func (t *PrimedTNT) Entity() *world.Entity { return t.entity }

// depenetration returns its depenetration state (see depenKeeper).
func (t *PrimedTNT) depenetration() *physics.Depenetration { return t.mover.Depen() }

// Fuse returns the ticks left.
func (t *PrimedTNT) Fuse() int32 { return t.fuse }

// SetFuse sets the ticks left.
func (t *PrimedTNT) SetFuse(ticks int32) { t.fuse = ticks }

// SetPower sets the explosion's radius.
func (t *PrimedTNT) SetPower(radius float32) { t.power = radius }

// SetFire sets whether its explosion sets fires.
func (t *PrimedTNT) SetFire(fire bool) { t.fire = fire }

// SpawnTNT adds lit TNT to w with its feet at feet and BDS's hop. Runs: as w's Add does.
func (s *Host) SpawnTNT(w world.Place, feet mgl32.Vec3, fuse int32, owner *Player) *PrimedTNT {
	angle := w.Rand().Float64() * 2 * math.Pi
	t := &PrimedTNT{
		s: s, fuse: fuse, lit: true, power: s.redstone.Get().TNT.Power, owner: owner,
		vel: mgl32.Vec3{float32(-math.Sin(angle)) * tntSpread, tntHop, float32(-math.Cos(angle)) * tntSpread},
	}
	pos := mgl32.Vec3{feet[0], feet[1] + TNTHalfSize, feet[2]}
	// Set before the entity goes live: its region may tick it before Add returns.
	t.entity = w.NewEntity(t.config(s.newUniqueID(), s.runtimeIDs.Add(1), pos, world.Rotation{}))
	w.Add(t.entity)
	return t
}

func (t *PrimedTNT) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: t, Spawn: t.spawnPackets, Move: t.movePacket, Think: t.think, Input: t.tick, Fuse: t.burn, Primed: true, Save: t.saveEntity,
	}
}

// spawnPackets show it to a player. Not yet compared with what BDS sends.
func (t *PrimedTNT) spawnPackets(e *world.Entity) []packet.Packet {
	meta := protocol.EntityMetadata{
		protocol.EntityDataKeyFlags: int64(tntFlags), protocol.EntityDataKeyFuseTime: t.fuse,
		protocol.EntityDataKeyWidth: float32(2 * TNTHalfSize), protocol.EntityDataKeyHeight: float32(2 * TNTHalfSize),
		protocol.EntityDataKeyScale: float32(1),
	}
	if t.owner != nil && t.owner.entity != nil {
		meta[protocol.EntityDataKeyOwner] = t.owner.entity.UniqueID()
	}
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: nameTNT,
		Position: e.Position(), Velocity: t.vel, EntityMetadata: meta,
	}}
}

func (t *PrimedTNT) movePacket(e *world.Entity) packet.Packet {
	rot := e.Rotation()
	var flags byte
	if e.OnGround() {
		flags = packet.MoveFlagOnGround
	}
	return &packet.MoveActorAbsolute{
		EntityRuntimeID: e.RuntimeID(), Flags: flags, Position: e.Position(), Rotation: mgl32.Vec3{rot.Pitch, rot.Yaw, rot.HeadYaw},
	}
}

// tick moves it. Its fuse burns once everything has moved: see burn.
func (t *PrimedTNT) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || t.gone {
		return
	}
	if t.s.checkVoid(e); t.gone {
		return
	}
	t.start = e.Position()
	t.move(r, e)
	lo, hi := loose.Box(e.Position(), TNTHalfSize)
	t.water.look(t.s, e, t.s.bodyInWater(r, lo, hi), e.Position(), t.vel)
	t.s.vehiclePortal(r, e, lo, hi, &t.stay)
}

// burn takes a tick off its fuse, or sets it off with none left. As measured on BDS 1.26.70 this comes
// after every entity's move, so what the blast pushes moves by it the next tick.
func (t *PrimedTNT) burn(e *world.Entity) {
	r := e.Region()
	if r == nil || t.gone || !t.lit {
		return
	}
	if t.fuse > 0 {
		t.fuse--
		e.Send(actorData(e.RuntimeID(), fuseData(t.fuse)))
		return
	}
	t.gone = true
	if t.s.rules().TNTExplodes {
		t.s.Explode(r, t.explosion(e, t.start))
	}
	e.Remove()
}

// explosion is what it explodes as with its middle at at.
func (t *PrimedTNT) explosion(e *world.Entity, at mgl32.Vec3) *Explosion {
	x := NewExplosion(mgl32.Vec3{at[0], at[1] - TNTHalfSize + tntBlastOffset, at[2]}, t.power)
	x.Source, x.SourceAt, x.Attacker, x.Fire, x.Cause = e, &at, t.owner, t.fire, DamageEntityExplosion
	x.Kind, x.FromBlock, x.Block, x.BlockPos = ExplosionTNT, t.fromBlock, t.block, t.from
	if !t.s.rules().TNTExplosionDropDecay {
		x.DropRadius = 1
	}
	return x
}

// move applies gravity, moves through the blocks' collision boxes and slows down.
// think works out the fall through the blocks (see thought).
func (t *PrimedTNT) think(e *world.Entity) {
	r := e.Region()
	if r == nil || t.gone {
		return
	}
	t.vel[1] -= loose.Gravity
	var stops bool
	t.vel, stops = loose.Slowed(t.s.shapes(), r, e.Position(), TNTHalfSize, t.vel)
	pos, hitY := t.s.shapes().Steps(r, e.Position(), TNTHalfSize, &t.vel, &t.mover)
	t.next = thought{pos: pos, hitY: hitY, ok: true, stops: stops}
}

func (t *PrimedTNT) move(_ *world.Region, e *world.Entity) {
	if !t.next.ok {
		t.think(e)
	}
	pos, hitY, stops := t.next.pos, t.next.hitY, t.next.stops
	t.next = thought{}
	t.onGround = hitY && t.vel[1] < 0
	if hitY {
		t.vel[1] = 0
	}
	if !e.Apply(world.Movement{Pos: pos, Rot: e.Rotation(), OnGround: t.onGround, Tick: e.Tick()}) || stops {
		t.vel = mgl32.Vec3{}
		return
	}
	t.vel = t.vel.Mul(loose.Drag)
	if t.onGround {
		lo, _ := loose.Box(pos, TNTHalfSize)
		t.s.restOnOre(e.Region(), pos, lo[1])
		t.vel = loose.Rebound(t.vel)
	}
}

// BlastBox is its box.
func (t *PrimedTNT) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	if t.gone || t.entity == nil {
		return lo, hi, false
	}
	lo, hi = loose.Box(t.entity.Position(), TNTHalfSize)
	return lo, hi, true
}

// BlastHit does nothing: explosions do not hurt it.
func (t *PrimedTNT) BlastHit(float32, DamageSource) {}

// teleportStop takes its speed away, as a teleport does, and the move it thought out from where it was.
func (t *PrimedTNT) teleportStop() { t.vel, t.next = mgl32.Vec3{}, thought{} }

// BlastPush adds to its speed.
func (t *PrimedTNT) BlastPush(push mgl32.Vec3) {
	t.vel = t.vel.Add(push)
}

func (t *PrimedTNT) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if t.gone {
		return chunk.Entity{}, false
	}
	data := maps.Clone(t.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos, rot := e.Position(), e.Rotation()
	data[nbtkey.Identifier] = nameTNT
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{t.vel[0], t.vel[1], t.vel[2]}
	data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	data[fuseKey] = uint8(min(max(t.fuse, 0), math.MaxUint8)) //nolint:gosec // clamped
	var lit uint8
	if t.lit {
		lit = 1
	}
	data[fuseLitKey] = lit
	t.stay.save(data)
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// loadTNT brings back saved TNT with the fields BDS's explode component reads.
func (s *Host) loadTNT(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	t := &PrimedTNT{s: s, power: s.redstone.Get().TNT.Power, saved: saved.Data}
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		t.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	var rot world.Rotation
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		rot = world.Rotation{Yaw: v[0], Pitch: v[1], HeadYaw: v[0]}
	}
	fuse, _ := saved.Data[fuseKey].(uint8)
	lit, known := saved.Data[fuseLitKey].(uint8)
	t.fuse, t.lit = int32(fuse), lit != 0
	if !known {
		// Saved while it ran as a mob (from a spawner, or by an older Helix's /summon): its fuse starts again.
		t.fuse, t.lit = s.redstone.Get().TNT.Fuse, true
	}
	t.stay.load(saved.Data)
	t.mover.Loaded()
	t.entity = r.AddLoadedEntity(at, t.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, rot))
	return true
}

// tntBlock is what vanilla's TNT block does, set as its behaviour so a plugin can
// replace it.
type tntBlock struct{}

// Use lights it with flint and steel or a Fire Aspect item, which wears by one if it can wear.
// A fire charge lights it as an item used on it (useFireCharge).
func (tntBlock) Use(u *BlockUse) bool {
	p := u.Player
	r := p.entity.Region()
	if r == nil || !ignitesCampfire(p.inventory.Held()) {
		return false
	}
	if p.s.PrimeBlock(r, u.Pos, p) {
		p.hurtHeld(1)
	}
	return true
}

// lightsCart reports whether an item lights a TNT minecart; one with Fire Aspect does not.
func lightsCart(s ItemStack) bool {
	return s.Name == itemname.FireCharge || s.Name == itemname.FlintAndSteel
}

// TNTPrimeEvent is a TNT block about to be lit: by a player, redstone, fire or another
// explosion. Cancel it to keep it from lighting. A block lit by an explosion is already
// taken by it, so then nothing is left; otherwise the block stays. Runs: owner of the
// region.
type TNTPrimeEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	// Player lit it, if a player did. Explosion is the explosion that lit it, if one did.
	Player    *Player
	Explosion *Explosion
}

// OnTNTPrime listens to TNT blocks being lit.
func OnTNTPrime(s *Setup, fn func(e *TNTPrimeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.tntPrimeEv, fn, p, opts...)
}

// mayPrime runs TNTPrimeEvent, false if a listener stopped it.
func (s *Host) mayPrime(r *world.Region, pos cube.Pos, p *Player, x *Explosion) bool {
	if !s.game.tntPrimeEv.Has() {
		return true
	}
	e := TNTPrimeEvent{Region: r, Pos: pos, Player: p, Explosion: x}
	s.game.tntPrimeEv.fire(&e)
	return !e.Cancelled()
}

// Exploded lights it with a short fuse; the explosion that took it removes the block.
func (tntBlock) Exploded(s *Host, r *world.Region, pos cube.Pos, block uint32, e *Explosion) {
	if !s.rules().TNTExplodes || !s.mayPrime(r, pos, e.Attacker, e) {
		return
	}
	s.SpawnTNT(r, tntFeet(pos), s.blastFuse(r), e.Attacker).litFrom(pos, block)
}

// litFrom records the TNT block t was lit from.
func (t *PrimedTNT) litFrom(pos cube.Pos, block uint32) {
	t.fromBlock, t.from, t.block = true, pos, block
}

// tntFeet is where TNT lit in a block stands.
func tntFeet(pos cube.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(pos[0]) + tntBlockCenter, float32(pos[1]), float32(pos[2]) + tntBlockCenter}
}

// PrimeBlock removes the TNT block at pos and lights it, by owner if a player did it.
// False if the tntexplodes game rule is off. Runs: owner of the region.
func (s *Host) PrimeBlock(r *world.Region, pos cube.Pos, owner *Player) bool {
	if !s.rules().TNTExplodes || !s.mayPrime(r, pos, owner, nil) {
		return false
	}
	block, _ := r.Block(pos, 0)
	r.SetBlock(pos, 0, s.reg.Blocks.Air())
	r.UpdateNeighbours(pos)
	s.lightTNT(r, pos, block, owner)
	return true
}

// lightTNT is BDS's TNT block lighting: the entity, and the fuse sound at the bottom of
// the block.
func (s *Host) lightTNT(r *world.Region, pos cube.Pos, block uint32, owner *Player) {
	t := s.SpawnTNT(r, tntFeet(pos), s.redstone.Get().TNT.Fuse, owner)
	t.litFrom(pos, block)
	levelEvent(r, pos, tntFeet(pos), packet.LevelEventSoundFuse, 0)
}

// PowerTNT is redstone reaching a TNT block. Runs: owner of the region.
func (s *Host) PowerTNT(r *world.Region, pos cube.Pos) { s.PrimeBlock(r, pos, nil) }

// dispenseTNT is TNT in a dispenser: lit in front, unless the tntexplodes game rule is off. False
// then, and for any other item.
func (s *Host) dispenseTNT(d dispense) bool {
	if d.c.items[d.slot].Name != nameTNT || !s.rules().TNTExplodes {
		return false
	}
	feet := tntFeet(d.front)
	feet[1] += tntDispenseUp
	s.SpawnTNT(d.r, feet, s.redstone.Get().TNT.Fuse, nil)
	levelEvent(d.r, d.pos, d.at, packet.LevelEventSoundFuse, 0)
	d.sound(packet.SoundEventBlockClick, -1)
	d.takeOne()
	return true
}

// brokenTNT lights TNT carrying the explode bit as a player breaks it.
func (s *Host) brokenTNT(r *world.Region, pos cube.Pos, block uint32, p *Player) {
	blocks := s.reg.Blocks
	if blocks.Name(block) != nameTNT || !s.rules().TNTExplodes {
		return
	}
	if v, _ := blocks.States(block)[statename.ExplodeBit].(uint8); v != 0 && s.mayPrime(r, pos, p, nil) {
		s.lightTNT(r, pos, block, p)
	}
}

// fuseMaps holds the fuse actor data for each fuse a lit TNT counts down through, made once:
// every lit TNT sends its fuse each tick. The maps are shared by every packet that carries
// one, so nothing may write to them, as to any packet's data once sent.
var fuseMaps = func() (m [256]protocol.EntityMetadata) {
	for i := range m {
		m[i] = protocol.EntityMetadata{protocol.EntityDataKeyFuseTime: int32(i)}
	}
	return m
}()

// fuseData is the actor data of a fuse: a shared map for the usual fuses, a new one past them.
func fuseData(fuse int32) protocol.EntityMetadata {
	if fuse >= 0 && int(fuse) < len(fuseMaps) {
		return fuseMaps[fuse]
	}
	return protocol.EntityMetadata{protocol.EntityDataKeyFuseTime: fuse}
}
