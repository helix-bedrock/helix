package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// Leads on boats, matching BDS: boat.json and chest_boat.json give the boat
// minecraft:leashable (a player ties it with a lead and leads it) and minecraft:leashable_to
// (a player leading mobs ties them to the boat). A player's use on a boat tries the
// leashable_to part, then the leashable part, then getting in, as BDS's player interaction
// order puts leashable_to first and leashable before rideable. Riders do not stop either.

// The boat's leashable presets (boat.json): a happy ghast holder uses the first, every other
// holder the second; max_distance is the preset default in both.
const (
	// boatLeashSoft is the soft distance in blocks for a holder that is not a happy ghast:
	// nearer than it the lead does nothing.
	boatLeashSoft = 2
	// boatLeashHard is the hard distance in blocks, past which the lead pulls the boat, for a
	// holder that is not a happy ghast.
	boatLeashHard = 4
	// boatLeashGhastSoft and boatLeashGhastHard are the preset defaults (soft 4, hard 6) the
	// happy ghast preset keeps.
	boatLeashGhastSoft = 4
	boatLeashGhastHard = 6
	// boatLeashMax is where the lead breaks and drops, in blocks: the preset default.
	boatLeashMax = 10
	// boatLeashChunkMargin is how far around the boat, in blocks, the chunks must be loaded
	// and ticking before a missing holder breaks the lead.
	boatLeashChunkMargin = 16
	// boatLeashFollow is the share of the gap between the holder's velocity and the boat's
	// the dampened spring closes each tick.
	boatLeashFollow = 0.11
	// boatLeashTowards scales the spring's force when the boat already moves towards the
	// holder.
	boatLeashTowards = 0.3
	// boatLeashFlat and boatLeashUp scale the spring's force across and up.
	boatLeashFlat, boatLeashUp = 0.8, 0.2
	// boatLeashDropUp is how far above the boat a dropped lead appears, in blocks.
	boatLeashDropUp = 0.2
)

// setLeashHolder ties the boat's lead to an entity (behavior.NoID unties it), with the
// leashed flag and the holder actor data the client draws the lead with.
func (b *Boat) setLeashHolder(id behavior.ID) {
	b.leashHolder = id
	if b.entity == nil {
		return
	}
	b.entity.Send(actorData(b.entity.RuntimeID(), protocol.EntityMetadata{
		protocol.EntityDataKeyFlags:       b.flags(),
		protocol.EntityDataKeyLeashHolder: int64(id),
	}))
}

// flags is the boat's actor flags.
func (b *Boat) flags() int64 {
	f := int64(1<<protocol.EntityDataFlagHasGravity | 1<<protocol.EntityDataFlagHasCollision | 1<<protocol.EntityDataFlagStackable)
	if b.leashHolder != behavior.NoID {
		f |= 1 << protocol.EntityDataFlagLeashed
	}
	return f
}

// leadSound plays one of the lead's sounds at pos.
func (b *Boat) leadSound(name string, pos mgl32.Vec3) {
	b.entity.Send(soundEvent{name: name, pos: pos, extra: -1, entity: b.id(), actor: b.entity.UniqueID()}.packet())
}

// leashBoat is the leashable part of a player's use on a boat: a lead ties an untied boat (or
// takes it from a holder that is not a player or a knot) to the player and is used up outside
// creative; the player holding the boat's lead takes it off, and the lead drops.
func (p *Player) leashBoat(r *world.Region, b *Boat) bool {
	me := behavior.ID(p.entity.UniqueID())
	h := b.leashHolder
	if h != behavior.NoID && h == me {
		b.unleash(r, true)
		b.leadSound(packet.SoundEventLeadUnleash, b.entity.Position())
		p.flush()
		return true
	}
	if p.inventory.Held().Name != itemname.Lead || (h != behavior.NoID && !b.leashStealable(r, h)) {
		return false
	}
	if h != behavior.NoID {
		// Taken from its holder: the old lead drops at the boat.
		b.unleash(r, true)
	}
	p.useUpHeld()
	b.setLeashHolder(me)
	b.leadSound(packet.SoundEventLeadLeash, p.entity.Position())
	p.flush()
	return true
}

// leashStealable reports whether a player may take the boat's lead from holder: leashable's
// can_be_stolen, never from a player or a leash knot.
func (b *Boat) leashStealable(r *world.Region, holder behavior.ID) bool {
	a := b.s.Actor(r, holder)
	return a != nil && !a.IsPlayer() && a.Type() != leashKnotID
}

