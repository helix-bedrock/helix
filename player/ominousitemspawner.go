package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
)

// The ominous item spawner: the entity an ominous trial spawner puts over a player, holding
// one item of its drop table. It waits its lifetime (60 to 120 ticks, BDS 1.26.70), then lets
// the item go: a projectile item (an arrow, a lingering potion, a fire charge, a wind charge)
// is shot straight down, anything else drops at rest. On creation it plays its spawn sound
// and the trial spawner's spawning particles (data 1).
//
// Not checked against BDS: how the client is shown the carried item, how the item is let go
// (direction, speed, sound), and saving: it is not saved here, so one whose chunk unloads is
// gone.

// Ominous item spawner values.
const (
	// ominousSpawnerMinLife and ominousSpawnerLifeSpread give its lifetime: 60 plus up to 60 ticks.
	ominousSpawnerMinLife    = 60
	ominousSpawnerLifeSpread = 61
	// ominousSpawnerSize is its width and height, in blocks. Not checked against BDS.
	ominousSpawnerSize = 0.25
)

// OminousItemSpawner is an ominous item spawner entity. Runs: owner of its entity.
type OminousItemSpawner struct {
	// s is the server.
	s *Host
	// entity is its entity.
	entity *world.Entity
	// item is what it lets go.
	item ItemStack
	// life is the ticks left until it lets go.
	life int32
}

// Entity returns its entity.
func (o *OminousItemSpawner) Entity() *world.Entity { return o.entity }

// Item returns the item it carries.
func (o *OminousItemSpawner) Item() ItemStack { return o.item }

// spawnOminousItemSpawner adds an item spawner at pos carrying item, with its creation
// sound and particles. Runs: owner of r.
func (s *Host) spawnOminousItemSpawner(r *world.Region, pos mgl32.Vec3, item ItemStack) {
	o := &OminousItemSpawner{s: s, item: item, life: ominousSpawnerMinLife + rand.Int32N(ominousSpawnerLifeSpread)} //nolint:gosec // gameplay randomness
	uid := itemUniqueIDBase | rand.Int64N(itemUniqueIDBase)                                                         //nolint:gosec // an entity ID, not a secret
	o.entity = r.Dimension().NewEntity(world.EntityConfig{
		UniqueID: uid, RuntimeID: s.runtimeIDs.Add(1), Pos: pos,
		Owner: o, Spawn: o.spawnPackets, Move: o.movePacket, Input: o.tick, Save: o.save,
	})
	r.Dimension().Add(o.entity)
	at := world.BlockAt(pos)
	playSound(r, at, soundEvent{name: packet.SoundEventOminousItemSpawnerSpawnItemBegin, pos: pos, extra: -1}, nil)
	levelEvent(r, at, pos, packet.LevelEventParticlesTrialSpawnerSpawning, 1)
}

// spawnPackets show it to a player.
func (o *OminousItemSpawner) spawnPackets(e *world.Entity) []packet.Packet {
	m := actorDefaults()
	m[protocol.EntityDataKeyWidth] = float32(ominousSpawnerSize)
	m[protocol.EntityDataKeyHeight] = float32(ominousSpawnerSize)
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: entityname.OminousItemSpawner,
		Position: e.Position(), EntityMetadata: m,
	}}
}

// movePacket is its position; it never moves.
func (o *OminousItemSpawner) movePacket(e *world.Entity) packet.Packet {
	return &packet.MoveActorAbsolute{EntityRuntimeID: e.RuntimeID(), Position: e.Position()}
}

// save keeps it out of the save.
func (o *OminousItemSpawner) save(*world.Entity) (chunk.Entity, bool) { return chunk.Entity{}, false }

// tick counts its life down and lets the item go at the end.
func (o *OminousItemSpawner) tick(e *world.Entity) {
	r := e.Region()
	if r == nil {
		return
	}
	if o.life--; o.life > 0 {
		return
	}
	o.release(r, e.Position())
	e.Remove()
}

// release lets the item go at pos: shot down when it is a projectile, else dropped.
func (o *OminousItemSpawner) release(r *world.Region, pos mgl32.Vec3) {
	s := o.s
	id := ""
	switch o.item.Name {
	case nameArrow:
		id = nameArrow
	case itemname.FireCharge:
		id = entityname.SmallFireball
	default:
		id = throwable(o.item.Name)
	}
	if spec, ok := s.projectileSpec(id, ""); ok && id != "" {
		down := mgl32.Vec3{0, -1, 0}
		t := s.newProjectile(spec, pos, down, spec.Power, nil)
		if id == nameArrow {
			t.aux = arrowAux(o.item)
		}
		t.potion = o.item.Meta
		if t.launch(r) {
			return
		}
	}
	s.spawnItemFor(r, o.item, pos, mgl32.Vec3{}, dropPickupDelay, 0)
}
