package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// activatorShake is BDS's wobble of a rideable cart on a powered activator rail, after its
// riders are let off: when it is not shaking already it shakes the other way for
// some ticks, so it shakes again about every 10 ticks while the rail stays powered.
// Its integrity is left alone (BDS writes a value there whose effect was not confirmed).
func (m *Minecart) activatorShake() {
	if ticks, _ := m.hull.Shaking(); ticks > 0 {
		return
	}
	m.hull.Shake()
	m.sendHurt(m.entity)
}

// prime lights a TNT cart with the fuse's sound, unless it is lit or the game rule says no.
func (m *Minecart) prime(fuse int32) {
	if !m.light(fuse) {
		return
	}
	if e := m.entity; e.Region() != nil {
		e.Send(&packet.ActorEvent{EntityRuntimeID: e.RuntimeID(), EventType: packet.ActorEventCartWithPrimeTNT})
		levelEvent(e.Region(), world.BlockAt(e.Position()), e.Position(), packet.LevelEventSoundFuse, 0)
	}
}

// light starts a TNT cart's fuse without a sound, false if it is lit or the game rule says no.
func (m *Minecart) light(fuse int32) bool {
	if !m.spec.tnt || m.lit || !m.s.rules().TNTExplodes {
		return false
	}
	m.lit, m.fuse = true, fuse
	e := m.entity
	e.Prime()
	e.Send(actorData(e.RuntimeID(), protocol.EntityMetadata{
		protocol.EntityDataKeyFlags: int64(m.flags()), protocol.EntityDataKeyFuseTime: m.fuse,
	}))
	return true
}

// burnFuse burns the fuse of a lit TNT cart and sets it off at the end, after the actors' ticks and before the projectiles fly, as
// PrimedTNT.burn. As measured on BDS 1.26.70, it goes off at the bottom of the cart where the tick
// began: one standing on stone breaks only the block below it, one that falls goes off before it lands.
func (m *Minecart) burnFuse(e *world.Entity) {
	r := e.Region()
	if r == nil || m.gone || !m.lit {
		return
	}
	if m.fuse > 0 {
		m.fuse--
		e.Send(actorData(e.RuntimeID(), fuseData(m.fuse)))
		return
	}
	m.gone = true
	if m.s.rules().TNTExplodes {
		at := m.start.Sub(mgl32.Vec3{0, vehicle.CartOffset, 0})
		x := NewExplosion(at, cartTNTPower)
		x.Source, x.SourceAt, x.Cause, x.Kind = e, &m.start, DamageEntityExplosion, ExplosionTNTMinecart
		if !m.s.rules().TNTExplosionDropDecay {
			x.DropRadius = 1
		}
		m.s.Explode(r, x)
	}
	m.remove(r)
}

// sendHurt shows how it shakes and what is left of it.
func (m *Minecart) sendHurt(e *world.Entity) { sendHull(e, &m.hull) }

// sendHull tells who sees the boat or cart e how it shakes and what is left of it.
func sendHull(e *world.Entity, h *vehicle.Hull) {
	ticks, side := h.Shaking()
	e.Send(actorData(e.RuntimeID(), protocol.EntityMetadata{
		protocol.EntityDataKeyHurt: ticks, protocol.EntityDataKeyHurtDirection: side,
		protocol.EntityDataKeyStructuralIntegrity: h.Integrity(),
	}))
}

// Hurt matches BDS: the shake, and it breaks once its integrity is gone or at
// once for a player in creative, who gets no drops. The plugins hear the hit and the
// breaking first. True if it broke.
func (m *Minecart) Hurt(r *world.Region, damage float32, by *Player) bool {
	if m.gone {
		return false
	}
	damage, ok := m.s.vehicleDamaged(r, m, m.entity.Position(), damage, by)
	if !ok {
		return false
	}
	m.s.postEntityGameEvent(r, gameevent.EntityDamage, m.entity.Position(), m)
	m.hull.Hit(damage)
	m.sendHurt(m.entity)
	creative := by != nil && by.creative()
	if (!creative && !m.hull.Broken()) || !m.s.vehicleDestroyAllowed(r, m, m.entity.Position(), by) {
		return false
	}
	m.Break(r, !creative && m.s.rules().DoEntityDrops)
	return true
}

// Break is BDS's destroy: what is inside spills, and with drops the cart leaves
// its own item, a chest minecart one chest minecart, a command block minecart a plain one. A TNT cart in a fire is another matter: see [Minecart.Burn].
func (m *Minecart) Break(r *world.Region, drops bool) {
	if m.gone {
		return
	}
	pos := m.entity.Position()
	m.s.postEntityGameEvent(r, gameevent.EntityDie, pos, m)
	if m.chest != nil {
		m.unpackLoot(nil)
		size := m.chest.halfSize()
		m.s.spillSlots(r, m.chest.items[:size], pos, false, cartDropDelay)
		clear(m.chest.items[:size])
	}
	if drops {
		m.s.spawnItemFor(r, m.dropped(), pos, mgl32.Vec3{}, cartDropDelay, 0)
	}
	if m.spec.id == nameChestMinecart {
		m.s.importantBlockDestroyed(r, pos)
	}
	m.remove(r)
}

