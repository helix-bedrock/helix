package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// SpawnReason is why a mob enters the world.
type SpawnReason int

// The spawn reasons.
const (
	// SpawnNatural is the world's own spawning.
	SpawnNatural SpawnReason = iota
	// SpawnSpawner is a monster spawner's mob.
	SpawnSpawner
	// SpawnEgg is a spawn egg's: used on a block, or a baby from one used on its kind.
	SpawnEgg
	// SpawnBreeding is a baby born of its parents.
	SpawnBreeding
	// SpawnHatch is a chick from a thrown egg or a turtle from its egg.
	SpawnHatch
	// SpawnBeehive is a bee leaving its hive or nest.
	SpawnBeehive
	// SpawnBuilt is an iron or snow golem built from blocks.
	SpawnBuilt
	// SpawnBucket is a mob let out of a bucket.
	SpawnBucket
	// SpawnJockey is a rider a mob spawned with.
	SpawnJockey
	// SpawnStructure is a structure's mob, as its chunk is made.
	SpawnStructure
	// SpawnTransformed is what a mob turned into: a zombie villager cured, a pig struck by
	// lightning.
	SpawnTransformed
	// SpawnWarden is a warden a sculk shrieker summoned.
	SpawnWarden
	// SpawnSummoned is a mob another's definition summons or spawns: an evoker's vexes.
	SpawnSummoned
	// SpawnSplit is a smaller slime, magma cube or sulfur cube a dying one splits into.
	SpawnSplit
	// SpawnEffect is a slime Oozing or a silverfish Infested lets out.
	SpawnEffect
	// SpawnCommand is /summon's.
	SpawnCommand
	// SpawnInfested is a silverfish let out of a broken infested block.
	SpawnInfested
	// SpawnRaid is a raider of a wave.
	SpawnRaid
)

// MobSpawnEvent fires when a mob is about to enter the world, before anyone sees it, once its
// definition has made it what it spawns as (a calf, its health). Cancelled, it never does. The
// mob may be set up (a name, persistence, a target); it is not in the world yet, so its
// Dimension is nil. SpawnMob and SpawnMobEvent fire none, nor does a mob the peaceful difficulty keeps out or a
// saved mob loaded with its chunk. Runs: the region it spawns in.
type MobSpawnEvent struct {
	Cancellable
	Mob *Mob
	// Region is where it spawns and Pos where its feet will be.
	Region *world.Region
	Pos    mgl32.Vec3
	Reason SpawnReason
}

// OnMobSpawn listens to mobs spawning.
func OnMobSpawn(s *Setup, fn func(e *MobSpawnEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.mobSpawnEv, fn, p, opts...)
}

// leavesPeace reports that the world is peaceful and the mob one that it does not hold.
func (m *Mob) leavesPeace() bool {
	return m.s.Difficulty() == DifficultyPeaceful && mob.LeavesPeaceful(m.m.Type())
}

// spawnAllowed fires the MobSpawnEvent of the mob from newMob spawning in r for reason; false
// if a listener refused it or the world is peaceful and does not hold it.
func (o *Mob) spawnAllowed(r *world.Region, reason SpawnReason) bool {
	if o.leavesPeace() {
		return false
	}
	ev := &o.s.game.mobSpawnEv
	if !ev.Has() {
		return true
	}
	// Its definition runs first, as the natural spawner's mobs' does: the listener sees what it
	// spawns as (a calf, its health).
	o.m.Ready(r)
	e := MobSpawnEvent{Mob: o, Region: r, Pos: mglVec(o.m.Pos()), Reason: reason}
	ev.fire(&e)
	return !e.Cancelled()
}

// spawn puts the mob from newMob in r, or in the region that holds its chunk; false if it may not (spawnAllowed).
func (o *Mob) spawn(r *world.Region, reason SpawnReason) bool {
	if !o.admitted(r, reason) {
		return false
	}
	// Its components are read now, so those that bring riders (minecraft:addrider) have them
	// before the mob first thinks: a camel husk that sees no rider would send them away.
	o.m.Ready(r)
	if o.m.RidersWaiting() && o.enter(r) {
		o.m.SeatRiders()
		return true
	}
	o.add(r)
	return true
}

// spawnNow is spawn with the mob in r and shown at once, for one that rides or is ridden in the
// same tick; false too when r does not hold its chunk. Runs: owner of r.
func (o *Mob) spawnNow(r *world.Region, reason SpawnReason) bool {
	return o.admitted(r, reason) && o.enter(r)
}

