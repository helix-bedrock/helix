package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/nbtkey"
)

// Who shot a projectile, and who may pick it up once it is stuck, matching BDS 1.26.70. Its shooter is known by its
// unique ID, which is saved with it: after a restart, or when the player left and came back, it is still theirs.

const (
	// arrowGroupMob and arrowGroupMobCrossbow are the parts of the arrow's definition a mob's bow and crossbow give it.
	arrowGroupMob         = "minecraft:mob_arrow"
	arrowGroupMobCrossbow = "minecraft:mob_crossbow_arrow"

	// projectileKeyPower, projectileKeyPunch and projectileKeyFlame are the levels of an arrow's enchantments, as bytes
	// (Punch as the whole part of its push); projectileKeyInfinity is not 0 for one shot with Infinity.
	projectileKeyPower    = "enchantPower"
	projectileKeyPunch    = "enchantPunch"
	projectileKeyFlame    = "enchantFlame"
	projectileKeyInfinity = "enchantInfinity"
	// tridentKeySlot is the inventory slot a trident was thrown from, tridentNoSlot for none.
	tridentKeySlot = "favoredSlot"
	tridentNoSlot  = int32(-1)
)

// arrowGroup is the part of the arrow's definition that an arrow the mob shoots takes.
func (m *Mob) arrowGroup() string {
	if m.items.stacks[mob.EquipMainhand].Name == itemname.Crossbow {
		return arrowGroupMobCrossbow
	}
	return arrowGroupMob
}

// shotBy is the unique ID of the player or mob that shot it, NoID for none. Runs: its region.
func (t *Projectile) shotBy() behavior.ID {
	switch {
	case t.owner != nil:
		return behavior.ID(t.owner.uniqueID)
	case t.shooter != nil:
		return t.shooter.m.ID()
	}
	return t.ownerID
}

// ownerOnline is the online player that shot it, in any world, nil for none. Runs: its region.
func (t *Projectile) ownerOnline() *Player {
	if t.owner != nil && !t.owner.left.Load() {
		return t.owner
	}
	id := t.shotBy()
	if id == behavior.NoID || t.shooter != nil || t.s.global == nil {
		return nil
	}
	for _, p := range t.s.global.online() {
		if behavior.ID(p.uniqueID) == id && !p.left.Load() {
			return p
		}
	}
	return nil
}

// findOwner looks for who shot it, when that is only known by its ID or left the server since: a player that is
// online, or a mob in r. Who left stays its owner while they are away. Runs: its region.
func (t *Projectile) findOwner(r *world.Region) {
	if t.shooter != nil || t.owner != nil && !t.owner.left.Load() {
		return
	}
	if p := t.ownerOnline(); p != nil {
		t.owner = p
		return
	}
	if t.owner == nil {
		if m, ok := t.s.entityByID(r, t.ownerID).(*Mob); ok && !m.gone {
			t.shooter = m
		}
	}
}

// mayPickUp reports whether p may take it once it is stuck or comes back: nobody takes what a mob shot, and a
// trident with Loyalty is only its owner's while they are online.
func (t *Projectile) mayPickUp(p *Player) bool {
	if t.fromMob || p.dead() || p.spectating() || p.noPickup {
		return false
	}
	if t.trident == nil || t.trident.loyalty <= 0 {
		return true
	}
	owner := t.ownerOnline()
	return owner == nil || owner == p
}

// staysStuck reports whether it never goes away by itself while stuck: a trident no mob threw.
func (t *Projectile) staysStuck() bool { return t.spec.ID == entityname.ThrownTrident && !t.fromMob }

// saveOwner writes who shot it, who may pick it up and an arrow's enchantments.
func (t *Projectile) saveOwner(data map[string]any) {
	id := int64(t.shotBy())
	data[ownerIDTag], data[mobKeyOwner] = id, id
	data[projectileKeyPlayer] = nbtnum.Bool(!t.fromMob)
	data[projectileKeyCreative] = nbtnum.Bool(t.pickup == arrowPickupCreative)
	groups := []any{groupAdded + t.spec.ID}
	if t.spec.Group != "" {
		groups = append(groups, groupAdded+t.spec.Group)
	}
	data[KeyDefinitions] = groups
	if t.spec.ID != nameArrow {
		return
	}
	data[projectileKeyPower] = uint8(t.power) //nolint:gosec // enchantment levels are small
	data[projectileKeyPunch] = uint8(t.punch)
	data[projectileKeyFlame] = nbtnum.Bool(t.flame)
	data[projectileKeyInfinity] = nbtnum.Bool(t.pickup == arrowPickupInfinity)
}

// loadOwner reads what saveOwner wrote. A save without an owner's ID is Helix's old one, whose byte for who may
// pick it up said something else: anyone may.
func (t *Projectile) loadOwner(data map[string]any) {
	t.ownerID = behavior.NoID
	id, known := data[ownerIDTag].(int64)
	if known {
		t.ownerID = behavior.ID(id)
		player, _ := data[projectileKeyPlayer].(uint8)
		t.fromMob = player == 0
	}
	if on, _ := data[projectileKeyInfinity].(uint8); on != 0 {
		t.pickup = arrowPickupInfinity
	}
	if on, _ := data[projectileKeyCreative].(uint8); on != 0 {
		t.pickup = arrowPickupCreative
	}
	if t.spec.ID != nameArrow {
		return
	}
	power, _ := data[projectileKeyPower].(uint8)
	punch, _ := data[projectileKeyPunch].(uint8)
	flame, _ := data[projectileKeyFlame].(uint8)
	t.power, t.punch = int32(power), float32(punch)*punchPerLevel
	if flame != 0 {
		t.setFlame()
	}
}

// setFlame is an arrow from a Flame bow: it starts burning.
func (t *Projectile) setFlame() { t.flame, t.fireTicks = true, flameArrowTicks }

// savedArrowGroup is the part of the arrow's definition a saved arrow has; without a list of them it is a player's.
func savedArrowGroup(data map[string]any) string {
	groups, ok := data[KeyDefinitions].([]any)
	if !ok {
		return arrowGroupPlayer
	}
	group := ""
	for _, g := range groups {
		switch name, _ := g.(string); name {
		case groupAdded + arrowGroupPlayer, groupAdded + arrowGroupCrossbow, groupAdded + arrowGroupMob, groupAdded + arrowGroupMobCrossbow:
			group = name[len(groupAdded):]
		}
	}
	return group
}

// savedStuck reports whether a saved projectile lies in a block: BDS keeps the last block one was stuck in when it
// flies again, and tells by OnGround.
func savedStuck(data map[string]any) bool {
	on, has := data[nbtkey.OnGround].(uint8)
	return !has || on != 0
}

// giveTrident gives p the trident that came back: into the slot it was thrown from when that is empty, else as any
// item. It returns what found no room.
func (p *Player) giveTrident(it ItemStack, slot int32) ItemStack {
	if slot < 0 || int(slot) >= len(p.inventory.main) || !p.inventory.main[slot].Empty() {
		return p.Give(it)
	}
	if p.entity != nil {
		p.entity.ItemsMoved()
	}
	p.inventory.main[slot] = it
	p.sendSlot(int(slot))
	p.syncStorage()
	p.sendEquipment()
	p.flush()
	return ItemStack{}
}
