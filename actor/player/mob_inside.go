package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/chunk"
)

// MobInside is the private state and steps of one mob in the world, for tests in test/.
type MobInside struct {
	// Brain is the mob as actor/mob runs it.
	Brain *mob.Mob
	// Gone reports whether the mob left the world; a mob that is dying has not.
	Gone func() bool
	// Worn is what it has in an equipment slot (mob.EquipHead and so on).
	Worn func(slot int) ItemStack
	// SetInventorySlot puts st in a slot of the mob's own inventory.
	SetInventorySlot func(slot int, st ItemStack)
	// Apply is the start of its tick, which reads what its components and the world ask of it.
	Apply func()
	// EndWitherSpawn ends the time a new wither only grows in; false for any other mob and before its first tick.
	EndWitherSpawn func() bool
	// SetItem puts st in a slot of what it wears and holds, and shows it.
	SetItem func(slot int, st ItemStack)
	// ClientDriven reports whether the player's client moves it, sitting on it.
	ClientDriven func(p *Player) bool
	// Metadata is what clients are told of it, and Save what a chunk saves of it.
	Metadata func() protocol.EntityMetadata
	Save     func() (chunk.Entity, bool)
	// Wear puts st in an equipment slot of the mob in the world, with its sound.
	Wear func(slot int, st ItemStack)
	// Touch is what fire and the blocks in a box do to the mob, and it to them, as in its tick.
	Touch func(r *world.Region, lo, hi mgl32.Vec3)
	// EnchantArrow gives an arrow the enchantments of the bow it holds, and PushWithWeapon is the push of its
	// weapon's Knockback on a player.
	EnchantArrow   func(t *Projectile)
	PushWithWeapon func(p *Player)
	// LeaveVillage tells its village that the player by killed it, nil for none.
	LeaveVillage func(r *world.Region, by *Player)
}

// InsideMob returns the private state of m, or nil for a key that opens nothing.
func InsideMob(k inside.Key, m *Mob) *MobInside {
	if !k.Valid() {
		return nil
	}
	return &MobInside{
		Brain: m.m, Gone: func() bool { return m.gone },
		Worn: func(slot int) ItemStack { return m.items.stacks[slot] }, LeaveVillage: m.leaveVillage, EnchantArrow: m.enchantArrow, PushWithWeapon: func(p *Player) { m.weaponKnockback(p) },
		SetInventorySlot: func(slot int, st ItemStack) { m.m.SetInventorySlot(slot, mobItem(st)) }, ClientDriven: m.clientDriven,
		Apply: func() { m.apply(m.entity) }, EndWitherSpawn: func() bool {
			if m.wither == nil {
				return false
			}
			m.wither.spawn = 0
			return true
		}, SetItem: m.setItem, Metadata: m.metadata, Save: func() (chunk.Entity, bool) { return m.saveEntity(m.entity) }, Wear: m.wearItem,
		Touch: func(r *world.Region, lo, hi mgl32.Vec3) {
			m.s.tickHazardsFrom(r, m, lo, hi, mgl32.Vec3{}, m.s.touching(r, lo, hi))
		},
	}
}
