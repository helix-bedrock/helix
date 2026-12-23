package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// RemoveReason says why an entity left the world without dying (EntityRemoveEvent).
type RemoveReason uint8

// The reasons an entity leaves the world without dying, each from the engine path that takes
// it out.
const (
	// RemoveDespawned is the game's own despawn: a mob gone by its despawn rules (too far from
	// every player, minecraft:despawn, instant_despawn, a peaceful world) or after its own action (a creeper that
	// blew up), and an item, experience orb or stuck arrow whose lifetime ran out. An item fires
	// it only once its ItemDespawnEvent let it go.
	RemoveDespawned RemoveReason = iota
	// RemoveCommand is a command or a plugin taking it out: /remove, Mob.Remove,
	// ItemActor.Remove and Projectile.Remove.
	RemoveCommand
	// RemoveOutOfWorld is the void taking it (OnVoid's vanilla handling, below the dimension's
	// lowest block by the void depth). A player never leaves this way.
	RemoveOutOfWorld
	// RemoveTransformed is a mob turned into another (minecraft:transformation: a zombie
	// villager cured, a piglin zombified...); the new mob fires MobSpawnEvent.
	RemoveTransformed
	// RemoveCaptured is a mob a player scooped up in a bucket (an axolotl, a fish, a tadpole).
	RemoveCaptured
	// RemoveEnteredBlock is a mob that went into a block that keeps it: a bee into its hive or
	// nest.
	RemoveEnteredBlock
	// RemoveChangedDimension is a mob, dropped item or experience orb that went through a
	// portal: it is taken out here and made again from its saved data in the other
	// dimension.
	RemoveChangedDimension
)

// removeReasonNames are the reasons' names, in RemoveReason order.
var removeReasonNames = [...]string{"despawned", "command", "out_of_world", "transformed", "captured", "entered_block", "changed_dimension"}

// String is the reason's name, such as "despawned".
func (r RemoveReason) String() string {
	if int(r) < len(removeReasonNames) {
		return removeReasonNames[r]
	}
	return "unknown"
}

// EntityRemoveEvent fires once when an entity other than a player leaves the world without
// dying, as it is taken out: still in its region, with its position, though its owner may
// already have let go of its riders and leash. It never fires for a death (MobDeathEvent,
// VehicleDestroyEvent, HangingBreakEvent and the rest cover those), nor for an entity that
// ends by its own doing with its own event: an item picked up (ItemPickupEvent) or merged
// (ItemMergeEvent), an orb taken, a projectile that hit (ProjectileHitEvent), an explosive that
// went off. A chunk that unloads saves its entities rather than removing them, so it fires
// nothing. It cannot be cancelled: by the time it fires the removal has begun on every path
// (ItemDespawnEvent is the one that can keep an item). Runs: the entity's region.
type EntityRemoveEvent struct {
	// Entity is the entity leaving; Entity.Owner() is its kind (*Mob, *ItemActor,
	// *Projectile, *Boat...).
	Entity *world.Entity
	// Region is the entity's region and Pos where it is.
	Region *world.Region
	Pos    mgl32.Vec3
	// Reason is why it leaves.
	Reason RemoveReason
}

// OnEntityRemove listens to entities leaving the world without dying.
func OnEntityRemove(s *Setup, fn func(e *EntityRemoveEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.entityRemoveEv, fn, p, opts...)
}

// Where is the block the entity leaves from.
func (e *EntityRemoveEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// entityRemoved fires the EntityRemoveEvent of e leaving for why. Every non-death removal path
// calls it once, guarded by its kind's own gone flag; with no listener it builds nothing. Runs:
// the entity's region.
func (s *Host) entityRemoved(e *world.Entity, why RemoveReason) {
	if s == nil || s.game == nil || e == nil {
		return
	}
	ev := &s.game.entityRemoveEv
	if !ev.Has() {
		return
	}
	ev.fire(&EntityRemoveEvent{Entity: e, Region: e.Region(), Pos: e.Position(), Reason: why})
}
