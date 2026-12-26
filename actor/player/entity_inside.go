package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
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
	// Tester is what the mob's filters run with, about it and the other entity, nil for none.
	Tester func(other *world.Entity) definition.Tester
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
			m.wither.Spawn = 0
			return true
		}, SetItem: m.setItem, Metadata: m.metadata, Save: func() (chunk.Entity, bool) { return m.saveEntity(m.entity) }, Wear: m.wearItem,
		Tester: func(other *world.Entity) definition.Tester {
			if other == nil {
				return mob.InsideTesterOf(k, m.m, nil)
			}
			return mob.InsideTesterOf(k, m.m, actorOf(other))
		},
		Touch: func(r *world.Region, lo, hi mgl32.Vec3) {
			m.s.tickHazardsFrom(r, m, lo, hi, mgl32.Vec3{}, m.s.touching(r, lo, hi))
		},
	}
}

// HookInside is a fishing hook of HostInside.CastDown. Runs: its region.
type HookInside struct {
	// Look has the hook look for something to catch where it was cast and is what it caught, nil for nothing.
	Look func() Hookable
	// Retrieve reels it in with its catch, and Remove takes it away.
	Retrieve, Remove func()
}

// InsideStackID returns the network ID a client names st by, 0 for a key that opens nothing.
func InsideStackID(k inside.Key, st ItemStack) int32 {
	if !k.Valid() {
		return 0
	}
	return st.NetID
}

// ItemInside is the private state and steps of a dropped item, for tests in test/. Runs: its region.
type ItemInside struct {
	// NoClip reports whether its collision is off, while it rises out of closed-in blocks, and Resting whether it lies on
	// something.
	NoClip, Resting func() bool
	// Step is the part of its tick that moves it, from where it is with the speed it has now.
	Step func()
	// Thrower is who dropped it, behavior.NoID for nobody, and Fished whether a rod caught it.
	Thrower *behavior.ID
	Fished  *bool
	// Save is what a chunk saves of it, and Shown the packet that shows it to a client.
	Save  func() (chunk.Entity, bool)
	Shown func() (pk *packet.AddItemActor, ok bool)
}

// InsideItem returns the private state of i, or nil for a key that opens nothing.
func InsideItem(k inside.Key, i *ItemActor) *ItemInside {
	if !k.Valid() {
		return nil
	}
	return &ItemInside{
		NoClip: func() bool { return i.noClip }, Resting: func() bool { return i.onGround },
		Step: func() { i.next = thought{}; i.tick(i.entity) }, Thrower: &i.thrower, Fished: &i.fished,
		Save: func() (chunk.Entity, bool) { return i.saveEntity(i.entity) },
		Shown: func() (*packet.AddItemActor, bool) {
			pk, ok := i.addPacket(i.entity, ItemView{Stack: i.stack}).(*packet.AddItemActor)
			return pk, ok
		},
	}
}

// CommandBlockInside is the private state of a command block, for tests in test/. Runs: its region.
type CommandBlockInside struct {
	// Auto lets it run without power, and ConditionMet is what a conditional one last found of the block behind it.
	Auto, ConditionMet *bool
}

// InsideCommandBlock returns the private state of cb, or nil for a key that opens nothing.
func InsideCommandBlock(k inside.Key, cb *CommandBlock) *CommandBlockInside {
	if !k.Valid() {
		return nil
	}
	return &CommandBlockInside{Auto: &cb.auto, ConditionMet: &cb.conditionMet}
}

// LooseInside is the private state and steps of a thing that is no mob and falls or hangs: lit TNT, a falling block, a
// dropped item, an experience orb or a leash knot, for tests in test/. Runs: its region.
type LooseInside struct {
	// Gone reports whether it left the world or was taken.
	Gone func() bool
	// Step is one tick of it.
	Step func(r *world.Region)
	// Velocity is its speed in blocks a tick, nil for a knot.
	Velocity *mgl32.Vec3
}

