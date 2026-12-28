package player

import (
	"maps"
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Experience orbs and levels as BDS 1.26.60 has them.
const (
	// xpOrbValueKey is the saved field holding an orb's value.
	xpOrbValueKey = "experience value"
	xpOrbLifetime = 6000
	// xpOrbMergeEvery is how often, in ticks from its first one on, an orb takes in others
	// in the block's space above and beside it.
	xpOrbMergeEvery = 10
	// xpOrbMergeKin says which orbs join: those whose unique IDs are a multiple of it
	// apart. The orbs of one drop have IDs in a row, so they stay the sizes they split into.
	xpOrbMergeKin = 13
	// xpOrbHalfWidth and xpOrbHeight are an orb's box in blocks: from its position half
	// the width to each side, and the height up.
	xpOrbHalfWidth = 0.125
	xpOrbHeight    = 0.25
	// xpOrbCrowded is how many orbs in that space make new experience go into
	// them instead of a new orb.
	xpOrbCrowded = 13
	// xpOrbSplitAbove is the amount past which experience makes xpOrbSplitParts
	// equal orbs and one of what is left, instead of the size table.
	xpOrbSplitAbove = 12000
	xpOrbSplitParts = 12
	xpOrbSplitBy    = 13
	// xpOrbSpreadSide is the most a new orb's x and z speed can be either way, and
	// xpOrbSpreadUp the most its upward speed can be, in blocks per tick.
	xpOrbSpreadSide = 0.2
	xpOrbSpreadUp   = 0.4
	// xpOrbSeek is the distance within which an orb finds a player to follow, and xpOrbSeek2
	// that squared.
	xpOrbSeek  = 8
	xpOrbSeek2 = xpOrbSeek * xpOrbSeek
	// An orb looks for a player when its clock, xpOrbClockStep a tick, is more than
	// xpOrbSeekGrace past its last look, and up to xpOrbSeekSpread more by its unique ID, so
	// that the orbs of one drop look at different times.
	xpOrbClockStep  = 2
	xpOrbSeekGrace  = 20
	xpOrbSeekSpread = 100
	// An orb's pull: the way to the middle of the player's box scaled by xpOrbSeekScale. Only
	// how far it is sideways counts: touching at xpOrbTouch, pulled at xpOrbPull times
	// (1-distance) squared.
	xpOrbSeekScale = 0.125
	xpOrbTouch     = 0.225
	xpOrbPull      = 0.1
	// xpOrbTakeOneIn is the chance per touching tick of a player taking the orb.
	xpOrbTakeOneIn = 6
	// xpOrbBounce turns the speed downward into upward on the ground.
	xpOrbBounce = -0.5
	// Lava throws an orb up and to a side.
	xpOrbLavaUp   = 0.2
	xpOrbLavaSide = 0.2
	// A level sound plays every levelSoundEvery levels, at most once in
	// levelSoundGap ticks, and is at its loudest from levelSoundLoudest.
	levelSoundEvery   = 5
	levelSoundGap     = 100
	levelSoundLoudest = 31
	levelSoundMax     = 12582911
	levelSoundScale   = 0.75 * 16777215 / 30
	attrLevel         = 15
	attrExperience    = 16
)

// xpOrbSizes are the values experience splits into, largest first: an amount above
// a size's limit makes an orb of that size.
var xpOrbSizes = [...]struct{ above, value int32 }{
	{2476, 2477}, {1236, 1237}, {616, 617}, {306, 307}, {148, 149}, {72, 73}, {36, 37}, {16, 17}, {6, 7}, {2, 3},
}

// xpOrbSize is the value of the next orb of an amount.
func xpOrbSize(amount int32) int32 {
	for _, s := range xpOrbSizes {
		if amount > s.above {
			return s.value
		}
	}
	return 1
}

// XPOrb is an experience orb. Runs: owner of its entity.
type XPOrb struct {
	s      *Host
	entity *world.Entity
	// body moves the orb with the item entities' collision and holds its speed.
	body ItemActor
	// value is the experience it gives, and age the ticks it has lived, or those of the
	// youngest orb it took in; it leaves at xpOrbLifetime.
	value, age int32
	// ticks counts the orb's own ticks since it spawned or loaded, which time its merging.
	// falling tells when it lands.
	falling gameevent.Falling
	ticks   int32
	// target is the player it follows, and lastSeek its clock (see seekDue) when it last looked
	// for one.
	target   *Player
	lastSeek int32
	taken    bool
	saved    map[string]any
	// next is the move its think step worked out.
	next thought
	// health is what explosions take from.
	health int32
	// stay keeps it from going straight back through the nether portal it came out of.
	stay portalStay
}

// Value returns the experience the orb gives.
func (o *XPOrb) Value() int32 { return o.value }

// SetValue changes the experience the orb gives.
func (o *XPOrb) SetValue(v int32) {
	o.value = v
	if o.entity != nil {
		o.entity.Send(actorData(o.entity.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyValue: v}))
	}
}

