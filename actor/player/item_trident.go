package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// Tridents, from BDS 1.26.60: TridentItem's release throws a thrown_trident, or
// with Riptide launches the player; ThrownTrident's tick and its Loyalty return;
// its void. Its flight, damage, sticking and hit sounds come
// from the thrown_trident definition through the projectile code.
//
// The Riptide launch is the client's movement; its spin attack is below. Not done: Channeling
// on lightning rods, and the hit_ground sound.
// Channeling's thunder test reads the thunder level above 0 and the target's column to the
// sky; BDS's exact test was not read. stop_on_hurt is taken as the trident stopping dead.

// The trident's names and numbers.
const (
	// tridentMinUse is how long it must be held back before it throws or launches.
	tridentMinUse = 10
	// tridentReturnAfter is how long it stays stuck before Loyalty brings it back.
	tridentReturnAfter = 5
	// Each tick of the return: the height closes by dy * tridentClimb * level; the speed
	// keeps tridentKeep and gains tridentPull * level toward the owner.
	tridentClimb = 0.015
	tridentKeep  = 0.95
	tridentPull  = 0.05
	// tridentKey is where BDS saves the thrown trident's item.
	tridentKey = "Trident"
)

// riptideSounds are the launch sounds by Riptide level: 1, 2, 3 and up.
var riptideSounds = [...]string{packet.SoundEventTridentRiptide1, packet.SoundEventTridentRiptide2, packet.SoundEventTridentRiptide3}

// tridentState is what a thrown trident carries beyond a projectile.
type tridentState struct {
	// loyalty, impaling and channeling are the trident's enchantment levels.
	loyalty, impaling, channeling int32
	// dealt is set once it hurt something; returning once it flies back.
	dealt, returning bool
}

// startTrident starts holding a trident back.
func (p *Player) startTrident(held ItemStack) {
	u := &p.using
	slot := p.inventory.held
	if u.active && u.slot == slot && u.item.Name == held.Name {
		return
	}
	*u = usingState{active: true, slot: slot, item: held, left: bowUseTicks, bow: true}
	p.sendActorFlags()
}

// releaseTrident is TridentItem's release after used ticks.
func (p *Player) releaseTrident(held ItemStack, used int32) {
	r := p.entity.Region()
	if r == nil || used < tridentMinUse {
		return
	}
	if level := heldEnchant(held, item.EnchantRiptide); level > 0 {
		if p.Wet() && p.vehicle == nil {
			sound := riptideSounds[min(int(level), len(riptideSounds))-1]
			playSound(r, p.eyeBlock(), soundEvent{name: sound, pos: p.AttachPos(AttachWeapon), extra: -1, entity: entityname.Player}, nil)
			p.startSpin()
		}
		return
	}
	spec, ok := p.s.projectileSpec(entityname.ThrownTrident, "")
	if !ok {
		playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventTridentThrow, pos: p.AttachPos(AttachWeapon), extra: -1, entity: entityname.Player}, nil)
		return
	}
	// A released trident starts at its thrower's eyes: as on BDS 1.26.70, this throw takes no
	// offset from the definition, where a thrown item's does (spec.Start).
	eyes, rot := p.EyePosition(), p.entity.Rotation()
	t := p.s.newProjectile(spec, eyes, rot.Direction(), spec.Power, p)
	t.carryTrident(held)
	t.slot = int32(p.inventory.held) //nolint:gosec // an inventory slot
	if p.creative() {
		t.pickup = arrowPickupCreative
	}
	if !t.launchAllowed(r) {
		p.sendHeld()
		return
	}
	playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventTridentThrow, pos: p.AttachPos(AttachWeapon), extra: -1, entity: entityname.Player}, nil)
	p.hurtHeld(1)
	thrown := p.inventory.Held()
	if thrown.Name != itemname.Trident {
		// It broke.
		return
	}
	t.item = thrown
	t.item.Count = 1
	t.add(r)
	t.launched(r)
	if p.creative() {
		return
	}
	inv := &p.inventory
	s := &inv.main[inv.held]
	if s.Count--; s.Count <= 0 {
		*s = ItemStack{}
	}
	p.sendHeld()
	p.flush()
}

