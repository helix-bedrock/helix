package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/entityname"
)

// The evoker's summons: its fangs and vexes, matching BDS 1.26.60.

const (
	nameEvokerFang = "minecraft:evocation_fang"
	familyIllager  = "illager"

	fangWidth  = 1
	fangHeight = 0.8
	// fangLife is the lifetime of a fang made without one; it bites when fangBiteAt ticks
	// are left.
	fangLife   = 22
	fangBiteAt = 20
	fangDamage = 6
	// fangReach is how far past its box's sides a bite reaches.
	fangReach = 0.2
	// fangScan is how far past that the search for wider entities goes.
	fangScan = 2
)

// EvokerFang is an evoker's fang: it comes up, bites once what stands on it and goes.
// It lasts about a second and is saved with its chunk. Runs: owner of its entity.
type EvokerFang struct {
	s      *Host
	entity *world.Entity
	owner  behavior.ID
	life   int32
	saved  map[string]any
}

// Entity returns the fang's entity.
func (f *EvokerFang) Entity() *world.Entity { return f.entity }

// Owner is the entity that summoned the fang, behavior.NoID for none.
func (f *EvokerFang) Owner() behavior.ID { return f.owner }

// SpawnEvokerFang adds a fang at pos owned by owner (behavior.NoID for none), lasting life
// ticks (22 when 0 or less). Runs: anywhere.
func (s *Host) SpawnEvokerFang(d *world.Dimension, pos mgl32.Vec3, owner behavior.ID, life int32) *EvokerFang {
	if life <= 0 {
		life = fangLife
	}
	f := &EvokerFang{s: s, owner: owner, life: life}
	uid := s.newUniqueID()
	// Set before the entity goes live: its region may tick it before Add returns.
	f.entity = d.NewEntity(f.config(uid, pos))
	d.Add(f.entity)
	return f
}

func (f *EvokerFang) config(uid int64, pos mgl32.Vec3) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uid, RuntimeID: f.s.runtimeIDs.Add(1), Pos: pos,
		Owner: f, Spawn: f.spawnPackets, Move: f.movePacket, Input: f.tick, Save: f.saveEntity,
	}
}

// saveEntity saves it as BDS does, a plain actor: its owner and the life left.
func (f *EvokerFang) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	data := maps.Clone(f.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos := e.Position()
	data[nbtkey.Identifier] = nameEvokerFang
	data[nbtkey.UniqueID] = e.UniqueID()
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Rotation] = []float32{0, 0}
	data[nbtkey.Motion] = []float32{0, 0, 0}
	data[mobKeyOwner] = int64(f.owner)
	saveLimitedLife(data, f.life)
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// loadFang brings a saved fang back with the life it had left.
func (s *Host) loadFang(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	f := &EvokerFang{s: s, owner: behavior.NoID, life: loadLimitedLife(saved.Data), saved: saved.Data}
	if id, has := saved.Data[mobKeyOwner].(int64); has {
		f.owner = behavior.ID(id)
	}
	if f.life <= 0 {
		f.life = fangLife
	}
	f.entity = r.AddLoadedEntity(at, f.config(saved.ID, mgl32.Vec3{pos[0], pos[1], pos[2]}))
	return f.entity != nil
}

// CanSummon reports a type Summon makes: every mob, the evoker's fang, boats and minecarts
// Helix has, and the projectiles
// whose definition is summonable (an arrow, not a wither skull).
func (s *Host) CanSummon(typ string) bool {
	if s.isProjectile(typ) {
		t, ok := s.reg.EntityTypes.ByName(typ)
		return ok && t.Summonable
	}
	return typ == nameEvokerFang || isVehicle(typ) || s.CanSpawnMob(typ)
}