// Entity returns the orb's entity.
func (o *XPOrb) Entity() *world.Entity { return o.entity }

// SpawnExperience puts experience in the world at pos as BDS does: split into orbs by
// its size table, or added to the orbs already there if the space is crowded. Runs:
// on the region's tick.
func (s *Host) SpawnExperience(r *world.Region, pos mgl32.Vec3, amount int32) {
	if amount <= 0 {
		return
	}
	if amount > xpOrbSplitAbove {
		part := amount / xpOrbSplitBy
		for range xpOrbSplitParts {
			s.spawnOrbOrMerge(r, pos, part)
		}
		s.spawnOrbOrMerge(r, pos, amount-xpOrbSplitParts*part)
		return
	}
	for amount > 0 {
		v := xpOrbSize(amount)
		s.spawnOrbOrMerge(r, pos, v)
		amount -= v
	}
}

// spawnOrbOrMerge adds one orb, or shares its value out if the space is crowded.
func (s *Host) spawnOrbOrMerge(r *world.Region, pos mgl32.Vec3, value int32) {
	near := s.orbsNear(r, pos, nil)
	if n := int32(len(near)); n >= xpOrbCrowded { //nolint:gosec // a few orbs
		share, rest := value/n, value%n
		for _, o := range near {
			if room := math.MaxInt32 - o.value; room >= share+rest {
				o.SetValue(o.value + share + rest)
				rest = 0
			} else {
				o.SetValue(math.MaxInt32)
			}
		}
		return
	}
	o := &XPOrb{s: s, value: value, health: itemHealth}
	o.body.s = s
	// A new orb flies off as in BDS: each axis its own draw, up to xpOrbSpreadSide either
	// way across and xpOrbSpreadUp upward, facing a random way. Orbs loaded from a save
	// keep their saved motion instead.
	o.body.vel = mgl32.Vec3{
		(rand.Float32()*2 - 1) * xpOrbSpreadSide, //nolint:gosec // gameplay randomness
		rand.Float32() * xpOrbSpreadUp,           //nolint:gosec // gameplay randomness
		(rand.Float32()*2 - 1) * xpOrbSpreadSide, //nolint:gosec // gameplay randomness
	}
	rot := world.Rotation{Yaw: rand.Float32() * 360} //nolint:gosec // gameplay randomness
	rot.HeadYaw = rot.Yaw
	o.entity = r.NewEntity(o.config(s.newUniqueID(), s.runtimeIDs.Add(1), pos, rot))
	r.Add(o.entity)
}

// orbsNear returns the orbs whose boxes reach into the block-sized space from pos: all of
// them, or with an orb given only the others that may join it (xpOrbMergeKin).
func (s *Host) orbsNear(r *world.Region, pos mgl32.Vec3, joining *XPOrb) []*XPOrb {
	var out []*XPOrb
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, pos[0]-xpOrbHalfWidth, pos[2]-xpOrbHalfWidth, pos[0]+1+xpOrbHalfWidth, pos[2]+1+xpOrbHalfWidth)
	for _, e := range sc.list {
		o, ok := e.Owner().(*XPOrb)
		if !ok || o == joining || o.taken || joining != nil && (joining.entity.UniqueID()-e.UniqueID())%xpOrbMergeKin != 0 {
			continue
		}
		at := e.Position().Sub(pos)
		if at[0] > -xpOrbHalfWidth && at[0] < 1+xpOrbHalfWidth && at[1] > -xpOrbHeight && at[1] < 1 &&
			at[2] > -xpOrbHalfWidth && at[2] < 1+xpOrbHalfWidth {
			out = append(out, o)
		}
	}
	return out
}

func (o *XPOrb) config(uniqueID int64, runtimeID uint64, pos mgl32.Vec3, rot world.Rotation) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: runtimeID, Pos: pos, Rot: rot,
		Owner: o, Spawn: o.spawnPackets, Move: o.body.movePacket, Think: o.think, Input: o.tick, Save: o.saveEntity,
	}
}

// xpOrbBuoyancy is how an orb floats: on the waves of water, with no gravity there.
var xpOrbBuoyancy = func() string {
	c := state.DefaultBuoyant()
	c.ApplyGravity, c.LiquidBlocks = false, []string{blockname.FlowingWater, blockname.Water}
	return mob.BuoyancyData(c)
}()

