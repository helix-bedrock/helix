package player

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/spawn"
	files "github.com/helix-bedrock/helix-data/data/files"
	"github.com/helix-bedrock/helix-data/entitytable"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/generator"
)

// Natural mob spawning: the entity library's spawn package is BDS's BedrockSpawner, and this
// file answers its questions about a region. The Host is the world.ChunkSpawner the server
// gives every dimension, so each ticking chunk gets one spawner tick after its block ticks.
//
// Structure spawn areas come from the generator (world.SpawnAreaGenerator): outposts, swamp
// huts, ocean monuments and nether fortresses. What keeps patrols away from villages is in
// mob_village.go.
//
// Not done yet (the spawner skips or refuses these): ancient cities, /mobevent (every mob event is on, BDS's default), custom spawn rules (only
// vanilla's spawn rules, from helix-data's entities.json, are read). Players in other regions are not
// seen by the distance filter; regions are far enough apart that this rarely matters.

// spawning is the spawner shared by every region, with the tables it reads.
type spawning struct {
	sp     *spawn.Spawner
	blocks *mob.SpawnBlocks
	// biomes maps a registry biome ID to the spawner's biome index, -1 for none.
	biomes map[int16]uint32
	// tags are each registry biome's tags, for the mob filter tests.
	tags map[int16][]string
	// snowy are the registry biomes with snow cover, for is_snow_covered.
	snowy map[int16]bool
}

// setUpSpawning loads vanilla's spawn rules and biome tags. Without them mobs only come
// from /summon.
func (s *Host) setUpSpawning() error {
	raw, err := entitytable.Doc(entitytable.TableSpawnRules)
	if err != nil {
		return fmt.Errorf("player: read spawn rules: %w", err)
	}
	rules, err := spawn.Load(raw)
	if err != nil {
		return fmt.Errorf("player: spawn rules: %w", err)
	}
	rules.RenameBlocks(func(name string) []string { return mob.CurrentBlocks(s.reg.Blocks, name) })
	vanilla, err := spawn.LoadBiomes(files.Files(), "vanilla/biomes")
	if err != nil {
		return fmt.Errorf("player: spawn biomes: %w", err)
	}
	blocks, err := mob.NewSpawnBlocks(s.reg.Blocks)
	if err != nil {
		return err
	}
	sg := &spawning{blocks: blocks, biomes: map[int16]uint32{}, tags: map[int16][]string{}, snowy: map[int16]bool{}}
	all := s.reg.Biomes.All()
	infos := make([]spawn.BiomeInfo, 0, len(all))
	for _, b := range all {
		info, ok := vanilla[identifier.Short(b.Name)]
		if !ok {
			// A biome of a plugin: its tags from the registry, never snow covered.
			info = spawn.BiomeInfo{Tags: b.Tags}
		}
		sg.biomes[b.ID] = uint32(len(infos)) //nolint:gosec // a biome count
		sg.tags[b.ID] = info.Tags
		sg.snowy[b.ID] = info.SnowCovered
		infos = append(infos, info)
	}
	sg.sp = spawn.New(rules, infos)
	s.spawning = sg
	return nil
}

// regionSpawn is a region's own spawner state, kept with Region.Local.
type regionSpawn struct {
	st  *spawn.State
	w   spawnWorld
	rnd spawnRand
	lv  spawn.Level
	// tick is the world tick lv was filled for.
	tick int64
	// areas caches each chunk's structure spawn areas, worked out from the generator the
	// first time the chunk asks; nil for a chunk without any. Emptied once it holds
	// spawnAreaCacheSize chunks.
	areas map[mcdb.ChunkPos][]spawn.Area
	// log records the spawner's attempts for the spawns debug view and /debug spawns stats
	// (debug_spawntrack.go); nil until one asks. It is filled only while watched is not past.
	log *spawnLog
	// watched is the last world tick the log is filled in; a viewer moves it on each time
	// it reads the log.
	watched int64
}

// spawnAreaCacheSize is how many chunks' spawn areas a region keeps before it forgets them
// all and works them out again as chunks ask.
const spawnAreaCacheSize = 4096

type regionSpawnKey struct{}

// SpawnTick runs the natural spawner on a ticking chunk, BDS's spawner tick for one chunk.
// Runs: owner of the region.
func (s *Host) SpawnTick(r *world.Region, pos mcdb.ChunkPos) {
	s.tickStructureQueue(r, pos)
	s.tickFunctionQueue(r, pos)
	if s.villages != nil {
		s.villages.chunkTick(r, pos)
	}
	if rs := s.regionSpawn(r); rs != nil {
		rs.st.TickChunk(&rs.w, &rs.lv, &rs.rnd, pos[0], pos[1])
		rs.done()
	}
}

