package player

import (
	"maps"
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Leash knots on fences and walls, BDS 1.26.60's LeashKnot (a HangingActor).
// A player who uses a fence while holding leashed mobs ties every one of them within its leash preset's
// max distance of the fence's centre to the fence's knot, made if there is none
// (LeashFenceKnotActor's bind, the fence's use; any item, and the use
// counts only when a mob was tied), with the leashknot.place sound. The knot stands at the
// block's x and z centre and its y + 0.25 (its setPos). Hitting or using it takes
// it away with leashknot.break, and every mob tied to it drops its lead. So does its fence going, in
// the same tick, whatever took it. A knot goes once the last thing tied to it is let go, but one that
// never held anything, as /summon makes it, stays on its fence.
//
// Only fences hold a knot. Measured on BDS 1.26.70: a knot summoned on a wall, a fence gate or a full
// block is gone a tick later, and using a wall with a led mob ties nothing.

const (
	leashKnotID = "minecraft:leash_knot"
	// leashKnotY is the knot's height above its block's bottom.
	leashKnotY = 0.25
	// leashKnotHold is how far above a knot's position the block it hangs on is looked for: on BDS 1.26.70 one summoned
	// anywhere from half a block below its fence's bottom to just under half a block above it stays.
	leashKnotHold = 0.5
	// leashKnotSize is the knot's box, as the client draws it; not read from BDS.
	leashKnotSize = 0.375
)

// LeashKnot is a knot on a fence that leashed mobs are tied to. Runs: owner of its entity.
type LeashKnot struct {
	s      *Host
	entity *world.Entity
	saved  map[string]any
	gone   bool
	// check is the ticks until it next looks whether anything is still tied to it.
	check int32
	// held is set once something was tied to it: then it goes when nothing is.
	held bool
	// empty is if nothing was tied to it any more at the last look, with everything around it there.
	empty bool
}

func (k *LeashKnot) config(uid int64, rid uint64, pos mgl32.Vec3) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uid, RuntimeID: rid, Pos: pos,
		Owner: k, Actor: true, Spawn: k.spawnPackets, Input: k.tick, Save: k.saveEntity,
	}
}

func (k *LeashKnot) spawnPackets(e *world.Entity) []packet.Packet {
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: leashKnotID,
		Position: e.Position(), EntityMetadata: protocol.EntityMetadata{},
	}}
}

func (k *LeashKnot) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if k.gone {
		return chunk.Entity{}, false
	}
	data := maps.Clone(k.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos := e.Position()
	data[nbtkey.Identifier] = leashKnotID
	data[nbtkey.UniqueID] = e.UniqueID()
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Rotation] = []float32{0, 0}
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// loadKnot brings a saved knot back.
func (s *Host) loadKnot(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	k := &LeashKnot{s: s, saved: saved.Data}
	k.entity = r.AddLoadedEntity(at, k.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}))
	return true
}

// block is the fence the knot is on.
func (k *LeashKnot) block() cube.Pos {
	return world.BlockAt(k.entity.Position().Add(mgl32.Vec3{0, leashKnotHold, 0}))
}

// holdsKnot reports whether a knot hangs on the block state block.
func (s *Host) holdsKnot(block uint32) bool { return blockfamily.Fence.Has(s.reg.Blocks.Name(block)) }

// tick takes the knot away once its fence is gone, or nothing is tied to it any more.
func (k *LeashKnot) tick(e *world.Entity) {
	r := e.Region()
	if r == nil || k.gone {
		return
	}
	if b, ok := r.Block(k.block(), 0); ok && !k.s.holdsKnot(b) {
		k.Break(r)
		return
	}
	if k.check--; k.check >= 0 {
		return
	}
	low := int32(math.Floor(paintingCheck * (1 - paintingCheckSpread)))
	high := int32(math.Ceil(paintingCheck * (1 + paintingCheckSpread)))
	k.check = low + rand.Int32N(high-low) //nolint:gosec // a delay, not a secret
	// What is tied to it may stand in a chunk that is still loading, as after a start: it is
	// there only once every chunk a lead could reach ticks, so two looks in a row must agree.
	at, g := e.Position(), float32(boatLeashChunkMargin)
	was, holding := k.empty, k.holds(r)
	k.held = k.held || holding
	k.empty = k.held && !holding && boxTicking(r, at.Sub(mgl32.Vec3{g, g, g}), at.Add(mgl32.Vec3{g, g, g}))
	if was && k.empty {
		k.removeIfEmpty(r)
	}
}

