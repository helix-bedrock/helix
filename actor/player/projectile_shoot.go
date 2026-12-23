package player

import (
	"errors"
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// thrownAs is the projectile each item a hand throws becomes.
var thrownAs = map[string]string{
	nameSnowball: nameSnowball, nameEnderPearl: nameEnderPearl, nameIceBall: nameIceBall,
	nameEgg: nameEgg, itemname.BrownEgg: nameEgg, itemname.BlueEgg: nameEgg,
	itemname.WindCharge:       entityname.WindChargeProjectile,
	itemname.ExperienceBottle: entityname.XpBottle,
	nameSplashPotion:          nameSplashPotion, nameLingeringPotion: nameLingeringPotion,
}

// throwable is the projectile a held item throws, empty if it is none.
func throwable(item string) string { return thrownAs[item] }

// throwItem is throwing what is held: the projectile from the player's eyes, the sound and
// one item gone unless in creative. False if the item is not one, or a pearl too soon after
// the last. A throw a ProjectileLaunchEvent listener refuses keeps the item and starts no
// cooldown.
func (p *Player) throwItem(held ItemStack) bool {
	id := throwable(held.Name)
	if id == "" || p.entity == nil {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	now := r.CurrentTick()
	// A click on a block and a click on the air may both arrive for one throw.
	if now == p.thrownAt {
		return true
	}
	if id == nameEnderPearl && now < p.pearlReady {
		return false
	}
	category, ticks, cools := throwableCooldown(held.Name)
	if cools && p.Cooldown(category) > 0 {
		return false
	}
	spec, ok := p.s.projectileSpec(id, "")
	if !ok {
		return false
	}
	p.thrownAt = now
	eyes, rot := p.EyePosition(), p.entity.Rotation()
	t := p.s.newProjectile(spec, spec.Start(eyes, rot), aimRotation(rot, spec.AngleOffset).Direction(), spec.Power, p)
	t.potion = held.Meta
	t.climate = eggClimate(held.Name)
	if !t.launch(r) {
		// The client took the item already.
		p.sendHeld()
		return true
	}
	if id == nameEnderPearl {
		p.pearlReady = now + pearlCooldown
	}
	if cools {
		p.StartCooldown(category, ticks)
	}
	// BDS's throwable items (the like) play it at the drop attach point.
	playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventThrow, pos: p.AttachPos(AttachDrop), extra: -1, entity: entityname.Player}, nil)
	if !p.creative() {
		p.useHeld()
	}
	return true
}

// arrowSlot is where the arrows a bow would use are: the offhand first, then the inventory
// in order. -1 for the offhand, and false with none.
func (inv *playerItems) arrowSlot() (int, bool) {
	if inv.offhand[0].Name == nameArrow && inv.offhand[0].Count > 0 {
		return -1, true
	}
	for i := range inv.main {
		if inv.main[i].Name == nameArrow && inv.main[i].Count > 0 {
			return i, true
		}
	}
	return 0, false
}

// arrowAt is the stack arrowSlot names.
func (inv *playerItems) arrowAt(slot int) ItemStack {
	if slot < 0 {
		return inv.offhand[0]
	}
	return inv.main[slot]
}

// arrowAux is the aux value an arrow shot from s carries: its meta, which for a tipped
// arrow is its potion's ID plus one, as BDS's arrow item gives the arrow it makes.
func arrowAux(s ItemStack) uint8 {
	if s.Meta < 0 || s.Meta > math.MaxUint8 {
		return 0
	}
	return uint8(s.Meta)
}

// mayDrawBow is BDS's rule: anyone in creative, with Infinity, or with arrows.
func (p *Player) mayDrawBow(held ItemStack) bool {
	if p.creative() || heldEnchant(held, enchantInfinity) > 0 {
		return true
	}
	_, ok := p.inventory.arrowSlot()
	return ok
}

// heldEnchant is the level of an enchantment on a stack.
func heldEnchant(s ItemStack, id int16) int32 {
	var level int32
	enchantLevels(s, func(e, l int16) {
		if e == id {
			level = int32(l)
		}
	})
	return level
}

// releaseBow is letting go of a drawn bow, as BDS: too short a draw does nothing;
// else the arrow takes the draw's speed and the bow's enchantments, the bow wears, and one
// arrow goes, unless the shooter has Infinity or is in creative. An arrow a
// ProjectileLaunchEvent listener refuses costs nothing.
func (p *Player) releaseBow(held ItemStack, pulled int32) {
	pull := projectile.BowPull(pulled)
	if pull < projectile.BowMinPull || p.entity == nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	spec, ok := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	if !ok {
		return
	}
	infinity := heldEnchant(held, enchantInfinity) > 0
	creative := p.creative()
	slot, hasArrow := p.inventory.arrowSlot()
	if !hasArrow && !creative && !infinity {
		return
	}
	eyes, rot := p.EyePosition(), p.entity.Rotation()
	t := p.s.newProjectile(spec, spec.Start(eyes, rot), rot.Direction(), spec.Power*pull, p)
	t.critical = pull == 1
	if hasArrow {
		t.aux = arrowAux(p.inventory.arrowAt(slot))
	}
	t.power = heldEnchant(held, enchantPower)
	t.punch = float32(heldEnchant(held, enchantPunch)) * punchPerLevel
	if heldEnchant(held, enchantFlame) > 0 {
		t.setFlame()
	}
	switch {
	case creative:
		t.pickup = arrowPickupCreative
	case infinity:
		t.pickup = arrowPickupInfinity
	}
	if !t.launch(r) {
		p.sendHeld()
		return
	}
	// BDS's bow plays it at the weapon attach point.
	playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventBow, pos: p.AttachPos(AttachWeapon), extra: -1, entity: entityname.Player}, nil)
	if creative {
		return
	}
	p.hurtHeld(1)
	if !hasArrow || infinity {
		return
	}
	if slot < 0 {
		p.inventory.offhand[0].Count--
		if p.inventory.offhand[0].Count <= 0 {
			p.inventory.offhand[0] = ItemStack{}
		}
		p.sendOffhand()
		p.sendEquipment()
	} else {
		s := &p.inventory.main[slot]
		s.Count--
		if s.Count <= 0 {
			*s = ItemStack{}
		}
		p.sendSlot(slot)
	}
	p.flush()
}