// PopulationSpawn gives a newly generated chunk its first herd, BDS's post-process spawn.
// Runs: owner of the region.
func (s *Host) PopulationSpawn(r *world.Region, pos mcdb.ChunkPos) {
	s.spawnStructureMobs(r, pos)
	if rs := s.regionSpawn(r); rs != nil {
		rs.st.PostProcess(&rs.w, &rs.lv, &rs.rnd, pos[0], pos[1])
		rs.done()
	}
}

// regionSpawn readies the region's spawner state for one call this tick, nil when nothing
// may spawn.
func (s *Host) regionSpawn(r *world.Region) *regionSpawn {
	rs := s.regionSpawnState(r)
	if rs == nil || !rs.lv.MobSpawning {
		return nil
	}
	return rs
}

// regionSpawnState is regionSpawn whatever the doMobSpawning game rule says, for monster
// spawners, which BDS runs without it.
func (s *Host) regionSpawnState(r *world.Region) *regionSpawn {
	sg := s.spawning
	if sg == nil || s.mobs == nil {
		return nil
	}
	rs, ok := r.Local(regionSpawnKey{}, func() any {
		seed := uint64(s.level.Seed) ^ r.ID()                                                                                                             //nolint:gosec // seed bits
		return &regionSpawn{st: sg.sp.NewState(), rnd: spawnRand{rand.New(rand.NewPCG(seed, r.ID()))}, tick: -1, areas: map[mcdb.ChunkPos][]spawn.Area{}} //nolint:gosec // gameplay randomness
	}).(*regionSpawn)
	if !ok {
		return nil
	}
	now := r.CurrentTick()
	if rs.tick != now {
		rs.tick = now
		s.fillSpawnLevel(r, &rs.lv)
		// Tracking costs nothing while no one watches: the spawner sees a nil Tracker.
		if rs.log != nil && now <= rs.watched {
			rs.log.at(now)
			rs.st.Tracker = rs.log
		} else {
			rs.st.Tracker = nil
		}
	}
	rg := r.Dimension().Range()
	rs.w = spawnWorld{s: s, sg: sg, r: r, d: r.Dimension(), minY: int32(rg[0]), maxY: int32(rg[1]) + 1, rnd: &rs.rnd, list: rs.w.list, areas: rs.areas}
	return rs
}

// done drops the entity pointers the call collected.
func (rs *regionSpawn) done() {
	clear(rs.w.list[:cap(rs.w.list)]) // a search before the last one may have found more
	rs.w.list = rs.w.list[:0]
}

// fillSpawnLevel reads the level state the spawn rules test, once per region tick.
func (s *Host) fillSpawnLevel(r *world.Region, lv *spawn.Level) {
	*lv = spawn.Level{
		MobSpawning: s.naturalSpawning(),
		Difficulty:  uint8(min(max(s.Difficulty(), 0), 3)), //nolint:gosec // clamped
		Time:        r.CurrentTick(),
		SkyDarken:   uint8(min(max(s.SkyDarken(r), 0), 15)), //nolint:gosec // clamped
		Rain:        s.Rain(r), Thunder: s.Thunder(r),
		TickRange: r.Dimension().SimulationDistance(),
		Flat:      s.level.Generator == generator.LevelFlat,
	}
	if s.clock != nil {
		lv.DayTime = int64(s.clock.Time())
	}
	switch mcdb.Dimension(s.dimensionID(r.Dimension())) {
	case mcdb.Nether:
		lv.Dimension = spawn.Nether
	case mcdb.End:
		lv.Dimension = spawn.End
	default:
		lv.Dimension = spawn.Overworld
	}
}

// spawnRand is the region's random for the spawner (BDS uses the level's).
type spawnRand struct{ r *rand.Rand }

func (s *spawnRand) Int(n int32) int32 {
	if n <= 0 {
		return 0
	}
	return s.r.Int32N(n)
}

func (s *spawnRand) Float() float32 { return s.r.Float32() }

// spawnWorld answers the spawner about one region during one chunk's spawner tick.
type spawnWorld struct {
	s          *Host
	sg         *spawning
	r          *world.Region
	d          *world.Dimension
	minY, maxY int32
	rnd        *spawnRand
	list       []*world.Entity
	// areas is the region's structure spawn area cache (regionSpawn.areas).
	areas map[mcdb.ChunkPos][]spawn.Area
}