// holds reports whether a mob or boat in r is tied to the knot.
func (k *LeashKnot) holds(r *world.Region) bool {
	id := behavior.ID(k.entity.UniqueID())
	return len(k.s.leashedTo(r, id)) > 0 || len(k.s.boatsLeashedTo(r, id)) > 0
}

// removeIfEmpty takes the knot away, quietly, once nothing is tied to it any more.
func (k *LeashKnot) removeIfEmpty(r *world.Region) {
	if k.gone || k.holds(r) {
		return
	}
	k.gone = true
	k.entity.Remove()
}

// knotByID is the region's knot with the unique ID, nil for none.
func (s *Host) knotByID(r *world.Region, id behavior.ID) *LeashKnot {
	if id == behavior.NoID {
		return nil
	}
	for _, e := range r.AppendEntities(nil) {
		if k, ok := e.Owner().(*LeashKnot); ok && !k.gone && behavior.ID(e.UniqueID()) == id {
			return k
		}
	}
	return nil
}

// Break takes the knot away: its sound, and every mob tied to it drops its lead.
func (k *LeashKnot) Break(r *world.Region) {
	if k.gone {
		return
	}
	k.gone = true
	pos := k.entity.Position()
	playSound(r, k.block(), soundEvent{name: packet.SoundEventBreakLeashKnot, pos: pos, extra: -1}, nil)
	id := behavior.ID(k.entity.UniqueID())
	for _, o := range k.s.leashedTo(r, id) {
		// The lead drops at the knot, where it was tied, not at the mob.
		o.m.Unleash(false)
		k.s.spawnMobDrop(r, ItemStack{Name: itemname.Lead, Count: 1}, pos)
	}
	for _, b := range k.s.boatsLeashedTo(r, id) {
		b.unleash(r, false)
		k.s.spawnMobDrop(r, ItemStack{Name: itemname.Lead, Count: 1}, pos)
	}
	k.entity.Remove()
}

// leashedTo is the mobs of r whose leash the entity holds.
func (s *Host) leashedTo(r *world.Region, holder behavior.ID) []*Mob {
	var out []*Mob
	for _, e := range r.AppendEntities(nil) {
		if o, ok := e.Owner().(*Mob); ok && !o.gone && o.m.LeashHolder() == holder {
			out = append(out, o)
		}
	}
	return out
}

// boatsLeashedTo is the boats of r whose lead the entity holds.
func (s *Host) boatsLeashedTo(r *world.Region, holder behavior.ID) []*Boat {
	var out []*Boat
	for _, e := range r.AppendEntities(nil) {
		if b, ok := e.Owner().(*Boat); ok && !b.gone && b.leashHolder == holder {
			out = append(out, b)
		}
	}
	return out
}

// knotAt is the knot on the fence at pos, nil for none.
func (s *Host) knotAt(r *world.Region, pos cube.Pos) *LeashKnot {
	c := blockCenter(pos)
	for _, e := range r.AppendEntitiesIn(nil, c[0]-1, c[2]-1, c[0]+1, c[2]+1) {
		if k, ok := e.Owner().(*LeashKnot); ok && !k.gone && k.block() == pos {
			return k
		}
	}
	return nil
}