// dispensedProjectile is the projectile item a dispenser shoots, "" for an item it does not.
func dispensedProjectile(item string) string {
	if id, ok := dispensedAs[item]; ok {
		return id
	}
	id := throwable(item)
	// Dispensed potions wait: this is not given the item's meta, the potion's ID.
	if id == nameEnderPearl || id == nameSplashPotion || id == nameLingeringPotion {
		return ""
	}
	return id
}

// dispensedAs is the projectile of the items a dispenser shoots but a hand does not throw.
var dispensedAs = map[string]string{
	nameArrow: nameArrow, itemname.FireCharge: entityname.SmallFireball, itemname.Trident: entityname.ThrownTrident,
}

// dispenseProjectile is a dispenser shooting what a dispenser shoots: from at, along its
// face and a little up, with what the item's definition says. A fire charge is a small fireball
// shot straight ahead, but for a small spread, with the ghast's shot as its sound. Who shot it is no one, so an
// arrow may be picked up. False if the item has no definition or a ProjectileLaunchEvent
// listener refused it, and then the dispenser keeps it.
func (s *Host) dispenseProjectile(r *world.Region, pos cube.Pos, at, dir mgl32.Vec3, it ItemStack) bool {
	id := dispensedProjectile(it.Name)
	spec, ok := s.projectileSpec(id, "")
	if !ok {
		return false
	}
	aim, sound := dir.Add(mgl32.Vec3{0, dispenseLift, 0}), int32(packet.LevelEventSoundLaunch)
	if it.Name == itemname.FireCharge {
		aim, sound = dir, packet.LevelEventSoundGhastFireball
		for n := range 3 {
			aim[n] += float32(rand.NormFloat64()) * dispenseChargeSpread //nolint:gosec // an aim, not a secret
		}
	}
	t := s.newProjectile(spec, at, aim, spec.Power, nil)
	if id == nameArrow {
		t.aux = arrowAux(it)
	}
	if id == entityname.ThrownTrident {
		t.carryTrident(it)
	}
	t.climate = eggClimate(it.Name)
	if !t.launch(r) {
		return false
	}
	levelEvent(r, pos, at, sound, dispenseProjectilePitch)
	if id == nameArrow || id == entityname.WindChargeProjectile || id == entityname.ThrownTrident {
		// As measured on BDS 1.26.70: snowballs, eggs and bottles make no click.
		playSound(r, pos, soundEvent{name: packet.SoundEventBlockClick, pos: at, extra: -1}, nil)
	}
	return true
}

// The projectile component's types live in actor/projectile.
type (
	// ProjectileSpec is what a kind of projectile does; see [projectile.Spec].
	ProjectileSpec = projectile.Spec
	// ExplodeSpec is a definition's minecraft:explode component.
	ExplodeSpec = projectile.ExplodeSpec
	// HitEffect is one effect a projectile gives what it hurts.
	HitEffect = projectile.HitEffect
	// CloudSpec is a definition's spawn_aoe_cloud on hit subcomponent.
	CloudSpec = projectile.CloudSpec
	// SpawnChanceSpec is a projectile's spawn_chance: the mobs a hit hatches.
	SpawnChanceSpec = projectile.SpawnChanceSpec
	// EnumEvent is an event run when a property of the projectile has a value.
	EnumEvent = projectile.EnumEvent
)

// ProjectileSpec is the spec of the entity type id's projectile, read from its definition,
// for SpawnProjectile; false if the type has none. Runs: anywhere.
func (s *Host) ProjectileSpec(id string) (ProjectileSpec, bool) { return s.projectileSpec(id, "") }

// projectileSpecKey names a spec in the Host's cache.
type projectileSpecKey struct{ id, group string }

// projectileSpec is the spec of a kind of projectile, read once. False if the kind has none.
func (s *Host) projectileSpec(id, group string) (ProjectileSpec, bool) {
	key := projectileSpecKey{id, group}
	if v, ok := s.projectileSpecs.Load(key); ok {
		spec, isSpec := v.(ProjectileSpec)
		return spec, isSpec
	}
	t, ok := s.reg.EntityTypes.ByName(id)
	if !ok {
		return ProjectileSpec{}, false
	}
	spec, err := projectile.Parse(id, group, t.Definition)
	if errors.Is(err, projectile.ErrNone) {
		// Not a projectile: remembered too, as isProjectile asks for every mob that loads.
		s.projectileSpecs.Store(key, nil)
		return ProjectileSpec{}, false
	}
	if err != nil {
		s.log.Warn("no projectile", "err", err)
		return ProjectileSpec{}, false
	}
	s.projectileSpecs.Store(key, spec)
	return spec, true
}
