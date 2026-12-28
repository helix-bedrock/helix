package player

import (
	"maps"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// BDS 1.26.60's firework rockets (FireworksRocketActor, FireworksItem); their numbers are in
// actor/projectile (rocket.go).
const (
	// The synched data BDS gives a rocket: its item's tag, its direction and
	// the unique ID of what it is attached to, -1 for nothing.
	fireworkKeyItem      = protocol.EntityDataKeyDisplayFirework
	fireworkKeyDirection = protocol.EntityDataKeyDisplayOffset
	fireworkKeyAttached  = protocol.EntityDataKeyCustomDisplay
	fireworkNotAttached  = int64(-1)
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
	// shot is set for rockets from a crossbow. A shot rocket flies through entities, stops
	// against blocks and explodes only when its lifetime is up, as every other rocket; but
	// it ticks only where its chunk ticks.
	shot bool
	gone bool
	// saved is what it was read back from, kept so the keys Helix does not read are saved again.
	saved map[string]any
}

// Shot reports whether a crossbow shot it.
func (f *FireworkRocket) Shot() bool { return f.shot }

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
func (f *FireworkRocket) Explosions() int { return f.item.RocketExplosions() }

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

// LaunchFirework adds a firework rocket made from item at pos, flying along dir, or riding
// with attached when it is not nil, as BDS's rocket init starts one. Runs: as w's Add does.
func (s *Host) LaunchFirework(w world.Place, pos, dir mgl32.Vec3, item ItemStack, attached *Player) *FireworkRocket {
	f := &FireworkRocket{s: s, dir: dir, item: item, attached: attached, lifetime: item.RocketLifetime()}
	f.launch(w, pos)
	return f
}

// launch adds the rocket to w at pos, flying along its dir.
func (f *FireworkRocket) launch(w world.Place, pos mgl32.Vec3) {
	jitter := mgl32.Vec3{float32(rand.NormFloat64()), float32(rand.NormFloat64()), float32(rand.NormFloat64())} //nolint:gosec // a flight, not a secret
	f.vel = projectile.RocketLaunch(f.dir, jitter)
	// Set before the entity goes live: its region may tick it before Add returns.
	f.entity = w.NewEntity(f.config(f.s.newUniqueID(), pos))
	w.Add(f.entity)
}

// config is its entity's.
func (f *FireworkRocket) config(uniqueID int64, pos mgl32.Vec3) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uniqueID, RuntimeID: f.s.runtimeIDs.Add(1),
		Pos: pos, Rot: projectile.Facing(f.vel),
		Owner: f, Spawn: f.spawnPackets, Move: f.movePacket, Think: f.think, Input: f.tick, Save: f.saveEntity,
		// A global actor, as in BDS: it flies and explodes wherever it is. A shot one is not.
		TickAnywhere: !f.shot,
	}
}

// saveEntity saves it as BDS does: its age and lifetime besides what every actor saves. BDS
// saves no item, direction, rider or crossbow, so none comes back.
func (f *FireworkRocket) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if f.gone {
		return chunk.Entity{}, false
	}
	data := maps.Clone(f.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos, rot := e.Position(), e.Rotation()
	data[nbtkey.Identifier] = entityname.FireworksRocket
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{f.vel[0], f.vel[1], f.vel[2]}
	data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	data[actorKeyIsGlobal] = nbtnum.Bool(!f.shot)
	data[projectile.RocketKeyLife] = f.age
	data[projectile.RocketKeyLifetime] = f.lifetime
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// loadFirework brings back a saved rocket, straight up and with no item (see RocketAge); as
// measured on BDS 1.26.70 it flies on and explodes once its age passes its lifetime.
func (s *Host) loadFirework(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	f := &FireworkRocket{s: s, dir: mgl32.Vec3{0, projectile.RocketRise, 0}, saved: saved.Data}
	f.lifetime, _ = saved.Data[projectile.RocketKeyLifetime].(int32)
	life, _ := saved.Data[projectile.RocketKeyLife].(int32)
	f.age = projectile.RocketAge(life, f.lifetime)
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		f.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	f.entity = r.AddLoadedEntity(at, f.config(saved.ID, mgl32.Vec3{pos[0], pos[1], pos[2]}))
	return f.entity != nil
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
		protocol.EntityDataKeyWidth: float32(2 * projectile.RocketHalf), protocol.EntityDataKeyHeight: float32(2 * projectile.RocketHalf),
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
	if f.age > f.lifetime {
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
	f.vel = projectile.RocketStep(f.vel, f.dir)
	pos := e.Position()
	for _, axis := range [...]int{1, 0, 2} {
		d := f.s.shapes().SweepCube(r, pos, projectile.RocketHalf, axis, f.vel[axis])
		if d != f.vel[axis] {
			f.vel[axis] = 0
		}
		pos[axis] += d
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
// player or mob within 5 blocks whose head it sees that times sqrt((5 - distance) / 5); the
// distance is to its position: a player's eyes, a mob's feet.
// Spectators are left out. BDS's hurt does not push here.
func vanillaFirework(r *world.Region, f *FireworkRocket) {
	e := f.entity
	ev := FireworkEvent{Region: r, Rocket: f, Pos: e.Position(), Particles: true}
	ev.Damage = projectile.RocketDamage(f.Explosions())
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
	for _, o := range r.AppendEntitiesIn(nil, at[0]-projectile.RocketReach, at[2]-projectile.RocketReach, at[0]+projectile.RocketReach, at[2]+projectile.RocketReach) {
		// The sight ray ends at the target's head point: a pig's or a cow's is ahead of its body
		// along its head's yaw, so one that faces a wall has it inside the wall and is not hurt.
		var head mgl32.Vec3
		var mob *Mob
		switch t := o.Owner().(type) {
		case *Player:
			if t == f.attached || t.dead() || t.mode() == GameModeSpectator {
				continue
			}
			head = t.AttachPos(AttachHead)
		case *Mob:
			// BDS fetches the targets with type mask 256, every mob, not only players.
			if t.Dead() || t.m == nil {
				continue
			}
			mob, head = t, mglVec(t.m.AttachPos(int(AttachHead)))
		default:
			continue
		}
		dist := o.Position().Sub(at).Len()
		if dist > projectile.RocketReach || f.s.rayBlocked(r, at, head) {
			continue
		}
		damage := projectile.RocketFalloff(ev.Damage, dist)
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
	p.s.LaunchFirework(r, at, mgl32.Vec3{0, projectile.RocketRise, 0}, held, nil)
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
	one := item
	one.Count = 1
	f := &FireworkRocket{s: s, dir: dir, item: one, lifetime: one.RocketLifetime(), dispensed: true}
	f.launch(r, projectile.RocketDispensed(at, dir))
	playSound(r, pos, soundEvent{name: packet.SoundEventBlockClick, pos: at, extra: -1}, nil)
	return true
}