// Summon adds what /summon names at pos, with event run in place of minecraft:entity_spawned when
// it is not empty (a fang and a projectile have no events). A projectile starts at rest. A mob is /summon's: its MobSpawnEvent (SpawnCommand)
// fires on the region of its chunk once Summon has returned. False for a type it cannot make.
// Runs: anywhere.
func (s *Host) Summon(d *world.Dimension, typ string, pos mgl32.Vec3, yaw float32, event, name string) bool {
	if typ == nameEvokerFang {
		s.SpawnEvokerFang(d, pos, behavior.NoID, 0)
		return true
	}
	if spec, ok := s.projectileSpec(typ, ""); ok {
		if !s.CanSummon(typ) {
			return false
		}
		s.SpawnProjectile(d, spec, pos, mgl32.Vec3{}, 0, nil)
		return true
	}
	if conf, placed, ok := s.summonedVehicle(typ, pos, yaw, event, name); ok {
		e := d.NewEntity(conf)
		placed(e)
		d.Add(e)
		return true
	}
	o, ok := s.newMob(typ, pos, yaw, summonMethod(event), event)
	if !ok {
		return false
	}
	if name != "" {
		o.m.SetNameTag(name)
	}
	at := world.BlockAt(pos)
	d.RunAt(chunkPosOf(at[0], at[2]), func(r *world.Region) { o.spawn(r, SpawnCommand) })
	return true
}

func (f *EvokerFang) spawnPackets(e *world.Entity) []packet.Packet {
	m := actorDefaults()
	m[protocol.EntityDataKeyFlags] = int64(1 << protocol.EntityDataFlagHasCollision)
	m[protocol.EntityDataKeyWidth] = float32(fangWidth)
	m[protocol.EntityDataKeyHeight] = float32(fangHeight)
	m[protocol.EntityDataKeyOwner] = int64(f.owner)
	m[protocol.EntityDataKeyDataLifetimeTicks] = f.life
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: nameEvokerFang,
		Position: e.Position(), EntityMetadata: m,
	}}
}

func (f *EvokerFang) movePacket(e *world.Entity) packet.Packet {
	return &packet.MoveActorAbsolute{EntityRuntimeID: e.RuntimeID(), Position: e.Position()}
}

// tick bites at its time, then counts the lifetime down, sent each tick as BDS's actor data
// is: the client's rise and particles run from it.
func (f *EvokerFang) tick(e *world.Entity) {
	r := e.Region()
	if r == nil {
		return
	}
	if f.life == fangBiteAt {
		f.bite(r, e)
	}
	if f.life <= 1 {
		e.Remove()
		return
	}
	f.life--
	e.Send(actorData(e.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyDataLifetimeTicks: f.life}))
}

// bite hurts every living thing in reach but the owner and its allies, then shows it.
func (f *EvokerFang) bite(r *world.Region, e *world.Entity) {
	at := e.Position()
	lo := at.Sub(mgl32.Vec3{fangWidth/2.0 + fangReach, 0, fangWidth/2.0 + fangReach})
	hi := at.Add(mgl32.Vec3{fangWidth/2.0 + fangReach, fangHeight, fangWidth/2.0 + fangReach})
	owner, _ := f.s.entityByID(r, f.owner).(*Mob)
	for _, o := range r.AppendEntitiesIn(nil, lo[0]-fangScan, lo[2]-fangScan, hi[0]+fangScan, hi[2]+fangScan) {
		l, ok := o.Owner().(Living)
		if !ok || l.Dead() || behavior.ID(o.UniqueID()) == f.owner {
			continue
		}
		blo, bhi, _, ok := f.s.EntityBox(o)
		if !ok || bhi[0] <= lo[0] || blo[0] >= hi[0] || bhi[1] <= lo[1] || blo[1] >= hi[1] || bhi[2] <= lo[2] || blo[2] >= hi[2] {
			continue
		}
		f.hit(r, at, owner, l)
	}
	e.Send(actorEvent(e.RuntimeID(), packet.ActorEventStartAttacking))
	pos := world.BlockAt(at)
	if owner != nil {
		playSound(r, pos, soundEvent{name: packet.SoundEventThrow, pos: at.Add(mgl32.Vec3{0, fangHeight / 2.0, 0}), extra: -1}, nil)
	}
	playSound(r, pos, soundEvent{name: packet.SoundEventFang, pos: at, extra: -1}, nil)
}

// hit is the magic damage, dealt as its owner's while that is there, else as the fang's own.
func (f *EvokerFang) hit(r *world.Region, at mgl32.Vec3, owner *Mob, l Living) {
	if owner == nil {
		f.hitAlone(at, l)
		return
	}
	switch o := l.(type) {
	case *Player:
		owner.hitPlayerCause(r, o, fangDamage, DamageMagic, true)
	case *Mob:
		if o.stand == nil && !owner.alliedTo(r, o) {
			owner.hitMobCause(r, o, fangDamage, DamageMagic, true)
		}
	}
}