// xpOrbFlags are its actor flags: it falls and hits blocks.
const xpOrbFlags = int64(1<<protocol.EntityDataFlagHasCollision | 1<<protocol.EntityDataFlagHasGravity)

// spawnPackets show the orb to a player, with how it floats on water, which its client moves it by.
func (o *XPOrb) spawnPackets(e *world.Entity) []packet.Packet {
	meta := actorDefaults()
	meta[protocol.EntityDataKeyFlags], meta[protocol.EntityDataKeyValue] = xpOrbFlags, o.value
	meta[protocol.EntityDataKeyWidth], meta[protocol.EntityDataKeyHeight] = float32(2*xpOrbHalfWidth), float32(xpOrbHeight)
	meta[protocol.EntityDataKeyIsBuoyant], meta[protocol.EntityDataKeyBuoyancyData] = byte(1), xpOrbBuoyancy
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: entityname.XpOrb,
		Position: e.Position(), Velocity: o.body.vel, EntityMetadata: meta,
	}}
}

func (o *XPOrb) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if o.taken {
		return chunk.Entity{}, false
	}
	data := maps.Clone(o.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos, rot := e.Position(), e.Rotation()
	vel := o.body.vel
	data[nbtkey.Identifier] = entityname.XpOrb
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{vel[0], vel[1], vel[2]}
	data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	data[nbtkey.Age] = int16(min(o.age, math.MaxInt16)) //nolint:gosec // clamped
	data[xpOrbValueKey] = o.value
	o.stay.save(data)
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// loadOrb brings a saved orb back.
func (s *Host) loadOrb(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	o := &XPOrb{s: s, saved: saved.Data, health: itemHealth}
	if h, isShort := saved.Data[nbtkey.Health].(int16); isShort {
		o.health = int32(h)
	}
	o.stay.load(saved.Data)
	o.body.s = s
	o.value, _ = saved.Data[xpOrbValueKey].(int32)
	age, _ := saved.Data[nbtkey.Age].(int16)
	o.age = int32(age)
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		o.body.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	o.entity = r.AddLoadedEntity(at, o.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, world.Rotation{}))
	return true
}

func (o *XPOrb) remove(e *world.Entity) {
	o.taken = true
	e.Remove()
}

// tick is BDS's orb tick: age, joining orbs, gravity, lava, moving, drag, and the
// nearest player's pull.
// think works out the orb's move from the blocks alone (see thought): gravity, lava's throw,
// the push out of blocks and the collision.
func (o *XPOrb) think(e *world.Entity) {
	r := e.Region()
	if r == nil || o.taken {
		return
	}
	vel := &o.body.vel
	vel[1] -= LooseGravity
	st := thought{ok: true}
	if m, _ := liquidAt(o.s.reg, r, world.BlockAt(e.Position())); m == registry.MaterialLava {
		vel[1] = xpOrbLavaUp
		vel[0] = (rand.Float32() - rand.Float32()) * xpOrbLavaSide //nolint:gosec // an orb's path, not a secret
		vel[2] = (rand.Float32() - rand.Float32()) * xpOrbLavaSide //nolint:gosec // an orb's path, not a secret
		st.lava = true
	}
	middle := orbMiddle(e.Position())
	o.body.thinking = true
	o.body.pushOut(r, e, e.Position(), middle)
	o.body.thinking = false
	*vel, st.stops = o.s.slowedMove(r, middle, xpOrbHalfWidth, *vel)
	st.pos, st.hitY = o.collide(r, e.Position())
	o.next = st
}

func (o *XPOrb) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || o.taken {
		return
	}
	if o.s.checkVoid(e); o.taken {
		return
	}
	o.age++
	if o.age >= xpOrbLifetime {
		o.s.entityRemoved(e, RemoveDespawned)
		o.remove(e)
		return
	}
	if o.ticks%xpOrbMergeEvery == 0 {
		o.merge(r, e.Position())
	}
	o.ticks++
	if !o.next.ok {
		o.think(e)
	}
	st := o.next
	o.next = thought{}
	o.body.flagsDirty = false
	vel := &o.body.vel
	if st.lava {
		playSound(r, world.BlockAt(e.Position()), soundEvent{name: packet.SoundEventFizz, pos: e.Position(), extra: 0}, nil)
	}
	pos, hitY := st.pos, st.hitY
	onGround := hitY && vel[1] < 0
	if hitY {
		vel[1] = 0
	}
	if o.falling.Landed(pos[1]-e.Position()[1], onGround) {
		o.s.postEntityGameEvent(r, gameevent.HitGround, pos, o)
	}
	if !e.Apply(world.Movement{Pos: pos, Rot: e.Rotation(), OnGround: onGround, Tick: e.Tick()}) {
		*vel = mgl32.Vec3{}
	}
	if o.orbPortal(r, e) {
		return
	}
	drag := float32(looseDrag)
	if onGround {
		drag = itemGroundDrag
		if b, ok := r.Block(world.BlockAt(pos).Side(cube.FaceDown), 0); ok && b != o.s.reg.Blocks.Air() {
			drag = o.s.reg.Blocks.Properties(b).Friction * looseDrag
		}
	}
	*vel = mgl32.Vec3{vel[0] * drag, vel[1] * looseDrag, vel[2] * drag}
	if onGround {
		vel[1] *= xpOrbBounce
	}
	if st.stops {
		*vel = mgl32.Vec3{}
	}
	o.follow(r, e)
}

