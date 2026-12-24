package player

import (
	"maps"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// The ominous item spawner, as BDS 1.26.70 (helix-memory research note "trial spawner"):
// the entity an ominous trial spawner puts over a player, holding one item of its drop table.
// The item is sent as its NBT in synced slot 16 (a compound) and the ticks left in synced slot
// 17 (an int), so the client draws the item and its particles itself; no actor flags are set
// and it never despawns. Its lifetime is 60 to 120 ticks, and sound 521 (spawn_item_begin)
// plays where it appears; at 35 left it plays about_to_spawn_item, at 0 it lets the item go and is removed: a
// projectile item (an arrow, a thrown item, a charge) is shot straight down at its own power,
// anything else drops as one item at rest with no pick-up delay, then spawn_item plays. It is
// saved with ticks_before_removal and item.
//
// Not checked against BDS: its width and height.

// Ominous item spawner values.
const (
	// ominousSpawnerMinLife and ominousSpawnerLifeSpread give its lifetime: 60 plus up to 60 ticks.
	ominousSpawnerMinLife    = 60
	ominousSpawnerLifeSpread = 61
	// ominousSpawnerWarnTicks is the ticks left when the about-to-release sound plays.
	ominousSpawnerWarnTicks = 35
	// ominousSpawnerSize is its width and height, in blocks. Not checked against BDS.
	ominousSpawnerSize = 0.25
	// ominousKeyTicks is the saved ticks left before it lets the item go.
	ominousKeyTicks = "ticks_before_removal"
	// ominousDataItem is the synced slot holding the item's NBT, slot 16.
	ominousDataItem = protocol.EntityDataKeyDisplayBlockState
	// ominousDataTicks is the synced slot holding the ticks left, slot 17.
	ominousDataTicks = protocol.EntityDataKeyDisplayOffset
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
	// saved is the data it was loaded with, written back for the fields not run here.
	saved map[string]any
}

// Entity returns its entity.
func (o *OminousItemSpawner) Entity() *world.Entity { return o.entity }

// Item returns the item it carries.
func (o *OminousItemSpawner) Item() ItemStack { return o.item }

// spawnOminousItemSpawner adds an item spawner at pos carrying item, with its creation
// sound. Runs: owner of r.
func (s *Host) spawnOminousItemSpawner(r *world.Region, pos mgl32.Vec3, item ItemStack) {
	o := &OminousItemSpawner{s: s, item: item, life: ominousSpawnerMinLife + rand.Int32N(ominousSpawnerLifeSpread)} //nolint:gosec // gameplay randomness
	uid := s.newUniqueID()
	o.entity = r.NewEntity(o.config(uid, pos))
	r.Add(o.entity)
	playSound(r, world.BlockAt(pos), soundEvent{name: packet.SoundEventOminousItemSpawnerSpawnItemBegin, pos: pos, extra: -1}, nil)
}

// config is its entity.
func (o *OminousItemSpawner) config(uid int64, pos mgl32.Vec3) world.EntityConfig {
	return world.EntityConfig{
		UniqueID: uid, RuntimeID: o.s.runtimeIDs.Add(1), Pos: pos,
		Owner: o, Spawn: o.spawnPackets, Move: o.movePacket, Input: o.tick, Save: o.save,
	}
}

// loadOminousItemSpawner brings a saved item spawner back with its item and ticks left.
func (s *Host) loadOminousItemSpawner(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	held, okItem := saved.Data[nbtkey.Item].(map[string]any)
	if !ok || !okItem || len(pos) != 3 {
		return false
	}
	o := &OminousItemSpawner{s: s, item: item.FromNBT(held), saved: saved.Data}
	o.life, _ = saved.Data[ominousKeyTicks].(int32)
	if o.item.Empty() {
		return false
	}
	o.entity = r.AddLoadedEntity(at, o.config(saved.ID, mgl32.Vec3{pos[0], pos[1], pos[2]}))
	return o.entity != nil
}

// spawnPackets show it to a player, with its item and ticks left in its synced data.
func (o *OminousItemSpawner) spawnPackets(e *world.Entity) []packet.Packet {
	m := actorDefaults()
	m[protocol.EntityDataKeyWidth] = float32(ominousSpawnerSize)
	m[protocol.EntityDataKeyHeight] = float32(ominousSpawnerSize)
	m[ominousDataItem] = o.item.NBT(0, false)
	m[ominousDataTicks] = o.life
	return []packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: entityname.OminousItemSpawner,
		Position: e.Position(), EntityMetadata: m,
	}}
}

// movePacket is its position; it never moves.
func (o *OminousItemSpawner) movePacket(e *world.Entity) packet.Packet {
	return &packet.MoveActorAbsolute{EntityRuntimeID: e.RuntimeID(), Position: e.Position()}
}

// save saves it as BDS does, a plain actor with its ticks left and its item.
func (o *OminousItemSpawner) save(e *world.Entity) (chunk.Entity, bool) {
	if o.item.Empty() {
		return chunk.Entity{}, false
	}
	data := maps.Clone(o.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos := e.Position()
	data[nbtkey.Identifier] = entityname.OminousItemSpawner
	data[nbtkey.UniqueID] = e.UniqueID()
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Rotation] = []float32{0, 0}
	data[nbtkey.Motion] = []float32{0, 0, 0}
	data[ominousKeyTicks] = o.life
	data[nbtkey.Item] = o.item.NBT(0, false)
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// tick counts its life down, warns at 35 ticks left and lets the item go at the end.
func (o *OminousItemSpawner) tick(e *world.Entity) {
	r := e.Region()
	if r == nil {
		return
	}
	o.life--
	e.Send(actorData(e.RuntimeID(), protocol.EntityMetadata{ominousDataTicks: o.life}))
	pos := e.Position()
	if o.life == ominousSpawnerWarnTicks {
		playSound(r, world.BlockAt(pos), soundEvent{name: packet.SoundEventOminousItemSpawnerAboutToSpawnItem, pos: pos, extra: -1}, nil)
	}
	if o.life > 0 {
		return
	}
	o.release(r, pos)
	playSound(r, world.BlockAt(pos), soundEvent{name: packet.SoundEventOminiousItemSpawnerSpawnItem, pos: pos, extra: -1}, nil)
	o.item = ItemStack{}
	e.Remove()
}

// release lets the item go at pos: one projectile shot straight down at its own power and
// base uncertainty when
// the item makes one, else one item at rest with no pick-up delay.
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
		// Its own base uncertainty, with no cut for the difficulty (BDS 1.26.70).
		t.vel = projectile.Aim(down, spec.Power, spec.UncertaintyBase)
		t.rot = projectile.Facing(t.vel)
		if id == nameArrow {
			t.aux = arrowAux(o.item)
		}
		t.potion = o.item.Meta
		if t.launch(r) {
			return
		}
	}
	one := o.item
	one.Count = 1
	s.spawnItemFor(r, one, pos, mgl32.Vec3{}, 0, 0)
}
