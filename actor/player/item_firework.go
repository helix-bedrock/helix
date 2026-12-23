package player

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// BDS 1.26.60's firework rockets (FireworksRocketActor, FireworksItem).
const (

	// fireworkHalf is half of its 0.25 box.
	fireworkHalf = 0.125
	// Lifetime: fireworkLifeBase ticks, or fireworkLifePerFlight per Flight
	// level plus fireworkLifeBase with one, plus nextInt(6) + nextInt(7).
	fireworkLifeBase      = 10
	fireworkLifePerFlight = 10
	fireworkLifeRandA     = 6
	fireworkLifeRandB     = 7
	// It starts with a gaussian push of fireworkJitter and fireworkThrust along its
	// direction; flying free its speed grows by fireworkSpeedUp and
	// fireworkThrust along its direction each tick.
	fireworkJitter  = 0.001
	fireworkThrust  = 0.03
	fireworkSpeedUp = 1.05
	// Its explosion hurts fireworkDamageBase plus fireworkDamagePerStar per
	// explosion in it: in full the one it is attached to, and those within fireworkReach
	// it sees by sqrt((reach - distance) / reach) of that.
	fireworkDamageBase    = 5
	fireworkDamagePerStar = 2
	fireworkReach         = 5

	// The synched data BDS gives a rocket: its item's tag, its direction and
	// the unique ID of what it is attached to, -1 for nothing.
	fireworkKeyItem      = protocol.EntityDataKeyDisplayFirework
	fireworkKeyDirection = protocol.EntityDataKeyDisplayOffset
	fireworkKeyAttached  = protocol.EntityDataKeyCustomDisplay
	fireworkNotAttached  = int64(-1)

	// fireworkUseRise is the direction, straight up, of a rocket launched from a block
	fireworkUseRise = 1
)

// FireworkRocket is a firework rocket in flight: BDS's FireworksRocketActor. It flies up
// along its direction, or rides with the player it is attached to, and explodes when its
// lifetime is up. Runs: owner of its entity.
type FireworkRocket struct {
	s      *Host
	entity *world.Entity
	vel    mgl32.Vec3
	dir    mgl32.Vec3
	// next is the move its think step worked out.
	next thought

	// item is the rocket item it was made from; its tag holds the Fireworks compound the
	// clients draw the explosion from.
	item     ItemStack
	age      int32
	lifetime int32
	// attached is the player it rides with, if any.
	attached *Player
	// dispensed is set for rockets from a dispenser.
	dispensed bool
	// shot is set for rockets from a crossbow (BDS's init with its last argument set), which
	// explode when they hit a block or an entity (fireworksRocketServerProjectileHit);
	// struck is that its think step found such a hit.
	shot, struck bool
	// shooter is who shot it from a crossbow, whom it flies through.
	shooter *Player
	gone    bool
}

// Shot reports whether a crossbow shot it.
func (f *FireworkRocket) Shot() bool { return f.shot }

// shotHits is whether a shot rocket at pos touches a living entity other than its shooter.
// It only reads the region, so it may run in the think step.
func (f *FireworkRocket) shotHits(r *world.Region, pos mgl32.Vec3) bool {
	lo := pos.Sub(mgl32.Vec3{fireworkHalf, 0, fireworkHalf})
	hi := pos.Add(mgl32.Vec3{fireworkHalf, 2 * fireworkHalf, fireworkHalf})
	sc := f.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, lo[0]-2, lo[2]-2, hi[0]+2, hi[2]+2)
	for _, o := range sc.list {
		l, ok := o.Owner().(Living)
		if !ok || o == f.entity {
			continue
		}
		if p, isPlayer := l.(*Player); isPlayer && (p == f.shooter || p.dead() || p.mode() == GameModeSpectator) {
			continue
		}
		bl, bh, has := l.BlastBox()
		if has && lo[0] < bh[0] && hi[0] > bl[0] && lo[1] < bh[1] && hi[1] > bl[1] && lo[2] < bh[2] && hi[2] > bl[2] {
			return true
		}
	}
	return false
}

// Entity returns the rocket's entity.
func (f *FireworkRocket) Entity() *world.Entity { return f.entity }

// Item returns the rocket item it was made from.
func (f *FireworkRocket) Item() ItemStack { return f.item }

// Attached returns the player the rocket rides with, nil if it flies free.
func (f *FireworkRocket) Attached() *Player { return f.attached }

// Direction returns the way it flies when free.
func (f *FireworkRocket) Direction() mgl32.Vec3 { return f.dir }