// InsideLoose returns the private state of v, or nil for a key that opens nothing and for any other thing.
func InsideLoose(k inside.Key, v any) *LooseInside {
	if !k.Valid() {
		return nil
	}
	switch v := v.(type) {
	case *PrimedTNT:
		return &LooseInside{Gone: func() bool { return v.gone }, Velocity: &v.vel, Step: func(r *world.Region) { v.think(v.entity); v.move(r, v.entity) }}
	case *FallingBlock:
		return &LooseInside{Gone: func() bool { return v.gone }, Velocity: &v.vel, Step: func(r *world.Region) { v.think(v.entity); v.move(r, v.entity) }}
	case *ItemActor:
		return &LooseInside{Gone: func() bool { return v.taken }, Velocity: &v.vel, Step: func(*world.Region) { v.tick(v.entity) }}
	case *XPOrb:
		return &LooseInside{Gone: func() bool { return v.taken }, Velocity: &v.body.vel, Step: func(*world.Region) { v.tick(v.entity) }}
	case *LeashKnot:
		return &LooseInside{Gone: func() bool { return v.gone }, Step: func(*world.Region) { v.tick(v.entity) }}
	}
	return nil
}

// JukeboxInside is the private state of a jukebox, for tests in test/. Runs: its region.
type JukeboxInside struct {
	// Record is the disc in it, none for an empty one.
	Record func() ItemStack
	// Playing reports whether clients are told of its song, and Finished whether the song is over.
	Playing, Finished func() bool
	// SongTick is the part of its tick that plays the song.
	SongTick func()
}

// InsideJukebox returns the private state of the jukebox at pos, or nil for a key that opens nothing and for any other
// block. Runs: r's region.
func InsideJukebox(k inside.Key, r *world.Region, pos cube.Pos) *JukeboxInside {
	e, ok := slotBlockAt(r, pos).(*jukeboxEntity)
	if !ok || !k.Valid() {
		return nil
	}
	return &JukeboxInside{
		Record: func() ItemStack { return e.record }, Playing: func() bool { return e.handle != 0 },
		Finished: func() bool { return e.finished }, SongTick: func() { e.songTick(r, pos) },
	}
}

// ProjectileInside is the private state and steps of a projectile, for tests in test/.
type ProjectileInside struct {
	// FireTicks is how long it burns.
	FireTicks *int32
	// Start is where it was shot from.
	Start func() mgl32.Vec3
	// Power, Punch and Pierce are what its bow's enchantments of these names give it: Power's level, the push in
	// blocks a tick, and how many more entities it may fly through.
	Power, Pierce *int32
	Punch         *float32
	// Gone reports whether it left the world.
	Gone func() bool
	// Add puts one from HostInside.NewProjectile in w.
	Add func(w world.Place)
	// HitMob is its hit on a mob from the place at, and Fly the part of its tick that moves it and finds what it hits.
	// Runs: r's region.
	HitMob func(m *Mob, at mgl32.Vec3)
	Fly    func(r *world.Region)
	// Deflect is a hit of by that sends it off along dir. Runs: its region.
	Deflect func(dir mgl32.Vec3, by *Player)
	// TeleportOwner is what an ender pearl does to its thrower where it lands. Runs: r's region.
	TeleportOwner func(r *world.Region, at mgl32.Vec3)
}

// InsideProjectile returns the private state of t, or nil for a key that opens nothing.
func InsideProjectile(k inside.Key, t *Projectile) *ProjectileInside {
	if !k.Valid() {
		return nil
	}
	return &ProjectileInside{
		FireTicks: &t.fireTicks, Start: func() mgl32.Vec3 { return t.start }, Power: &t.power, Pierce: &t.pierce, Punch: &t.punch, Gone: func() bool { return t.gone }, Add: t.add, TeleportOwner: t.teleportOwner,
		Deflect: func(dir mgl32.Vec3, by *Player) { t.deflect(dir, by) }, HitMob: t.hitMob, Fly: func(r *world.Region) { t.fly(r, t.entity) },
	}
}
