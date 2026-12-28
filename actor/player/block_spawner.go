package player

import (
	"maps"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob/npc"
	"github.com/helix-bedrock/helix/block/spawner"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Monster spawners and spawn eggs, as BDS 1.26.60.
//
// The spawner is BDS's BaseMobSpawner (constructor, tick,
// load, save, delay). Each tick of its chunk:
//
//   - Nothing happens unless a player who is not a spectator, one in creative
//     included (measured on 1.26.70), is within RequiredPlayerRange of the block's centre (a negative range
//     reaches everywhere), measured to the player's position (its eyes, as BDS keeps it),
//     and the spawner has a mob (EntityIdentifier not empty).
//   - Delay counts down. At 0 it tries SpawnCount times: a spot (x + (r1-r2)*SpawnRange +
//     0.5, y + randInt(3) - 1, z + (r3-r4)*SpawnRange + 0.5) whose block is free and whose
//     block distance (|dx|+|dy|+|dz|) from the spawner is at most SpawnRange. When
//     MaxNearbyEntities mobs of the type are already in the box SpawnRange*2 to the sides
//     and 4 up and down of the spawner, the spawner only resets its delay. Else the mob is
//     made with its natural spawn and surface flags, which
//     runs its own spawn check (spawn.CheckSpawnRules: monsters need block light 0 and
//     darkness, animals a walkable spot, as for natural spawning), added, and shown with
//     LevelEvent 2004 at the spawner (data: ceil(width) + ceil(height)<<8).
//   - After a spawn, or when the box was full, the delay resets (MinSpawnDelay plus
//     randInt(MaxSpawnDelay-MinSpawnDelay)) and BlockEvent 1 tells clients.
//
// A spawn egg used on a spawner sets its mob in any game mode, sends the block entity and uses up one
// egg outside creative. Elsewhere it spawns its mob on the clicked face, turned toward the
// player.
//
// Not done: SpawnPotentials and SpawnData's properties are kept in the save but not used
// (the spawner always makes EntityIdentifier), the client's spinning (Spin is the client's
// to draw), the half-block raise on fences, a check BDS makes through a Level shared pointer
// whose meaning is unknown, and the spot's block test, which BDS
// makes from two BlockType property bits Helix does not have: here a spot is free unless
// its block is solid-blocking.

// BaseMobSpawner's defaults (constructor).
const (
	spawnerDelay        = 20
	spawnerMinDelay     = 200
	spawnerMaxDelay     = 800
	spawnerCount        = 4
	spawnerMaxNearby    = 6
	spawnerPlayerRange  = 16
	spawnerSpawnRange   = 4
	spawnerHeightRange  = 4
	spawnerDisplayW     = 0.8
	spawnerDisplayH     = 1.8
	spawnerDisplayScale = 1
	// blockEventSpawnerDelay is the BlockEvent a delay reset sends.
	blockEventSpawnerDelay = 1
)

// MobSpawner is a monster spawner's block entity. Runs: owner of its chunk.
type MobSpawner struct {
	s     *Host
	chunk world.ChunkHandle
	// The saved fields, by their BDS names.
	delay, minDelay, maxDelay, count, maxNearby, playerRange, spawnRange int32
	entity                                                               string
	width, height, scale                                                 float32
	// saved is the data it was loaded with, written back for the fields not run here.
	saved map[string]any
}

func (s *Host) newSpawner() *MobSpawner {
	return &MobSpawner{
		s: s, delay: spawnerDelay, minDelay: spawnerMinDelay, maxDelay: spawnerMaxDelay, count: spawnerCount,
		maxNearby: spawnerMaxNearby, playerRange: spawnerPlayerRange, spawnRange: spawnerSpawnRange,
		width: spawnerDisplayW, height: spawnerDisplayH, scale: spawnerDisplayScale,
	}
}

// The keys of a saved mob spawner.
const (
	// spawnerKeyEntityIdentifier is the type it makes, empty for none.
	spawnerKeyEntityIdentifier = "EntityIdentifier"
	// spawnerKeyDelay is the ticks to the next try (TAG_Short, as the six below).
	spawnerKeyDelay = "Delay"
	// spawnerKeyMinSpawnDelay is the least ticks between two tries.
	spawnerKeyMinSpawnDelay = "MinSpawnDelay"
	// spawnerKeyMaxSpawnDelay is the most ticks between two tries.
	spawnerKeyMaxSpawnDelay = "MaxSpawnDelay"
	// spawnerKeySpawnCount is how many it makes in one try.
	spawnerKeySpawnCount = "SpawnCount"
	// spawnerKeyMaxNearbyEntities is how many may be near before it stops.
	spawnerKeyMaxNearbyEntities = "MaxNearbyEntities"
	// spawnerKeyRequiredPlayerRange is how near a player must be, in blocks.
	spawnerKeyRequiredPlayerRange = "RequiredPlayerRange"
	// spawnerKeySpawnRange is how far from it they appear, in blocks.
	spawnerKeySpawnRange = "SpawnRange"
	// spawnerKeyDisplayEntityWidth is the width of the mob drawn inside (TAG_Float).
	spawnerKeyDisplayEntityWidth = "DisplayEntityWidth"
	// spawnerKeyDisplayEntityHeight is the height of the mob drawn inside (TAG_Float).
	spawnerKeyDisplayEntityHeight = "DisplayEntityHeight"
	// spawnerKeyDisplayEntityScale is the scale of the mob drawn inside (TAG_Float).
	spawnerKeyDisplayEntityScale = "DisplayEntityScale"
)

// loadSpawner reads a spawner as BDS does; a missing field keeps its default.
func (s *Host) loadSpawner(saved map[string]any) *MobSpawner {
	m := s.newSpawner()
	m.saved = maps.Clone(saved)
	short := func(key string, dst *int32) {
		if v, ok := saved[key].(int16); ok {
			*dst = int32(v)
		}
	}
	short(spawnerKeyDelay, &m.delay)
	short(spawnerKeyMinSpawnDelay, &m.minDelay)
	short(spawnerKeyMaxSpawnDelay, &m.maxDelay)
	short(spawnerKeySpawnCount, &m.count)
	short(spawnerKeyMaxNearbyEntities, &m.maxNearby)
	short(spawnerKeyRequiredPlayerRange, &m.playerRange)
	short(spawnerKeySpawnRange, &m.spawnRange)
	f := func(key string, dst *float32) {
		if v, ok := saved[key].(float32); ok {
			*dst = v
		}
	}
	f(spawnerKeyDisplayEntityWidth, &m.width)
	f(spawnerKeyDisplayEntityHeight, &m.height)
	f(spawnerKeyDisplayEntityScale, &m.scale)
	m.entity, _ = saved[spawnerKeyEntityIdentifier].(string)
	return m
}

// Entity returns the type the spawner makes, "" for none.
func (m *MobSpawner) Entity() string { return m.entity }

// SetEntity sets the type the spawner makes and shows it to the players who have its chunk,
// as BDS. Runs: owner of its chunk.
func (m *MobSpawner) SetEntity(r *world.Region, pos cube.Pos, typ string) {
	m.entity = typ
	r.SendBlockEntity(pos)
}

// BindBlockEntity keeps the chunk handle for saves.
func (m *MobSpawner) BindBlockEntity(h world.ChunkHandle) { m.chunk = h }

// SaveData is the spawner as BDS writes it, with the block entity fields.
func (m *MobSpawner) SaveData(pos cube.Pos) map[string]any {
	data := maps.Clone(m.saved)
	if data == nil {
		data = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	data[nbtkey.ID] = nbtkey.BlockEntityMobSpawner
	data[nbtkey.X], data[nbtkey.Y], data[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	data[spawnerKeyEntityIdentifier] = m.entity
	data[spawnerKeyDelay] = int16(m.delay)                     //nolint:gosec // BDS saves shorts
	data[spawnerKeyMinSpawnDelay] = int16(m.minDelay)          //nolint:gosec // BDS saves shorts
	data[spawnerKeyMaxSpawnDelay] = int16(m.maxDelay)          //nolint:gosec // BDS saves shorts
	data[spawnerKeySpawnCount] = int16(m.count)                //nolint:gosec // BDS saves shorts
	data[spawnerKeyMaxNearbyEntities] = int16(m.maxNearby)     //nolint:gosec // BDS saves shorts
	data[spawnerKeyRequiredPlayerRange] = int16(m.playerRange) //nolint:gosec // BDS saves shorts
	data[spawnerKeySpawnRange] = int16(m.spawnRange)           //nolint:gosec // BDS saves shorts
	data[spawnerKeyDisplayEntityWidth] = m.width
	data[spawnerKeyDisplayEntityHeight] = m.height
	data[spawnerKeyDisplayEntityScale] = m.scale
	return data
}

// NetworkData is what the client gets: the same, so it draws the mob inside.
func (m *MobSpawner) NetworkData(pos cube.Pos) map[string]any { return m.SaveData(pos) }

// TickBlockEntity matches BDS.
func (m *MobSpawner) TickBlockEntity(r *world.Region, pos cube.Pos) {
	if m.entity == "" || !m.playerNear(r, pos) {
		return
	}
	if m.delay > 0 {
		m.delay--
		return
	}
	if m.delay == -1 {
		m.resetDelay(r, pos)
		return
	}
	spawned := false
	for range m.count {
		at, ok := m.spot(r, pos)
		if !ok {
			continue
		}
		if m.nearbyCount(r, pos) >= m.maxNearby {
			m.resetDelay(r, pos)
			return
		}
		if m.spawnAt(r, pos, at) {
			spawned = true
		}
	}
	if spawned {
		m.resetDelay(r, pos)
	}
}

// playerNear is BDS's player search: a player who is no spectator within range of the
// block's centre.
func (m *MobSpawner) playerNear(r *world.Region, pos cube.Pos) bool {
	centre := blockVec(pos).Add(mgl32.Vec3{0.5, 0.5, 0.5})
	limit := float32(math.MaxFloat32)
	if m.playerRange >= 0 {
		limit = float32(m.playerRange) * float32(m.playerRange)
	}
	sc := m.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntities(sc.list)
	for _, e := range sc.list {
		p, ok := e.Owner().(*Player)
		if !ok || p.entity == nil || p.dead() || p.spectating() {
			continue
		}
		if e.Position().Sub(centre).LenSqr() < limit {
			return true
		}
	}
	return false
}

// spot draws one spawn spot, false when its block is taken or it is too far by blocks.
func (m *MobSpawner) spot(r *world.Region, pos cube.Pos) (mgl32.Vec3, bool) {
	rng := float32(m.spawnRange)
	x := float32(pos[0]) + (rand.Float32()-rand.Float32())*rng + 0.5 //nolint:gosec // gameplay randomness
	y := float32(pos[1] + rand.IntN(3) - 1)                          //nolint:gosec // gameplay randomness
	z := float32(pos[2]) + (rand.Float32()-rand.Float32())*rng + 0.5 //nolint:gosec // gameplay randomness
	at := mgl32.Vec3{x, y, z}
	b := world.BlockAt(at)
	if sg := m.s.spawning; sg != nil {
		if id, ok := r.Block(b, 0); !ok || sg.blocks.Block(id).Flags&spawn.FlagSolidBlocking != 0 {
			return at, false
		}
	}
	d := absInt(b[0]-pos[0]) + absInt(b[1]-pos[1]) + absInt(b[2]-pos[2])
	return at, d <= int(m.spawnRange)
}

// nearbyCount counts the spawner's type in BDS's box around it.
func (m *MobSpawner) nearbyCount(r *world.Region, pos cube.Pos) int32 {
	side := float32(m.spawnRange) * 2
	px, py, pz := float32(pos[0]), float32(pos[1]), float32(pos[2])
	typ := spawner.EntityType(m.entity)
	sc := m.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, px-side, pz-side, px+side, pz+side)
	var n int32
	for _, e := range sc.list {
		t := EntityTarget{e: e}
		if o, ok := e.Owner().(*Mob); ok && (o.gone || o.m.Dead()) || t.entityType() != typ {
			continue
		}
		lo, hi := t.body(m.s)
		if hi[0] > px-side && lo[0] < px+side && hi[1] > py-spawnerHeightRange && lo[1] < py+spawnerHeightRange &&
			hi[2] > pz-side && lo[2] < pz+side {
			n++
		}
	}
	return n
}

// spawnAt makes the spawner's entity at the spot: a mob if its own spawn check lets it, or any other actor
// (TNT, a boat, an arrow) as /summon does, those /summon refuses included. Measured on BDS 1.26.70.
func (m *MobSpawner) spawnAt(r *world.Region, pos cube.Pos, at mgl32.Vec3) bool {
	if e, ok := m.s.placeActor(r, spawner.EntityType(m.entity), at, rand.Float32()*fullTurn, ""); ok { //nolint:gosec // gameplay randomness
		if e != nil {
			lo, hi := EntityTarget{e: e}.body(m.s)
			spawnerFlames(r, pos, hi[0]-lo[0], hi[1]-lo[1])
		}
		return true
	}
	rs := m.s.regionSpawnState(r)
	if rs == nil {
		return false
	}
	defer rs.done()
	sm := rs.w.NewMob(m.entity, path.Vec3{X: at[0], Y: at[1], Z: at[2]}, true)
	if sm == nil {
		return false
	}
	if !spawn.CheckSpawnRules(&rs.w, &rs.lv, &rs.rnd, spawner.EntityType(m.entity), sm) {
		return false
	}
	o, ok := sm.(*spawnedMob)
	if !ok || !o.o.spawn(r, SpawnSpawner) {
		return false
	}
	w, h := o.o.m.Size()
	spawnerFlames(r, pos, w, h)
	return true
}

// spawnerFlames shows the flames of a spawn at the spawner at pos, for an entity width blocks wide and height high.
func spawnerFlames(r *world.Region, pos cube.Pos, width, height float32) {
	data := int32(math.Ceil(float64(width))) + int32(math.Ceil(float64(height)))<<8
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesMobBlockSpawn, data)
}

// resetDelay matches BDS.
func (m *MobSpawner) resetDelay(r *world.Region, pos cube.Pos) {
	m.delay = m.minDelay
	if m.maxDelay > m.minDelay {
		m.delay += rand.Int32N(m.maxDelay - m.minDelay) //nolint:gosec // gameplay randomness
	}
	m.chunk.Changed()
	r.Broadcast(pos, &packet.BlockEvent{Position: blockPos(pos), EventType: blockEventSpawnerDelay}, nil)
}

// spawnEggEnding ends every spawn egg's name.
const spawnEggEnding = "_spawn_egg"

// evokerEggMob is what the evoker's egg calls it, whose type has another name.
const evokerEggMob = "minecraft:evoker"

// spawnEggMob is the mob a spawn egg makes, "" for an item that is not one: its name before
// _spawn_egg, except the eggs whose mob has another name.
func spawnEggMob(item string) string {
	name, ok := strings.CutSuffix(item, spawnEggEnding)
	if !ok {
		return ""
	}
	switch name {
	case evokerEggMob:
		return entityname.EvocationIllager
	case itemname.TropicalFish:
		return entityname.Tropicalfish
	}
	return presentMob(name)
}

// presentMob is the type a mob's name stands for in spawn eggs and commands: the villager and the zombie
// villager that trade and work, whose own names no command knows, and any other type as it is.
func presentMob(typ string) string {
	switch typ {
	case entityname.Villager:
		return entityname.VillagerV2
	case entityname.ZombieVillager:
		return entityname.ZombieVillagerV2
	}
	return typ
}

// eggSettable is a block entity whose mob a spawn egg sets: a spawner or a trial spawner.
type eggSettable interface {
	// SetEntity makes typ the mob it spawns. Runs: owner of its chunk.
	SetEntity(r *world.Region, pos cube.Pos, typ string)
}

// useSpawnEgg is a spawn egg used on a block: it sets a spawner's mob, else spawns its mob on
// the clicked face. False if nothing happened.
func (p *Player) useSpawnEgg(r *world.Region, clicked cube.Pos, face int32, held ItemStack) bool {
	typ := spawnEggMob(held.Name)
	if typ == "" || !p.s.CanSpawnMob(typ) {
		return false
	}
	if typ == entityname.Npc && !p.worldBuilder() {
		p.send(rawText(rawPart{Text: "§c"}, rawPart{Translate: npc.KeyEggRefused}))
		return true
	}
	if be, ok := r.BlockEntity(clicked); ok {
		if sp, ok := be.(eggSettable); ok {
			sp.SetEntity(r, clicked, typ)
			p.useUpHeld()
			return true
		}
	}
	pos := clicked.Side(cube.Face(face))
	at := blockVec(pos).Add(mgl32.Vec3{0.5, 0, 0.5})
	d := p.entity.Position().Sub(at)
	var yaw float32
	if d[0]*d[0]+d[2]*d[2] > 1e-7 {
		yaw = bearing(float64(d[0]), float64(d[2]))
	}
	o, ok := p.s.newMob(typ, at, yaw, definition.InitSpawned, "")
	if !ok {
		return false
	}
	if name := held.CustomName(); name != "" {
		o.m.SetNameTag(name)
	}
	if !o.spawn(r, SpawnEgg) {
		return false
	}
	p.tellSpawned(typ, spawnedByEgg)
	p.useUpHeld()
	return true
}