// enter puts the mob in r and shows it at once; false when r does not hold its chunk. Runs: owner of r.
func (o *Mob) enter(r *world.Region) bool {
	pos, rot := o.start()
	e, ok := r.AddEntityNow(o.config(pos, rot))
	if !ok {
		return false
	}
	o.entity = e
	o.boxed()
	return true
}

// admitted readies the mob for its reason to spawn and asks whether it may (spawnAllowed).
func (o *Mob) admitted(r *world.Region, reason SpawnReason) bool {
	if reason.persists() {
		o.m.SetPersistent()
	}
	if reason == SpawnNatural {
		// BDS's zombie-family random spawn bonus (mob.AddSpawnBonus): given to the world's
		// own spawns only, not to loaded, summoned or egg-spawned mobs.
		o.m.AddSpawnBonus()
	}
	return o.spawnAllowed(r, reason)
}

// spawnMobFor is SpawnMob on r with the MobSpawnEvent of reason: false if the type has no
// definition or it may not spawn (spawnAllowed).
func (s *Host) spawnMobFor(r *world.Region, typ string, pos mgl32.Vec3, yaw float32, reason SpawnReason) (*Mob, bool) {
	o, ok := s.newMob(typ, pos, yaw, definition.InitSpawned, "")
	if !ok || !o.spawn(r, reason) {
		return nil, false
	}
	return o, true
}

// persists reports the spawn reasons whose mobs BDS makes persistent (never despawn) as they
// spawn: spawn eggs, breeding, hatching, buckets, structures, transformations, slime splits
// /summon and a silverfish let out of an infested block. Natural spawns persist only when their spawn rule says so; spawner, beehive,
// built, jockey, warden, summoned and effect mobs do not. A MobSpawnEvent listener sees the
// mark and may change it.
func (r SpawnReason) persists() bool {
	switch r {
	case SpawnEgg, SpawnBreeding, SpawnHatch, SpawnBucket, SpawnStructure, SpawnTransformed, SpawnSplit, SpawnCommand, SpawnInfested:
		return true
	}
	return false
}

// StructureMobFunc spawns a mob generation placed in a structure (a village's
// villagers and iron golem, an outpost's pillagers, a mansion's illagers) on the
// first tick of its chunk, and returns it; nil to spawn nothing. Replace it to
// change, move or drop structure mobs. Runs: owner of the region.
type StructureMobFunc func(s *Host, r *world.Region, m world.GeneratedMob) *Mob

// vanillaStructureMob spawns the mob as BDS's structure pieces do (1.26.60): with its spawn
// event and persistent, or as its template saved it (a bastion's piglins), only while the
// doMobSpawning game rule is on.
func vanillaStructureMob(s *Host, r *world.Region, m world.GeneratedMob) *Mob {
	if !s.naturalSpawning() {
		return nil
	}
	o, ok := s.generatedMob(m)
	if !ok {
		return nil
	}
	if m.Persistent {
		o.m.SetPersistent()
	}
	if !o.spawn(r, SpawnStructure) {
		return nil
	}
	return o
}

// generatedMob makes the mob a structure placed, not yet in the world: from its save when its
// template holds one, else new by its spawn event. False for a type the mob runtime does not run.
func (s *Host) generatedMob(m world.GeneratedMob) (*Mob, bool) {
	if m.Saved != nil {
		data, id := newStructureIDs(s, []map[string]any{m.Saved}, 0).entity(m.Saved)
		o, _, _, ok := s.restoreMob(chunk.Entity{ID: id, Data: data}, m.Identifier)
		return o, ok
	}
	method := definition.InitSpawned
	if m.Event != "" {
		method = definition.InitEvent
	}
	return s.newMob(m.Identifier, mgl32.Vec3{m.X, m.Y, m.Z}, m.Yaw, method, m.Event)
}

// spawnStructureMobs spawns the mobs the generator placed in the chunk at pos (and the End
// pillars' crystals), as the chunk is finished.
func (s *Host) spawnStructureMobs(r *world.Region, pos mcdb.ChunkPos) {
	for _, m := range r.GeneratedMobs(pos) {
		switch {
		case m.Source == world.SourceEndPillar:
			s.spawnPillarCrystal(r, m)
		case m.Identifier == entityname.Cushion:
			// An abandoned camp's cushions: no mob, so they need no mob system.
			s.SpawnCushion(r, mgl32.Vec3{m.X, m.Y, m.Z}, m.Yaw, uint8(m.Variant&0xf)) //nolint:gosec // masked to a colour
		case IsCartItem(m.Identifier):
			s.game.sys.StructureCart(s, r, m)
		case s.mobs != nil:
			s.game.sys.StructureMob(s, r, m)
		}
	}
}