// tieToFence is the fence's use: the player's leashed mobs near it go to its knot. True if
// any was tied.
func (p *Player) tieToFence(r *world.Region, u *BlockUse) bool {
	if !p.s.holdsKnot(u.Block) {
		return false
	}
	me := actorOf(p.entity)
	if me == nil {
		return false
	}
	centre := blockCenter(u.Pos)
	k := p.s.knotAt(r, u.Pos)
	tied := false
	for _, o := range p.s.leashedTo(r, me.ID()) {
		reach := o.m.LeashMaxDistance(me)
		if o.entity.Position().Sub(centre).LenSqr() > reach*reach {
			continue
		}
		if k == nil {
			k = p.s.newKnot(r, u.Pos)
		}
		o.m.LeashToHolder(behavior.ID(k.entity.UniqueID()))
		tied = true
	}
	for _, b := range p.s.boatsLeashedTo(r, me.ID()) {
		if b.entity.Position().Sub(centre).LenSqr() > BoatLeashMax*BoatLeashMax {
			continue
		}
		if k == nil {
			k = p.s.newKnot(r, u.Pos)
		}
		b.setLeashHolder(behavior.ID(k.entity.UniqueID()))
		tied = true
	}
	if tied {
		k.held = true
		playSound(r, u.Pos, soundEvent{name: packet.SoundEventPlaceLeashKnot, pos: centre, extra: -1}, nil)
	}
	return tied
}

// newKnot makes the knot on the fence at pos. It joins the region and is shown to the
// players at once, as BDS adds and sends a new actor straight away: added a tick later, the
// mobs tied to it would name a holder that neither the region nor the client has yet.
func (s *Host) newKnot(r *world.Region, pos cube.Pos) *LeashKnot {
	return s.spawnKnot(r, mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + leashKnotY, float32(pos[2]) + 0.5})
}

// spawnKnot adds a knot to w at pos, which stays there only on a fence. Runs: as w's Add does.
func (s *Host) spawnKnot(w world.Place, pos mgl32.Vec3) *LeashKnot {
	k := &LeashKnot{s: s}
	// Set before the entity goes live: its region may tick it before Add returns.
	k.entity = w.NewEntity(k.config(s.newUniqueID(), s.runtimeIDs.Add(1), pos))
	w.Add(k.entity)
	return k
}

// knotNear finds a knot near the player by its runtime ID.
func (p *Player) knotNear(id uint64) *LeashKnot {
	r := p.entity.Region()
	if r == nil {
		return nil
	}
	pos := p.entity.Position()
	p.touching = r.AppendEntitiesIn(p.touching[:0], pos[0]-attackScan, pos[2]-attackScan, pos[0]+attackScan, pos[2]+attackScan)
	defer clear(p.touching)
	for _, e := range p.touching {
		if k, ok := e.Owner().(*LeashKnot); ok && e.RuntimeID() == id && !k.gone {
			return k
		}
	}
	return nil
}

// useOnKnot is a hit or use on a knot: either takes it away. False if not aimed at one.
func (p *Player) useOnKnot(d *protocol.UseItemOnEntityTransactionData) bool {
	k := p.knotNear(d.TargetEntityRuntimeID)
	if k == nil {
		return false
	}
	if r := p.entity.Region(); r != nil && p.entity.Position().Sub(k.entity.Position()).Len() <= cartReach {
		k.Break(r)
	}
	return true
}

// knotActor is a knot as the mob runtime sees it, so a mob finds its holder.
type knotActor struct {
	id  behavior.ID
	pos behavior.Vec3
}