// Lifetime returns the tick of its age it explodes after.
func (f *FireworkRocket) Lifetime() int32 { return f.lifetime }

// SetLifetime sets the tick of its age it explodes after.
func (f *FireworkRocket) SetLifetime(ticks int32) { f.lifetime = ticks }

// Dispensed reports whether a dispenser shot it.
func (f *FireworkRocket) Dispensed() bool { return f.dispensed }

// Age returns how many ticks it has flown.
func (f *FireworkRocket) Age() int32 { return f.age }

// Explosions returns how many explosions (stars) its item holds.
func (f *FireworkRocket) Explosions() int { return fireworkExplosions(f.item) }

// FireworkFunc is a firework rocket exploding in r: what its clients are shown and whom it
// hurts.
type FireworkFunc func(r *world.Region, f *FireworkRocket)

// FireworkEvent is a firework rocket exploding. Particles is whether those who see it are
// shown the explosion; Damage is the damage before distance, 0 for a rocket without stars.
// Cancel it for neither. Runs: owner of the region.
type FireworkEvent struct {
	Cancellable
	Region *world.Region
	Rocket *FireworkRocket
	// Pos is where the rocket explodes.
	Pos       mgl32.Vec3
	Particles bool
	Damage    float32
}

// OnFirework listens to firework rockets exploding.
func OnFirework(s *Setup, fn func(e *FireworkEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.fireworkEv, fn, p, opts...)
}

// fireworksTag is the Fireworks compound of an item's tag.
func fireworksTag(item ItemStack) map[string]any {
	m, _ := item.Tag[RocketTag].(map[string]any)
	return m
}

// fireworkExplosions counts the explosions in the item's Fireworks compound.
func fireworkExplosions(item ItemStack) int {
	switch l := fireworksTag(item)[RocketExplosionsTag].(type) {
	case []any:
		return len(l)
	case []map[string]any:
		return len(l)
	}
	return 0
}

// fireworkLifetime is BDS's lifetime for an item.
func fireworkLifetime(item ItemStack) int32 {
	life := int32(fireworkLifeBase)
	if v, ok := fireworksTag(item)[rocketFlightTag]; ok {
		life = fireworkLifePerFlight*nbtnum.Int(v) + fireworkLifeBase
	}
	return life + rand.Int32N(fireworkLifeRandA) + rand.Int32N(fireworkLifeRandB) //nolint:gosec // a flight, not a secret
}

// LaunchFirework adds a firework rocket made from item at pos, flying along dir, or riding
// with attached when it is not nil, as BDS's rocket init starts one. Runs: as w's Add does.
func (s *Host) LaunchFirework(w world.Place, pos, dir mgl32.Vec3, item ItemStack, attached *Player) *FireworkRocket {
	f := &FireworkRocket{s: s, dir: dir, item: item, attached: attached, lifetime: fireworkLifetime(item)}
	f.launch(w, pos)
	return f
}

// launch adds the rocket to w at pos, flying along its dir.
func (f *FireworkRocket) launch(w world.Place, pos mgl32.Vec3) {
	jitter := mgl32.Vec3{float32(rand.NormFloat64()), float32(rand.NormFloat64()), float32(rand.NormFloat64())} //nolint:gosec // a flight, not a secret
	f.vel = jitter.Mul(fireworkJitter).Add(f.dir.Mul(fireworkThrust))
	// Set before the entity goes live: its region may tick it before Add returns.
	f.entity = w.NewEntity(world.EntityConfig{
		UniqueID: f.s.newUniqueID(), RuntimeID: f.s.runtimeIDs.Add(1),
		Pos: pos, Rot: projectile.Facing(f.vel),
		Owner: f, Spawn: f.spawnPackets, Move: f.movePacket, Think: f.think, Input: f.tick,
		// A global actor, as in BDS: it flies and explodes wherever it is.
		TickAnywhere: true,
	})
	w.Add(f.entity)
}

// metadata is its synched data.
func (f *FireworkRocket) metadata() protocol.EntityMetadata {
	tag := f.item.Tag
	if tag == nil {
		tag = map[string]any{}
	}
	attached := fireworkNotAttached
	if f.attached != nil && f.attached.entity != nil {
		attached = f.attached.entity.UniqueID()
	}
	return protocol.EntityMetadata{
		fireworkKeyItem: tag, fireworkKeyDirection: f.dir, fireworkKeyAttached: attached,
		protocol.EntityDataKeyWidth: float32(2 * fireworkHalf), protocol.EntityDataKeyHeight: float32(2 * fireworkHalf),
		protocol.EntityDataKeyScale: float32(1),
	}
}