// hitAlone is the hit of a fang whose owner is gone: it pushes away from the fang, and as the
// fang is no mob the difficulty does not change it and nobody is blamed.
func (f *EvokerFang) hitAlone(at mgl32.Vec3, l Living) {
	s := f.s
	switch o := l.(type) {
	case *Player:
		src := DamageSource{Cause: DamageMagic, Name: actorLocName(nameEvokerFang)}
		if !s.game.sys.TakeHit(NewHit(o, fangDamage, src)) || o.dead() {
			return
		}
		away := o.feet().Sub(at)
		resist := max(1-o.attributes.get(attrKnockbackResistance), 0) * o.Tuning(TuneKnockbackTakenScale)
		vel := knockbackOf(o.move.velocity, away[0], away[2], o.Tuning(TuneKnockbackPush)*resist, o.Tuning(TuneKnockbackLift)*resist,
			o.Tuning(TuneKnockbackRetain), o.Tuning(TuneKnockbackLiftScale), o.Tuning(TuneKnockbackCap))
		o.move.velocity = vel
		o.send(&packet.SetActorMotion{EntityRuntimeID: o.runtimeID, Velocity: vel, Tick: o.entity.Tick()})
		o.flush()
	case *Mob:
		if o.stand != nil || o.hurtBy(fangDamage, behavior.NoID, DamageMagic) <= 0 || o.Dead() {
			return
		}
		away := o.entity.Position().Sub(at)
		resist := max(1-o.m.KnockbackResistance(), 0)
		v := knockbackOf(mglVec(o.m.Body().Vel), away[0], away[2], s.Tuning(TuneKnockbackPush)*resist, s.Tuning(TuneKnockbackLift)*resist,
			s.Tuning(TuneKnockbackRetain), s.Tuning(TuneKnockbackLiftScale), s.Tuning(TuneKnockbackCap))
		o.m.Knock(vec(v))
		o.entity.Send(&packet.SetActorMotion{EntityRuntimeID: o.entity.RuntimeID(), Velocity: v, Tick: o.entity.Tick()})
	}
}

// alliedTo is who an evoker counts as its own: illagers, and a vex whose owner it does.
// Other mobs have no allies.
func (m *Mob) alliedTo(r *world.Region, o *Mob) bool {
	if m.m.Type() != entityname.EvocationIllager || o == nil || o.gone {
		return false
	}
	if o == m {
		return true
	}
	if o.m.Type() == entityname.Vex {
		v, _ := m.s.entityByID(r, o.m.Owner()).(*Mob)
		return v != nil && v.m.Type() != entityname.Vex && m.alliedTo(r, v)
	}
	for _, f := range o.m.Families() {
		if f == familyIllager {
			return true
		}
	}
	return false
}

// Summon implements mob.SummonHooks: a fang or a mob, its owner the summoner, at BDS's spot;
// then the entity_place game event where the summoner stands.
func (m *Mob) Summon(o *mob.Mob, s behavior.Summon) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	place := gameEventIDs["entity_place"]
	if s.EntityType == nameEvokerFang {
		f := m.s.SpawnEvokerFang(r.Dimension(), mglVec(s.Pos), o.ID(), s.Lifespan)
		if !m.s.vibrationIgnored(r, place, nil, 0, false) {
			r.PostGameEvent(world.GameEvent{ID: place, Pos: mglVec(o.Pos()), Source: f})
		}
		return
	}
	init, ev, ok := mob.SpawnInit("summoned", s.Event)
	if !ok {
		return
	}
	c, ok := m.s.newMob(s.EntityType, mglVec(s.Pos), 0, init, ev)
	if !ok {
		return
	}
	c.m.SetOwner(o.ID())
	if !c.spawn(r, SpawnSummoned) {
		return
	}
	c.m.SetLifespan(s.Lifespan)
	m.s.postMobGameEvent(r, place, mglVec(o.Pos()), c)
}

var _ mob.SummonHooks = (*Mob)(nil)