// merge takes in the other orbs in the space that may join it, keeping the youngest age,
// as far as their values fit.
func (o *XPOrb) merge(r *world.Region, pos mgl32.Vec3) {
	for _, other := range o.s.orbsNear(r, pos, o) {
		if o.value < math.MaxInt32-other.value {
			o.value += other.value
			o.age = min(o.age, other.age)
			other.remove(other.entity)
			o.SetValue(o.value)
		}
	}
}

// seekDue reports whether it is time for the orb to look for a player, and what its clock says.
func (o *XPOrb) seekDue(uniqueID int64) (now int32, due bool) {
	now = xpOrbClockStep*o.ticks - 1
	spread := int32(uint64(uniqueID) % xpOrbSeekSpread) //nolint:gosec // below xpOrbSeekSpread; BDS takes the ID as unsigned
	return now, now-o.lastSeek > xpOrbSeekGrace+spread
}

// follow finds the player to go to and moves toward it, touching it when close.
func (o *XPOrb) follow(r *world.Region, e *world.Entity) {
	if o.target != nil && (o.target.entity == nil || o.target.entity.Region() != r) {
		o.target = nil
	}
	pos := e.Position()
	if now, due := o.seekDue(e.UniqueID()); due {
		if o.target == nil || o.target.entity.Position().Sub(pos).LenSqr() > xpOrbSeek2 {
			o.target = o.nearestPlayer(r, pos)
		}
		o.lastSeek = now
	}
	if o.target == nil {
		return
	}
	d := o.target.bodyCenter().Sub(pos).Mul(xpOrbSeekScale)
	dist := mgl32.Vec2{d[0], d[2]}.Len()
	if dist <= xpOrbTouch {
		o.step(r, e, d)
		if !o.target.dead() {
			o.touch(r, e, o.target)
		}
		return
	}
	if f := 1 - dist; f > 0 {
		o.body.vel = o.body.vel.Add(d.Mul(1 / dist).Mul(f * f * xpOrbPull))
	}
}

// orbMiddle is the middle of the box of an orb at pos, which is the middle of its bottom, unlike
// an item's.
func orbMiddle(pos mgl32.Vec3) mgl32.Vec3 { return pos.Add(mgl32.Vec3{0, xpOrbHeight / 2, 0}) }

// orbBox is the box of an orb at pos.
func orbBox(pos mgl32.Vec3) (lo, hi mgl32.Vec3) { return cubeBox(orbMiddle(pos), xpOrbHalfWidth) }

// collide is where the orb's speed takes it from pos, stopped by the blocks as an item is.
func (o *XPOrb) collide(r *world.Region, pos mgl32.Vec3) (out mgl32.Vec3, hitY bool) {
	middle, hitY := o.body.collide(r, orbMiddle(pos))
	return middle.Sub(mgl32.Vec3{0, xpOrbHeight / 2, 0}), hitY
}

// step moves the orb by d as far as the blocks let it, beside its own speed, which it keeps.
func (o *XPOrb) step(r *world.Region, e *world.Entity, d mgl32.Vec3) {
	vel := o.body.vel
	o.body.vel = d
	pos, _ := o.collide(r, e.Position())
	o.body.vel = vel
	e.Apply(world.Movement{Pos: pos, Rot: e.Rotation(), OnGround: e.OnGround(), Tick: e.Tick()})
}