// dropped is the item a broken cart leaves: its own, but a command block minecart loses its command block
// and names the item as it was named.
func (m *Minecart) dropped() ItemStack {
	if m.command == nil {
		return ItemStack{Name: m.spec.id, Count: 1}
	}
	it := ItemStack{Name: nameMinecart, Count: 1}
	if name := m.command.CustomName; name != "" {
		it = it.WithName(name)
	}
	return it
}

// Burn is a TNT cart taken by fire or lava: BDS lights it instead of breaking it.
func (m *Minecart) Burn() {
	m.prime(CartTNTFuse)
}

// countFall counts how far the cart falls, as a mob's fall is counted: up to where the tick it
// lands in began, from nothing again when it stops falling, is on a rail or is in water.
func (m *Minecart) countFall(r *world.Region, pos mgl32.Vec3) {
	feet := pos.Sub(mgl32.Vec3{0, vehicle.CartOffset, 0})
	switch {
	case m.cart.OnGround && m.fall > 0:
		m.FallOn(m.s.fallOnDistance(r, feet, m.fall))
		m.fall = 0
	case m.cart.OnGround || m.moved[1] >= 0 || m.s.inWater(r, feet):
		m.fall = 0
	default:
		m.fall -= m.moved[1]
	}
}

// FallOn is a fall ending: a TNT cart goes off at once after a long one. Other carts, and who
// rides in one, are not hurt by a fall.
func (m *Minecart) FallOn(distance float32) {
	if distance > cartTNTFall {
		m.prime(0)
	}
}

// BlastBox is its box.
func (m *Minecart) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	if m.gone || m.entity == nil {
		return lo, hi, false
	}
	lo, hi = vehicle.CartBox(m.entity.Position())
	return lo, hi, true
}

// BlastHit hurts the cart. As measured on BDS 1.26.70, a blast neither lights nor breaks a
// TNT cart.
func (m *Minecart) BlastHit(damage float32, _ DamageSource) {
	if m.spec.tnt {
		return
	}
	if r := m.entity.Region(); r != nil {
		m.Hurt(r, damage, nil)
	}
}

// BlastPush adds to its speed.
func (m *Minecart) BlastPush(push mgl32.Vec3) {
	m.cart.Vel = m.cart.Vel.Add(push)
}

// vehicleFire is the damage a boat or cart with the box lo..hi takes this tick from the fire
// or lava it touches, 0 for none. Matching BDS, one that burns lights an unlit candle or
// campfire it touches; a lit campfire does not burn it. Runs: the region of the box.
func (s *Host) vehicleFire(r *world.Region, lo, hi mgl32.Vec3) float32 {
	c := s.touching(r, lo, hi)
	damage := c.fire
	if c.lava {
		damage = max(damage, lavaDamage)
	}
	if damage <= 0 || s.fire == nil {
		return damage
	}
	if c.campfire.unlit {
		s.fire.LightCampfire(r, c.campfire.unlitPos)
	}
	if c.campfire.candle {
		s.fire.LightCandle(r, c.campfire.candlePos)
	}
	return damage
}

// hitVehicle is a boat or minecart as a projectile hits it.
type hitVehicle interface {
	seatOwner
	Blastable
	// Hurt damages it, by a player or nil, and reports whether it broke.
	Hurt(r *world.Region, damage float32, by *Player) bool
}

var (
	_ hitVehicle = (*Boat)(nil)
	_ hitVehicle = (*Minecart)(nil)
)

// ridesIn reports whether who shot the projectile sits in v: it flies out of that one.
func (t *Projectile) ridesIn(v hitVehicle) bool {
	seats := v.riders()
	if seats == nil {
		return false
	}
	return t.owner != nil && seats.Has(t.owner) ||
		t.shooter != nil && slices.Contains(seats.Riders(), ride.Rider(t.shooter.m))
}

// hitVehicle is hitting a boat or minecart: as measured on BDS 1.26.70 it takes the
// projectile's damage as from a player's hit, and one that burns sets off a TNT minecart at
// once instead.
func (t *Projectile) hitVehicle(r *world.Region, v hitVehicle) {
	if m, ok := v.(*Minecart); ok && m.spec.tnt && t.burning() {
		m.prime(0)
		return
	}
	if t.spec.DamageOnly != "" {
		return
	}
	if damage := t.impactDamage(); damage > 0 {
		v.Hurt(r, damage, t.owner)
		if t.spec.StopOnHurt {
			t.tridentHurt()
		}
	}
}