// spawnPackets show it to a player. Not yet compared byte for byte with what BDS sends.
func (f *FireworkRocket) spawnPackets(e *world.Entity) []packet.Packet {
	rot := e.Rotation()
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: entityname.FireworksRocket,
		Position: e.Position(), Velocity: f.vel, Pitch: rot.Pitch, Yaw: rot.Yaw, HeadYaw: rot.HeadYaw,
		EntityMetadata: f.metadata(),
	}}
}

func (f *FireworkRocket) movePacket(e *world.Entity) packet.Packet {
	rot := e.Rotation()
	return &packet.MoveActorAbsolute{EntityRuntimeID: e.RuntimeID(), Position: e.Position(), Rotation: mgl32.Vec3{rot.Pitch, rot.Yaw, rot.HeadYaw}}
}

// tick is BDS's rocket tick: the launch sound on its first tick, its age, and
// the explosion once its age passes its lifetime; then its movement, a system
// of its own in BDS whose place in the tick was not worked out.
func (f *FireworkRocket) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || f.gone {
		return
	}
	if f.s.checkVoid(e); f.gone {
		return
	}
	if f.age == 0 {
		playSound(r, world.BlockAt(e.Position()), soundEvent{name: packet.SoundEventLaunch, pos: e.Position(), extra: -1}, nil)
	}
	f.age++
	if f.age > f.lifetime || f.struck {
		f.gone = true
		f.s.game.sys.Firework(r, f)
		e.Remove()
		return
	}
	f.move(r, e)
}

// move is BDS's rocket movement: attached, it is where the player is; free,
// its speed grows by 1.05 and 0.03 along its direction, and it moves through the blocks'
// collision boxes, turned along its flight.
// think works out a free rocket's flight through the blocks (see thought); one on a gliding
// player follows the player in Input.
func (f *FireworkRocket) think(e *world.Entity) {
	r := e.Region()
	if r == nil || f.gone || f.attached != nil {
		return
	}
	f.vel = f.vel.Mul(fireworkSpeedUp).Add(f.dir.Mul(fireworkThrust))
	pos := e.Position()
	for _, axis := range [...]int{1, 0, 2} {
		d := f.s.shapes().SweepCube(r, pos, fireworkHalf, axis, f.vel[axis])
		if d != f.vel[axis] {
			f.vel[axis] = 0
			f.struck = f.shot
		}
		pos[axis] += d
	}
	if f.shot && !f.struck {
		f.struck = f.shotHits(r, pos)
	}
	f.next = thought{pos: pos, ok: true}
}

func (f *FireworkRocket) move(r *world.Region, e *world.Entity) {
	if f.attached != nil {
		pe := f.attached.entity
		if pe == nil || pe.Region() != r || f.attached.dead() {
			return
		}
		f.vel = f.attached.move.velocity
		e.Apply(world.Movement{Pos: pe.Position(), Rot: projectile.Facing(f.vel), Tick: e.Tick()})
		return
	}
	if !f.next.ok {
		f.think(e)
	}
	pos := f.next.pos
	f.next = thought{}
	if !e.Apply(world.Movement{Pos: pos, Rot: projectile.Facing(f.vel), Tick: e.Tick()}) {
		f.vel = mgl32.Vec3{}
	}
}