// carryTrident makes t the thrown form of the trident it, with its enchantments.
func (t *Projectile) carryTrident(it ItemStack) {
	t.item = it
	t.item.Count = 1
	t.trident = &tridentState{
		loyalty: heldEnchant(it, item.EnchantLoyalty), impaling: heldEnchant(it, item.EnchantImpaling), channeling: heldEnchant(it, item.EnchantChanneling),
	}
}

// tridentHit is what a trident adds to hitting a living thing: Impaling's damage on one in
// water or rain, and Channeling's lightning on one under a thundering sky.
func (t *Projectile) tridentHit(r *world.Region, target Living, at mgl32.Vec3) float32 {
	tr := t.trident
	if tr == nil {
		return 0
	}
	var extra float32
	if tr.impaling > 0 && target.Wet() {
		extra = float32(tr.impaling) * smiteLikeDamage
	}
	if tr.channeling > 0 && t.s.Thunder(r) > 0 && t.s.skyOpen(r, at) && t.s.StrikeFor(r, at, LightningTrident) != nil {
		playSound(r, world.BlockAt(at), soundEvent{name: packet.SoundEventTridentThunder, pos: at, extra: -1, entity: entityname.ThrownTrident}, nil)
	}
	return extra
}

// tridentHurt is a trident that hurt something: it stops, to fall, and Loyalty may call it.
func (t *Projectile) tridentHurt() {
	if t.trident == nil {
		return
	}
	t.trident.dealt = true
	t.vel = mgl32.Vec3{}
}

// skyOpen reports whether nothing is above at, by the height map.
func (s *Host) skyOpen(r *world.Region, at mgl32.Vec3) bool {
	h, ok := r.Height(int(math.Floor(float64(at[0]))), int(math.Floor(float64(at[2]))))
	return ok && int(math.Floor(float64(at[1]))) >= h
}

// tridentReturns is ThrownTrident's tick of Loyalty: once stuck for 5 ticks, or once it
// hurt something, it flies back to a living owner, and drops as an item if its owner is
// dead. With no owner around it stays. True if it took this tick's movement.
func (t *Projectile) tridentReturns(r *world.Region, e *world.Entity) bool {
	tr := t.trident
	if tr == nil || tr.loyalty <= 0 {
		return false
	}
	if !tr.returning && !tr.dealt && (!t.stuck || t.stuckTicks < tridentReturnAfter) {
		return false
	}
	o := t.ownerOnline()
	if o == nil || o.entity == nil || o.entity.Region() != r {
		return false
	}
	if o.dead() {
		if !t.item.Empty() && t.pickup != arrowPickupCreative {
			d := e.Position()
			t.s.spawnItemFor(r, t.s.freshStack(t.item), d, mgl32.Vec3{}, blockDropDelay, 0)
		}
		t.remove(e)
		return true
	}
	t.returnStep(r, e, o, float32(tr.loyalty))
	return true
}

// returnStep is one tick of flying back to the owner, through blocks. The owner picks it
// up on touching it where it was when the tick began, so it goes the tick after it reached
// them, as on BDS 1.26.70. The flight back keeps the on-ground flag it had when it began:
// a trident that landed stays on the ground until it is picked up.
func (t *Projectile) returnStep(r *world.Region, e *world.Entity, o *Player, level float32) {
	tr := t.trident
	pos := e.Position()
	if lo, hi, ok := o.BlastBox(); ok && shape.Overlaps(pos, pos, lo.Sub(arrowTouchReach), hi.Add(arrowTouchReach)) && t.pickedUpBy(r, e, o) {
		return
	}
	target := o.entity.Position()
	d := target.Sub(pos)
	pos[1] += d[1] * tridentClimb * level
	var dir mgl32.Vec3
	if dist := d.Len(); dist >= minPushDist {
		dir = d.Mul(1 / dist)
	}
	t.vel = t.vel.Mul(tridentKeep).Add(dir.Mul(tridentPull * level))
	if !tr.returning {
		tr.returning, t.stuck = true, false
		playSound(r, o.eyeBlock(), soundEvent{name: packet.SoundEventTridentReturn, pos: target, extra: -1, entity: entityname.ThrownTrident}, nil)
		e.Send(actorData(e.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyFlags: t.flags()}))
	}
	pos = pos.Add(t.vel)
	t.turn()
	e.Apply(world.Movement{Pos: pos, Rot: t.rot, OnGround: e.OnGround(), Tick: e.Tick()})
}