func cubePos(p path.Pos) cube.Pos { return cube.Pos{int(p.X), int(p.Y), int(p.Z)} }

func (w *spawnWorld) Block(p path.Pos) spawn.Block {
	id, _ := w.r.Block(cubePos(p), 0)
	return w.sg.blocks.Block(id)
}

func (w *spawnWorld) Biome(p path.Pos) uint32 {
	id, ok := w.r.Biome(cubePos(p))
	if !ok {
		return math.MaxUint32
	}
	if i, ok := w.sg.biomes[id]; ok {
		return i
	}
	return math.MaxUint32
}

func (w *spawnWorld) HeightRange() (minY, maxY int32) { return w.minY, w.maxY }

func (w *spawnWorld) Light(p path.Pos) (sky, block uint8) {
	sky, block, _ = w.r.Light(cubePos(p))
	return sky, block
}

// SeesSky implements spawn.World.
func (w *spawnWorld) SeesSky(p path.Pos) bool { return mob.CanSeeSky(w.r, cubePos(p)) }

// SeaLevel implements spawn.World.
func (w *spawnWorld) SeaLevel() int32 { return mob.SeaLevel }

func (w *spawnWorld) Loaded(p path.Pos) bool {
	_, ok := w.r.ChunkTicked(mcdb.ChunkPos{p.X >> 4, p.Z >> 4})
	return ok
}

func (w *spawnWorld) TickedRecently(cx, cz int32) bool {
	recent, _ := w.r.ChunkTicked(mcdb.ChunkPos{cx, cz})
	return recent
}

// NearestPlayer finds the nearest player of the region, by its eye position as BDS keeps a
// player's position.
func (w *spawnWorld) NearestPlayer(p path.Vec3, maxDist float32) (path.Vec3, bool) {
	w.list = w.r.AppendEntities(w.list[:0])
	best, found := maxDist*maxDist, false
	var at path.Vec3
	for _, e := range w.list {
		pl, ok := e.Owner().(*Player)
		if !ok || pl.entity == nil {
			continue
		}
		v := e.Position()
		dx, dy, dz := v[0]-p.X, v[1]-p.Y, v[2]-p.Z
		if d := dx*dx + dy*dy + dz*dz; d <= best {
			best, found, at = d, true, path.Vec3{X: v[0], Y: v[1], Z: v[2]}
		}
	}
	return at, found
}

func (w *spawnWorld) InAncientCity(path.Pos) bool   { return false }
func (w *spawnWorld) StructureSpawns(path.Pos) bool { return false }

// SpawnAreas implements spawn.World: the chunk's structure spawn areas from the generator,
// cached per region.
func (w *spawnWorld) SpawnAreas(cx, cz int32) []spawn.Area {
	pos := mcdb.ChunkPos{cx, cz}
	if a, ok := w.areas[pos]; ok {
		return a
	}
	if len(w.areas) >= spawnAreaCacheSize {
		clear(w.areas)
	}
	var out []spawn.Area
	for _, a := range w.d.SpawnAreas(pos, nil) {
		out = append(out, spawn.Area{MinX: a.MinX, MinY: a.MinY, MinZ: a.MinZ, MaxX: a.MaxX, MaxY: a.MaxY, MaxZ: a.MaxZ,
			Type: spawn.AreaType(a.Type)})
	}
	w.areas[pos] = out
	return out
}

// MobEvent implements spawn.World: the switches /mobevent turns, pillager patrols among them.
func (w *spawnWorld) MobEvent(name string) bool {
	return w.s.mobEvents.Allowed(gamerule.MobEvent(name))
}

func (w *spawnWorld) Mobs(minX, minZ, maxX, maxZ int32, f func(identifier string, surface bool)) {
	w.list = w.r.AppendEntitiesIn(w.list[:0], float32(minX*16), float32(minZ*16), float32(maxX*16+15), float32(maxZ*16+15))
	for _, e := range w.list {
		if o, ok := e.Owner().(*Mob); ok && !o.gone && !o.m.Dead() {
			f(o.m.Type(), o.surface)
		}
	}
}

// Players implements spawn.World with every player online in this dimension, in any region, as
// they were at the end of their last tick.
func (w *spawnWorld) Players(f func(p spawn.Sleeper) bool) {
	for _, p := range w.s.global.online() {
		st := p.State()
		if st.Region == nil || st.Region.Dimension() != w.d {
			continue
		}
		at := positionAt(st.Position)
		if !f(spawn.Sleeper{Pos: path.Vec3{X: at[0], Y: at[1], Z: at[2]}, SinceRest: p.sleep.sinceRest.Load(), Insomnia: w.s.insomnia}) {
			return
		}
	}
}