// nearestPlayer returns the closest player within reach of the orb, nil if none. Spectators
// do not count.
func (o *XPOrb) nearestPlayer(r *world.Region, pos mgl32.Vec3) *Player {
	var best *Player
	bestD := float32(xpOrbSeek2)
	// The scan reuses a pooled buffer: many orbs may look at once.
	sc := o.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, pos[0]-xpOrbSeek, pos[2]-xpOrbSeek, pos[0]+xpOrbSeek, pos[2]+xpOrbSeek)
	for _, e := range sc.list {
		p, ok := e.Owner().(*Player)
		if !ok || p.spectating() {
			continue
		}
		if d := e.Position().Sub(pos).LenSqr(); d < bestD {
			best, bestD = p, d
		}
	}
	return best
}

// touch is BDS's player touch: one chance in xpOrbTakeOneIn each tick, then the
// player takes it. Worn or held items with Mending drink what they can first.
func (o *XPOrb) touch(r *world.Region, e *world.Entity, p *Player) {
	if rand.IntN(xpOrbTakeOneIn) != 0 { //nolint:gosec // an orb's timing, not a secret
		return
	}
	e.Send(&packet.TakeItemActor{ItemEntityRuntimeID: e.RuntimeID(), TakerEntityRuntimeID: p.runtimeID})
	levelEvent(r, world.BlockAt(e.Position()), e.Position(), packet.LevelEventSoundExperienceOrbPickup, 0)
	o.remove(e)
	if rest := p.mend(o.value); rest > 0 {
		p.AddExperience(rest)
	}
}

// ExperienceEvent is a player about to gain experience from any source. Change Amount
// to give more or less; cancel it to give none.
type ExperienceEvent struct {
	Cancellable
	Player *Player
	Amount int32
}

// OnExperience listens to players gaining experience.
func OnExperience(s *Setup, fn func(e *ExperienceEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.xpEv, fn, p, opts...)
}

// xpForLevel is the experience BDS asks for the next level.
func xpForLevel(level int32) int32 {
	switch level / 15 {
	case 0:
		return 2*level + 7
	case 1:
		return 5*level - 38
	}
	return 9*level - 158
}

// Level returns the player's level.
func (p *Player) Level() int32 { return int32(p.attributes.get(attrLevel)) }

// ExperienceProgress returns how far the player is to the next level, 0 to 1.
func (p *Player) ExperienceProgress() float32 { return p.attributes.get(attrExperience) }

// SetLevel sets the player's level and progress to the next, shown at once. Runs: the
// player's region.
func (p *Player) SetLevel(level int32, progress float32) {
	p.setAttributes(attrLevel, float32(max(level, 0)), attrExperience, max(min(progress, 1), 0))
}

// AddLevels gives the player levels, or takes them with n below 0, keeping its progress to the next one.
// One left with fewer than none starts at 0, and so does one given more than an int32 holds, as on BDS,
// where the next level sound then waits for no gap. Levels given sound like levels reached. Runs: the
// player's region.
func (p *Player) AddLevels(n int32) {
	level, progress := p.Level()+n, p.ExperienceProgress()
	if level < 0 {
		level, progress, p.lastLevelSound = 0, 0, 0
	}
	p.SetLevel(min(level, maxLevel), progress)
	if n > 0 {
		p.levelSound(p.Level())
	}
}

// AddExperience gives the player experience as BDS does, levelling up as far as it
// goes. Runs: the player's region.
func (p *Player) AddExperience(amount int32) {
	if g := p.s.game; g.xpEv.Has() {
		e := ExperienceEvent{Player: p, Amount: amount}
		g.xpEv.fire(&e)
		if e.Cancelled() {
			return
		}
		amount = e.Amount
	}
	if amount <= 0 {
		return
	}
	level, progress := gainExperience(p.Level(), p.ExperienceProgress(), amount, p.levelSound)
	p.SetLevel(level, progress)
}

// gainExperience is BDS's level sum: what is left over from a level counts at the
// next level's price. reached runs for each level reached.
func gainExperience(level int32, progress float32, amount int32, reached func(level int32)) (int32, float32) {
	next := xpForLevel(level)
	progress += float32(amount) / float32(next)
	for progress >= 1 {
		progress--
		level++
		reached(level)
		after := xpForLevel(level)
		progress = progress * float32(next) / float32(after)
		next = after
	}
	return level, progress
}

// levelSound plays BDS's sound of reaching a level, every few levels.
func (p *Player) levelSound(level int32) {
	r := p.entity.Region()
	tick := int64(p.entity.Tick()) //nolint:gosec // ticks fit
	if r == nil || level%levelSoundEvery != 0 || tick-levelSoundGap <= p.lastLevelSound {
		return
	}
	p.lastLevelSound = tick
	data := int32(levelSoundMax)
	if level < levelSoundLoudest {
		data = int32(float32(level) * levelSoundScale)
	}
	playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventLevelUp, pos: p.bodyCenter(), extra: data}, nil)
}