// saveTrident and loadTrident keep the thrown trident's item as BDS does.
func (t *Projectile) saveTrident(data map[string]any) {
	if t.trident != nil && !t.item.Empty() {
		data[tridentKey] = t.item.NBT(0, false)
		data[tridentKeySlot] = t.slot
	}
}

func (t *Projectile) loadTrident(data map[string]any) {
	if t.spec.ID != entityname.ThrownTrident {
		return
	}
	if m, ok := data[tridentKey].(map[string]any); ok {
		t.item = t.s.loadedItem(m)
	}
	if slot, ok := data[tridentKeySlot].(int32); ok {
		t.slot = slot
	}
	t.trident = &tridentState{
		loyalty: heldEnchant(t.item, item.EnchantLoyalty), impaling: heldEnchant(t.item, item.EnchantImpaling), channeling: heldEnchant(t.item, item.EnchantChanneling),
	}
}

// The Riptide spin attack, from BDS 1.26.60's spin attack systems (registered by).
// The release sets the damage-nearby-mobs actor flag (StartSpinAttackActionSystem,
// which also launches the player; Helix leaves the launch to the client). While it
// is set, SpinAttackFetchNearbyMobsSystem finds every other mob or player whose
// box touches the spinner's grown by 1, and DamageNearbyMobsServerSystem hits
// each with the player's own attack, the held trident's damage and enchantments. A hit ends
// the spin (PostDamageNearbyMobsSystem), as does its 20th tick, or any from the
// 5th on with a condition BDS reads from a component not named here: Helix takes it as being
// on the ground. The bounce back after a hit (the speed times -0.2 for each mob hit) runs in
// that shared system on the client too, which moves the player, so the server sends none.
const (
	// spinReach is how far around the spinner's box the spin hits.
	spinReach = 1
	// spinMaxTicks is the spin's last tick; spinGroundFrom the first that landing ends.
	spinMaxTicks   = 18
	spinGroundFrom = 5
)

// spinState is a running Riptide spin attack.
type spinState struct {
	active bool
	ticks  int32
}

// startSpin starts the spin attack and shows its flag.
func (p *Player) startSpin() {
	p.spin = spinState{active: true}
	p.sendActorFlags()
}

// endSpin ends the spin attack.
func (p *Player) endSpin() {
	if !p.spin.active {
		return
	}
	p.spin = spinState{}
	p.sendActorFlags()
}

// tickSpin is one tick of the spin attack: everything it touches is hit, and the spin ends
// on a hit, on its last tick or on landing. Runs: the player's region, once a tick.
func (p *Player) tickSpin() {
	s := &p.spin
	if !s.active {
		return
	}
	if p.entity == nil || p.dead() {
		p.endSpin()
		return
	}
	r := p.entity.Region()
	lo, hi, ok := p.BlastBox()
	if r == nil || !ok {
		return
	}
	grow := mgl32.Vec3{spinReach, spinReach, spinReach}
	lo, hi = lo.Sub(grow), hi.Add(grow)
	hits := 0
	sc := p.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, lo[0], lo[2], hi[0], hi[2])
	for _, e := range sc.list {
		if e == p.entity {
			continue
		}
		elo, ehi, _, _ := p.s.EntityBox(e)
		if ehi[0] < lo[0] || elo[0] > hi[0] || ehi[1] < lo[1] || elo[1] > hi[1] || ehi[2] < lo[2] || elo[2] > hi[2] {
			continue
		}
		switch o := e.Owner().(type) {
		case *Player:
			if o.dead() || o.mode() == GameModeSpectator {
				continue
			}
			p.s.game.sys.Attack(p, o)
		case *Mob:
			if o.Dead() {
				continue
			}
			p.attackMob(o)
		default:
			continue
		}
		hits++
	}
	if hits > 0 {
		p.endSpin()
		return
	}
	old := s.ticks
	s.ticks++
	if old > spinMaxTicks || old >= spinGroundFrom && p.entity.OnGround() {
		p.endSpin()
	}
}
