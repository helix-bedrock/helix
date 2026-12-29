package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
)

// ItemSpawnEvent fires when an item is about to enter the world (a block's or a mob's drops, a
// container spilling, a fish caught...), before anyone sees it. Its stack, velocity and the rest
// may be changed. Cancelled, it never does, and the item is gone. A player's drop fires
// ItemDropEvent instead, and SpawnItem fires none. Runs: the region it spawns in.
type ItemSpawnEvent struct {
	Cancellable
	Item *ItemActor
	// Region is where it spawns and Pos where.
	Region *world.Region
	Pos    mgl32.Vec3
}

// OnItemSpawn listens to items entering the world.
func OnItemSpawn(s *Setup, fn func(e *ItemSpawnEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemSpawnEv, fn, p, opts...)
}

// ItemDespawnEvent fires when an item has lain for its lifetime and is about to vanish.
// Cancelled, it stays for another lifetime. Runs: the item's region.
type ItemDespawnEvent struct {
	Cancellable
	Item *ItemActor
	// Region is the item's region and Pos where it lies.
	Region *world.Region
	Pos    mgl32.Vec3
}

// OnItemDespawn listens to items vanishing of age.
func OnItemDespawn(s *Setup, fn func(e *ItemDespawnEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemDespawnEv, fn, p, opts...)
}

// ItemMergeEvent fires when one item is about to join another lying near it: Item goes into
// Target, whose stack takes its count. Cancelled, they stay apart until they next try.
// Runs: the items' region.
type ItemMergeEvent struct {
	Cancellable
	Item, Target *ItemActor
	// Region is the items' region and Pos where Target lies.
	Region *world.Region
	Pos    mgl32.Vec3
}

// OnItemMerge listens to items joining.
func OnItemMerge(s *Setup, fn func(e *ItemMergeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemMergeEv, fn, p, opts...)
}

// spawnAllowed fires the ItemSpawnEvent of the item from newItem spawning at pos in r: false if
// a listener refused it.
func (i *ItemActor) spawnAllowed(r *world.Region, pos mgl32.Vec3) bool {
	ev := &i.s.game.itemSpawnEv
	if !ev.Has() {
		return true
	}
	e := ItemSpawnEvent{Item: i, Region: r, Pos: pos}
	ev.fire(&e)
	return !e.Cancelled()
}

// despawnAllowed fires the item's ItemDespawnEvent: false if a listener kept it.
func (i *ItemActor) despawnAllowed(r *world.Region) bool {
	ev := &i.s.game.itemDespawnEv
	if !ev.Has() {
		return true
	}
	e := ItemDespawnEvent{Item: i, Region: r, Pos: i.entity.Position()}
	ev.fire(&e)
	return !e.Cancelled()
}

// mergeAllowed fires the ItemMergeEvent of gone joining keep: false if a listener kept them
// apart.
func (i *ItemActor) mergeAllowed(r *world.Region, gone, keep *ItemActor) bool {
	ev := &i.s.game.itemMergeEv
	if !ev.Has() {
		return true
	}
	e := ItemMergeEvent{Item: gone, Target: keep, Region: r, Pos: keep.entity.Position()}
	ev.fire(&e)
	return !e.Cancelled()
}

// Position is where the item is, or where it spawns while its ItemSpawnEvent runs. Runs: owner
// of its entity.
func (i *ItemActor) Position() mgl32.Vec3 {
	if i.entity == nil {
		return i.start
	}
	return i.entity.Position()
}

// Velocity is how fast the item moves, in blocks a tick. Runs: owner of its entity.
func (i *ItemActor) Velocity() mgl32.Vec3 { return i.body.Vel }

// SetVelocity sets how fast the item moves. Runs: owner of its entity.
func (i *ItemActor) SetVelocity(v mgl32.Vec3) { i.body.Vel = v }

// PickupDelay is how many more ticks pass before the item may be picked up, ItemNeverPickedUp for
// never. Runs: owner of its entity.
func (i *ItemActor) PickupDelay() int32 { return i.pickupDelay }

// SetPickupDelay sets how many ticks pass before the item may be picked up; ItemNeverPickedUp
// keeps it from ever being. Runs: owner of its entity.
func (i *ItemActor) SetPickupDelay(ticks int32) { i.pickupDelay = max(ticks, 0) }

// ItemNeverPickedUp is a pickup delay that never runs out.
const ItemNeverPickedUp int32 = itemNeverPickedUp

// Age is how many ticks the item has lain in the world. Runs: owner of its entity.
func (i *ItemActor) Age() int32 { return i.age }

// Remove takes the item out of the world. Runs: owner of its entity.
func (i *ItemActor) Remove() {
	if i.entity != nil && !i.taken {
		i.taken = true
		i.s.entityRemoved(i.entity, RemoveCommand)
		i.entity.Remove()
	}
}