func (a knotActor) ID() behavior.ID    { return a.id }
func (a knotActor) Pos() behavior.Vec3 { return a.pos }
func (a knotActor) Box() behavior.Box {
	h := float32(leashKnotSize / 2)
	return behavior.Box{
		Min: behavior.Vec3{X: a.pos.X - h, Y: a.pos.Y, Z: a.pos.Z - h},
		Max: behavior.Vec3{X: a.pos.X + h, Y: a.pos.Y + leashKnotSize*2, Z: a.pos.Z + h},
	}
}
func (a knotActor) Eyes() behavior.Vec3                { return a.pos }
func (a knotActor) Alive() bool                        { return true }
func (a knotActor) Removed() bool                      { return false }
func (a knotActor) Pickable() bool                     { return false }
func (a knotActor) Interacts() bool                    { return true }
func (a knotActor) IsMob() bool                        { return false }
func (a knotActor) IsPlayer() bool                     { return false }
func (a knotActor) Flag(int) bool                      { return false }
func (a knotActor) Type() string                       { return leashKnotID }
func (a knotActor) GameMode() int                      { return -1 }
func (a knotActor) Riders() []behavior.ID              { return nil }
func (a knotActor) Vehicle() behavior.ID               { return behavior.NoID }
func (a knotActor) Owner() behavior.ID                 { return behavior.NoID }
func (a knotActor) Team() int                          { return 0 }
func (a knotActor) Dimension() int                     { return 0 }
func (a knotActor) HeadRotation() (pitch, yaw float32) { return 0, 0 }
func (a knotActor) BodyYaw() float32                   { return 0 }
func (a knotActor) Invulnerable() bool                 { return true }
func (a knotActor) HasHealth() bool                    { return false }
func (a knotActor) Targetable() bool                   { return false }
func (a knotActor) Monster() bool                      { return false }
func (a knotActor) ArmourCoverage() float32            { return 0 }
func (a knotActor) WearsHeadOf(string) bool            { return false }
func (a knotActor) Target() behavior.ID                { return behavior.NoID }
func (a knotActor) HijacksMount() bool                 { return false }
func (a knotActor) LastHurtByMob() behavior.ID         { return behavior.NoID }
func (a knotActor) LastHurtMob() (behavior.ID, int32)  { return behavior.NoID, 0 }
func (a knotActor) BlocksSpace() bool                  { return false }
func (a knotActor) AttachPos(int) behavior.Vec3        { return a.pos }

var _ behavior.Actor = knotActor{}

// Leashes handed to and taken from an entity with minecraft:leashable_to (a boat, a happy
// ghast), matching BDS 1.26.60. A player leading mobs who interacts with it ties every
// leashed mob that is close enough to it, unless the only mob led is that entity itself;
// with can_retrieve_from, a player leading nothing takes back the leashes it holds. A mob
// moves only while the new holder is within its leash preset's maximum distance (box
// centre to box centre), and the lead sound plays at the entity once any moved.

// soundLeash is the lead's level sound.
const soundLeash = 557

// leashToMob is the leashable_to interaction; false when it did nothing.
func (p *Player) leashToMob(o *Mob) bool {
	cfg, ok := o.m.LeashableTo()
	r := p.entity.Region()
	if !ok || r == nil {
		return false
	}
	self, target := behavior.ID(p.uniqueID), behavior.ID(o.entity.UniqueID())
	led := p.s.leashedTo(r, self)
	if len(led) > 0 && (len(led) != 1 || led[0] != o) {
		return p.moveLeashes(led, o, actorOf(o.entity), target)
	}
	if cfg.CanRetrieveFrom {
		if held := p.s.leashedTo(r, target); len(held) > 0 {
			return p.moveLeashes(held, o, actorOf(p.entity), self)
		}
	}
	return false
}

// moveLeashes ties each of the mobs that can reach the new holder to it, then plays the lead
// sound at the leashable_to entity o.
func (p *Player) moveLeashes(mobs []*Mob, o *Mob, holder behavior.Actor, id behavior.ID) bool {
	moved := false
	hc := boxCentre(holder.Box())
	for _, m := range mobs {
		if m == o || !m.m.Leashable() {
			continue
		}
		reach := m.m.LeashMaxDistance(holder)
		mc := boxCentre(actorOf(m.entity).Box())
		dx, dy, dz := hc.X-mc.X, hc.Y-mc.Y, hc.Z-mc.Z
		if dx*dx+dy*dy+dz*dz > reach*reach {
			continue
		}
		m.m.SetLeashHolder(id)
		moved = true
	}
	if moved {
		o.Sound(o.m, soundLeash, boxCentre(actorOf(o.entity).Box()))
	}
	return moved
}

// boxCentre is the middle of a box.
func boxCentre(b behavior.Box) behavior.Vec3 {
	return behavior.Vec3{X: (b.Min.X + b.Max.X) / 2, Y: (b.Min.Y + b.Max.Y) / 2, Z: (b.Min.Z + b.Max.Z) / 2}
}