// touchBoxes reports whether two boxes touch.
func touchBoxes(a, b path.Box) bool {
	return a.Min.X <= b.Max.X && a.Max.X >= b.Min.X && a.Min.Y <= b.Max.Y && a.Max.Y >= b.Min.Y && a.Min.Z <= b.Max.Z && a.Max.Z >= b.Min.Z
}

// MobsIn implements spawn.World for the region's mobs.
func (w *spawnWorld) MobsIn(b path.Box, identifier string) int {
	w.list = w.r.AppendEntitiesIn(w.list[:0], b.Min.X, b.Min.Z, b.Max.X, b.Max.Z)
	n := 0
	for _, e := range w.list {
		if o, ok := e.Owner().(*Mob); ok && !o.gone && o.m.Type() == identifier && touchBoxes(o.m.Box(), b) {
			n++
		}
	}
	return n
}

func (w *spawnWorld) EntitiesIn(b path.Box) int {
	w.list = w.r.AppendEntitiesIn(w.list[:0], b.Min.X-2, b.Min.Z-2, b.Max.X+2, b.Max.Z+2)
	n := 0
	for _, e := range w.list {
		var bx behavior.Box
		if a := actorOf(e); a != nil {
			bx = a.Box()
		} else {
			v := e.Position()
			bx = behavior.Box{Min: behavior.Vec3{X: v[0], Y: v[1], Z: v[2]}, Max: behavior.Vec3{X: v[0], Y: v[1], Z: v[2]}}
		}
		if touchBoxes(bx, b) {
			n++
		}
	}
	return n
}

// NewMob makes a mob of the identifier, which may name the event it starts with as
// minecraft:pillager<minecraft:spawn_as_patrol_follower> does. The facing is random: not
// compared with BDS.
func (w *spawnWorld) NewMob(identifier string, pos path.Vec3, surface bool) spawn.Mob {
	typ, event := identifier, ""
	if i := strings.IndexByte(identifier, '<'); i > 0 && strings.HasSuffix(identifier, ">") {
		typ, event = identifier[:i], identifier[i+1:len(identifier)-1]
	}
	method := definition.InitSpawned
	if event != "" {
		method = definition.InitEvent
	}
	o, ok := w.s.newMob(typ, mgl32.Vec3{pos.X, pos.Y, pos.Z}, w.rnd.Float()*360, method, event)
	if !ok {
		return nil
	}
	w.r.MakeRoom()
	o.surface, o.naturalSpawn = surface, true
	o.m.Ready(w.r)
	return &spawnedMob{o: o, r: w.r}
}

// spawnedMob is a mob the spawner made, not in the world until Add. A MobSpawnEvent listener
// refusing it leaves it out, though the spawner has counted it for the cycle.
type spawnedMob struct {
	o *Mob
	r *world.Region
}

func (m *spawnedMob) Box() path.Box      { return m.o.m.BaseBox() }
func (m *spawnedMob) Obstructed() bool   { return m.o.m.Obstructed(m.Box()) }
func (m *spawnedMob) Pos() path.Vec3     { return m.o.m.Pos() }
func (m *spawnedMob) SetPos(p path.Vec3) { m.o.m.SetPos(p) }
func (m *spawnedMob) FireImmune() bool   { return m.o.m.Flags().Has(behavior.FlagFireImmune) }
func (m *spawnedMob) Add()               { m.o.spawn(m.r, SpawnNatural) }
func (m *spawnedMob) Event(name string)  { m.o.m.RunEvent(name) }
func (m *spawnedMob) Persist()           { m.o.m.SetPersistent() }

// ShulkerBlocked reports another shulker in the block the mob stands in.
func (m *spawnedMob) ShulkerBlocked() bool {
	at := m.o.m.Pos()
	x, y, z := math.Floor(float64(at.X)), math.Floor(float64(at.Y)), math.Floor(float64(at.Z))
	for _, e := range m.r.AppendEntitiesIn(nil, float32(x)-1, float32(z)-1, float32(x)+2, float32(z)+2) {
		o, ok := e.Owner().(*Mob)
		if !ok || o == m.o || !o.m.IsShulker() {
			continue
		}
		p := e.Position()
		if math.Floor(float64(p[0])) == x && math.Floor(float64(p[1])) == y && math.Floor(float64(p[2])) == z {
			return true
		}
	}
	return false
}