// leashToBoat is the leashable_to part of a player's use on a boat: every mob the player leads
// that can reach the boat is tied to it. False when it did nothing.
func (p *Player) leashToBoat(r *world.Region, b *Boat) bool {
	led := p.s.leashedTo(r, behavior.ID(p.entity.UniqueID()))
	if len(led) == 0 {
		return false
	}
	holder := boatActor{b}
	hc := boxCentre(holder.Box())
	moved := false
	for _, m := range led {
		if !m.m.Leashable() {
			continue
		}
		reach := m.m.LeashMaxDistance(holder)
		mc := boxCentre(actorOf(m.entity).Box())
		dx, dy, dz := hc.X-mc.X, hc.Y-mc.Y, hc.Z-mc.Z
		if dx*dx+dy*dy+dz*dz > reach*reach {
			continue
		}
		m.m.SetLeashHolder(holder.ID())
		moved = true
	}
	if moved {
		b.entity.Send(soundEvent{name: mob.SoundName(soundLeash), pos: mglVec(hc), extra: -1, entity: b.id(), actor: b.entity.UniqueID()}.packet())
	}
	return moved
}

// unleash unties the boat; drop drops the lead at the boat.
func (b *Boat) unleash(r *world.Region, drop bool) {
	if b.leashHolder == behavior.NoID {
		return
	}
	holder := b.leashHolder
	b.setLeashHolder(behavior.NoID)
	if r == nil {
		return
	}
	if drop {
		b.s.spawnMobDrop(r, ItemStack{Name: itemname.Lead, Count: 1}, b.entity.Position().Add(mgl32.Vec3{0, boatLeashDropUp, 0}))
	}
	if k := b.s.knotByID(r, holder); k != nil {
		k.removeIfEmpty(r)
	}
}

// leashTick keeps a led boat near its holder, as leashable's tick matches BDS: the lead
// breaks (and drops) past the max distance or when the holder is dead or a spectator, and past
// the soft distance its dampened spring pulls the boat. With the holder not found, the lead
// breaks once every chunk around the boat is loaded and ticking. A boat someone steers is not
// pulled on the server: its driver's client moves it. Distances are box centre to box centre.
//
// Not matched yet: the happy ghast preset's quad_dampened spring (four anchors, which also
// turn the boat) is run as the one-anchor dampened spring.
func (b *Boat) leashTick(r *world.Region, e *world.Entity) {
	id := b.leashHolder
	if id == behavior.NoID {
		return
	}
	h, hv := b.s.leashHolderOf(r, id)
	if h == nil {
		pos := e.Position()
		g := float32(boatLeashChunkMargin)
		if boxTicking(r, pos.Sub(mgl32.Vec3{g, g, g}), pos.Add(mgl32.Vec3{g, g, g})) {
			b.unleash(r, true)
		}
		return
	}
	if !h.Alive() || b.s.spectator(h) {
		b.breakLead(r)
		return
	}
	soft, hard := float32(boatLeashSoft), float32(boatLeashHard)
	if h.Type() == entityname.HappyGhast {
		soft, hard = boatLeashGhastSoft, boatLeashGhastHard
	}
	hb := h.Box()
	lo, hi := vehicle.BoatBox(e.Position())
	hc, bc := mglVec(boxCentre(hb)), lo.Add(hi).Mul(0.5)
	d := hc.Sub(bc)
	dist := d.Len()
	if dist > boatLeashMax {
		b.breakLead(r)
		return
	}
	if b.Driver() != nil || dist <= soft {
		return
	}
	// The spring starts once the bodies' edges are past the hard distance.
	radii := (hi[0]-lo[0])/2 + (hb.Max.X-hb.Min.X)/2
	if dist <= hard-radii {
		return
	}
	var force mgl32.Vec3
	if dist >= hard && dist > 0 {
		force = d.Mul((dist - hard) / dist)
		if v := b.motion.Vel; v.Dot(force) >= 0 {
			force = force.Mul(boatLeashTowards)
		}
	}
	v := &b.motion.Vel
	v[0] += (hv[0]-v[0])*boatLeashFollow + force[0]*boatLeashFlat
	v[1] += (hv[1]-v[1])*boatLeashFollow + force[1]*boatLeashUp
	v[2] += (hv[2]-v[2])*boatLeashFollow + force[2]*boatLeashFlat
}