// vanillaFirework is BDS's rocket explosion: its item's tag is sent again and
// the explosion event (ActorEvent 25), from which every client draws the explosion's
// particles and plays its sounds, the rocket attached to a gliding player too. With stars
// it hurts with cause 23: the attached player the full 5 + 2 per star, and every other
// player within 5 blocks whose head it sees that times sqrt((5 - distance) / 5).
// Spectators are left out. BDS's hurt does not push here.
func vanillaFirework(r *world.Region, f *FireworkRocket) {
	e := f.entity
	ev := FireworkEvent{Region: r, Rocket: f, Pos: e.Position(), Particles: true}
	if n := f.Explosions(); n > 0 {
		ev.Damage = fireworkDamageBase + fireworkDamagePerStar*float32(n)
	}
	if g := f.s.game; g.fireworkEv.Has() {
		g.fireworkEv.fire(&ev)
		if ev.Cancelled() {
			return
		}
	}
	if ev.Particles {
		e.Send(actorData(e.RuntimeID(), protocol.EntityMetadata{fireworkKeyItem: f.metadata()[fireworkKeyItem]}))
		e.Send(actorEvent(e.RuntimeID(), packet.ActorEventFireworksExplode))
	}
	if f.dispensed && shootingStar(f.item) {
		f.s.awardNear(r, e.Position(), shootingStarReach, protocol.AchievementShootingStar)
	}
	if ev.Damage <= 0 {
		return
	}
	src := DamageSource{Cause: DamageFireworks}
	hurt := f.s.game.sys.Hurt
	if a := f.attached; a != nil && a.entity != nil && !a.dead() {
		hurt(a, ev.Damage, src)
	}
	at := e.Position()
	for _, o := range r.AppendEntitiesIn(nil, at[0]-fireworkReach, at[2]-fireworkReach, at[0]+fireworkReach, at[2]+fireworkReach) {
		head := o.Position()
		var mob *Mob
		switch t := o.Owner().(type) {
		case *Player:
			if t == f.attached || t.dead() || t.mode() == GameModeSpectator {
				continue
			}
		case *Mob:
			// BDS fetches the targets with type mask 256, every mob, not only players.
			if t.Dead() {
				continue
			}
			lo, hi, ok := t.BlastBox()
			if !ok {
				continue
			}
			mob, head = t, mgl32.Vec3{(lo[0] + hi[0]) / 2, hi[1], (lo[2] + hi[2]) / 2}
		default:
			continue
		}
		dist := head.Sub(at).Len()
		if dist > fireworkReach || f.s.rayBlocked(r, at, head) {
			continue
		}
		damage := ev.Damage * float32(math.Sqrt(float64((fireworkReach-dist)/fireworkReach)))
		if mob != nil {
			mob.TakeDamage(damage, src)
			continue
		}
		if p, ok := o.Owner().(*Player); ok {
			hurt(p, damage, src)
		}
	}
}

// OutOfWorld removes the rocket unexploded.
func (f *FireworkRocket) OutOfWorld(_ *Host, e *world.Entity) {
	f.gone = true
	e.Remove()
}

// useFirework matches BDS: only while gliding, a rocket
// attached to the player, one item used up outside creative, and the glide boost for the
// rocket's lifetime sent to the player (MovementEffect), which its client flies by.
func (p *Player) useFirework(held ItemStack) bool {
	if !p.Gliding() || p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	f := p.s.LaunchFirework(r, p.entity.Position(), mgl32.Vec3{}, held, p)
	p.useUpHeld()
	p.send(&packet.MovementEffect{EntityRuntimeID: p.runtimeID, Type: packet.MovementEffectTypeGlideBoost, Duration: f.lifetime, Tick: p.entity.Tick()})
	p.flush()
	return true
}

// useFireworkOn matches BDS: not while gliding; a rocket
// flying up from where the block was clicked, one item used up outside creative.
func (p *Player) useFireworkOn(r *world.Region, clicked cube.Pos, click mgl32.Vec3, held ItemStack) {
	if p.Gliding() {
		return
	}
	at := blockVec(clicked).Add(click)
	p.s.LaunchFirework(r, at, mgl32.Vec3{0, fireworkUseRise, 0}, held, nil)
	p.useUpHeld()
	p.flush()
}

// useUpHeld takes one of the held item outside creative.
func (p *Player) useUpHeld() {
	if p.creative() {
		return
	}
	inv := &p.inventory
	s := &inv.main[inv.held]
	s.Count--
	if s.Count == 0 {
		*s = ItemStack{}
	}
	p.sendHeld()
}

// dispenseFirework matches BDS: a rocket flying out of
// the face, just outside it, with the dispenser's click. False if the item is not a rocket.
func (s *Host) dispenseFirework(r *world.Region, pos cube.Pos, face cube.Face, at mgl32.Vec3, item ItemStack) bool {
	if item.Name != itemname.FireworkRocket {
		return false
	}
	dir := faceVec(face)
	var start mgl32.Vec3
	for n := range 3 {
		start[n] = float32(math.Floor(float64(at[n]-dir[n]))) + 0.5 + dir[n]*0.5 + dir[n]*fireworkHalf
	}
	if face == cube.FaceDown || face == cube.FaceUp {
		start[1] -= fireworkHalf
	}
	one := item
	one.Count = 1
	f := &FireworkRocket{s: s, dir: dir, item: one, lifetime: fireworkLifetime(one), dispensed: true}
	f.launch(r, start)
	playSound(r, pos, soundEvent{name: packet.SoundEventBlockClick, pos: at, extra: -1}, nil)
	return true
}