// breakLead breaks the boat's lead: the lead drops and the break sound plays.
func (b *Boat) breakLead(r *world.Region) {
	b.unleash(r, true)
	b.leadSound(packet.SoundEventLeadBreak, b.entity.Position())
}

// leashHolderOf is the entity with the unique ID in r as a lead's holder, and its velocity in
// blocks per tick (zero for a holder that does not move itself, such as a knot or a boat).
func (s *Host) leashHolderOf(r *world.Region, id behavior.ID) (behavior.Actor, mgl32.Vec3) {
	a := s.Actor(r, id)
	if a == nil || !a.IsPlayer() {
		return a, mgl32.Vec3{}
	}
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntities(sc.list)
	for _, e := range sc.list {
		if p, ok := e.Owner().(*Player); ok && behavior.ID(e.UniqueID()) == id {
			return a, p.Velocity()
		}
	}
	return a, mgl32.Vec3{}
}

// spectator reports whether the actor is in spectator mode, its own or the world's default.
func (s *Host) spectator(a behavior.Actor) bool {
	m := a.GameMode()
	return m == behavior.GameModeSpectator || m == behavior.GameModeDefault && s.DefaultGameMode() == behavior.GameModeSpectator
}

// boxTicking reports whether every chunk the box from lo to hi overlaps is loaded and ticked
// this tick or the last, as the leash's chunk check asks.
func boxTicking(r *world.Region, lo, hi mgl32.Vec3) bool {
	for x := floorInt(lo[0]) >> 4; x <= floorInt(hi[0])>>4; x++ {
		for z := floorInt(lo[2]) >> 4; z <= floorInt(hi[2])>>4; z++ {
			if recent, ok := r.ChunkTicked(mcdb.ChunkPos{x, z}); !ok || !recent {
				return false
			}
		}
	}
	return true
}

// boatActor is a boat as the mob runtime sees it when it holds a mob's lead.
type boatActor struct{ b *Boat }

func (a boatActor) ID() behavior.ID    { return behavior.ID(a.b.entity.UniqueID()) }
func (a boatActor) Pos() behavior.Vec3 { return vec(a.b.entity.Position()) }
func (a boatActor) Box() behavior.Box {
	lo, hi := vehicle.BoatBox(a.b.entity.Position())
	return behavior.Box{Min: vec(lo), Max: vec(hi)}
}
func (a boatActor) Eyes() behavior.Vec3                { return a.Pos() }
func (a boatActor) Alive() bool                        { return !a.b.gone }
func (a boatActor) Removed() bool                      { return a.b.gone }
func (a boatActor) Pickable() bool                     { return true }
func (a boatActor) Interacts() bool                    { return true }
func (a boatActor) IsMob() bool                        { return false }
func (a boatActor) IsPlayer() bool                     { return false }
func (a boatActor) Flag(int) bool                      { return false }
func (a boatActor) Type() string                       { return a.b.id() }
func (a boatActor) GameMode() int                      { return -1 }
func (a boatActor) Riders() []behavior.ID              { return nil }
func (a boatActor) Vehicle() behavior.ID               { return behavior.NoID }
func (a boatActor) Owner() behavior.ID                 { return behavior.NoID }
func (a boatActor) Team() int                          { return 0 }
func (a boatActor) Dimension() int                     { return 0 }
func (a boatActor) HeadRotation() (pitch, yaw float32) { return 0, 0 }
func (a boatActor) BodyYaw() float32                   { return a.b.entity.Rotation().Yaw }
func (a boatActor) Invulnerable() bool                 { return false }
func (a boatActor) HasHealth() bool                    { return false }
func (a boatActor) Targetable() bool                   { return false }
func (a boatActor) Monster() bool                      { return false }
func (a boatActor) ArmourCoverage() float32            { return 0 }
func (a boatActor) WearsHeadOf(string) bool            { return false }
func (a boatActor) Target() behavior.ID                { return behavior.NoID }
func (a boatActor) HijacksMount() bool                 { return false }
func (a boatActor) LastHurtByMob() behavior.ID         { return behavior.NoID }
func (a boatActor) LastHurtMob() (behavior.ID, int32)  { return behavior.NoID, 0 }
func (a boatActor) BlocksSpace() bool                  { return false }
func (a boatActor) AttachPos(int) behavior.Vec3        { return a.Pos() }

var _ behavior.Actor = boatActor{}
