package village

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// BDS 1.26.60's village numbers.
const (
	// queryLimit is how many dwellers may wait for a POI scan.
	queryLimit = 64
	// scanPerTick is how many blocks the scan reads in one tick.
	scanPerTick = 1024
	// scanPatience is how many ticks a scan waits for its place to tick. The region of a scan ticks
	// at its own time, so one tick without a step says nothing yet.
	scanPatience = 20
	// scanXZ and scanBelow/scanAbove are the scan box around the dweller: x and z from -16
	// to, y from -4 to +3.
	scanXZ, scanBelow, scanAbove = 16, 4, 3
	// joinRange is how far a POI or a dweller looks for a village to join.
	joinRange = 64
	// foundMargin is how far past a village's radius a bed the village has no room for founds one of
	// its own.
	foundMargin = 16
	// boxReach and boxRise are how far a village's box reaches from its first POI, to the sides and
	// up and down.
	boxReach, boxRise = 32, 12
	// mostPOIs is how many POIs of a kind a village holds.
	mostPOIs = 32
	// ClaimEvery is how many ticks lie between two updates of a village, in which its dwellers claim POIs and
	// the gone ones leave; claimAt is the tick of those at which it runs.
	ClaimEvery, claimAt = 30, 15
	// InactiveTicks is how many ticks a dweller stays a member without coming near; nearRange
	// is how far, in blocks, near reaches past the village's box.
	InactiveTicks = 24000
	nearRange     = 48
	// deadTicks is how long a village without beds or dwellers lasts.
	deadTicks = 120
	// radiusScale is the village radius's factor on the half sizes of a box that is not square.
	radiusScale = 0.6
	// particleEvent is the level event that spawns a particle of the type in its data
	// (ParticleGenericSpawn). A claim shows moodCount happy villager particles over the
	// dweller, as many over the block while it has fewer than shownOwners owners, and plays
	// claimSound at the dweller's head; losing a POI shows moodCount angry ones over the
	// dweller and plays lostSound.
	particleEvent = packet.LevelEventParticleGenericSpawn
	happyParticle = packet.ParticleTypeVillagerHappy
	angryParticle = packet.ParticleTypeVillagerAngry
	moodCount     = 5
	shownOwners   = 3
	claimSound    = packet.SoundEventHaggleYes
	lostSound     = packet.SoundEventHaggleNo
)

// Env is the engine's side: what a block is and which dwellers are in a region. Runs: the
// region's goroutine.
type Env interface {
	// POIAt is the POI the block at pos is, false for none. loaded is false when the
	// region does not hold the block.
	POIAt(r *world.Region, pos cube.Pos) (d *Def, loaded bool)
	// Dweller is the dweller with the ID in r, false when it is not there.
	Dweller(r *world.Region, id behavior.ID) (Dweller, bool)
	// PlayerNear reports a player close enough to box for its village to tick. The chunks ticking for
	// something else are not enough.
	PlayerNear(r *world.Region, box behavior.Box) bool
	// BlockSpot is a random point over the block at pos, where a claim of it is shown.
	BlockSpot(r *world.Region, pos cube.Pos) behavior.Vec3
	// LevelEvent shows a level event with its data at p.
	LevelEvent(r *world.Region, id, data int32, p behavior.Vec3)
	// Sound plays the named level sound at p, made by no entity.
	Sound(r *world.Region, name string, p behavior.Vec3)
	RaidEnv
	SpawnEnv
}

// Dweller is a mob with minecraft:dweller as the village sees it. The engine's mob
// implements it. Runs: the mob's region, outside its think.
type Dweller interface {
	ID() behavior.ID
	Pos() behavior.Vec3
	// HeadY is the height of the mob's head above its feet.
	HeadY() float32
	// BodySpot is a random point over the mob where BDS shows its claim particles: x and z
	// within its width either side of its position, y up to its height above, plus 1.
	BodySpot() behavior.Vec3
	// HealthValue is the health it has left.
	HealthValue() float32
	// Baby reports a baby.
	Baby() bool
	// Role is dweller_role; only RoleInhabitant takes job sites.
	Role() string
	// Nitwit reports the family job sites are kept from (BDS's family at village).
	Nitwit() bool
	// Profession is the preferred profession "" for none.
	Profession() string
	SetProfession(name string)
	// Locked reports trades a player has used (trade experience or tier above 0): the
	// profession stays when the job site goes.
	Locked() bool
	// Fire runs a definition event on the mob.
	Fire(event string)
	// SetPOI gives the mob its POI of the kind, or takes it (ok false).
	SetPOI(kind Kind, p behavior.POI, ok bool)
	// SetVillage tells the mob its village, nil for none.
	SetVillage(v *Village)
	// VillageID is the village the mob saved it belonged to (DwellingUniqueID), uuid.Nil
	// for none: after a reload it joins that village again.
	VillageID() uuid.UUID
}

// POI is one point of interest a village holds.
type POI struct {
	Pos cube.Pos
	Def *Def
	// owners are the dwellers that claimed it, in claim order.
	owners []behavior.ID
}

// full reports a POI with no room for another owner.
func (p *POI) full() bool { return int32(len(p.owners)) >= p.Def.Capacity }

// view is the POI as a goal sees it.
func (p *POI) view() behavior.POI {
	v := behavior.POI{Pos: behavior.Pos{X: int32(p.Pos[0]), Y: int32(p.Pos[1]), Z: int32(p.Pos[2])}, Radius: p.Def.Radius, UseBox: p.Def.UseBox, Sound: p.Def.Sound} //nolint:gosec // world positions fit
	b := v.Pos
	v.Box = behavior.Box{Min: behavior.Vec3{X: float32(b.X), Y: float32(b.Y), Z: float32(b.Z)}, Max: behavior.Vec3{X: float32(b.X) + 1, Y: float32(b.Y) + 1, Z: float32(b.Z) + 1}}
	return v
}

// member is one dweller of a village.
type member struct {
	id behavior.ID
	// seen is the tick the dweller was last near the village.
	seen int64
	// missed is set when the dweller was not where it was last seen, once that was loaded.
	missed bool
	pois   [kinds]*POI
	// lostJob is set when its job site went while it was not loaded: the job loss runs
	// once it is found.
	lostJob bool
	// role is the dweller role's index; pos is where it last was (last_saved_pos).
	role uint8
	pos  cube.Pos
	// health is a raider's health as last seen, for the raid's bar.
	health float32
	// worked is the tick a villager last worked, once hasWorked is set.
	worked    int64
	hasWorked bool
	// pending is a definition event to run once it is found, "" for none.
	pending string
}

// Village is one village: its POIs and dwellers. Its fields are the manager's, under the
// manager's lock; goals read it through its published snapshot (Bounds, FreePOI), which
// is safe from any goroutine.
type Village struct {
	ID       uuid.UUID
	pois     [kinds][]*POI
	members  []*member
	dead     int32
	min, max cube.Pos
	snap     atomic.Pointer[snapshot]
	// raid is the raid on the village, nil for none, and raidArea what it covers, kept as
	// it was when the raid began.
	raid     *raid.Raid
	raidArea behavior.Box
	// alarmed are the unique IDs of the players the bell's alarm was told to in this raid.
	alarmed []int64
	// raided is what Raid reports, notRaided to raidDecided.
	raided atomic.Int32
	// nextCat is the tick of the next try for a cat (spawn.go).
	nextCat int64
	// nextBell is the tick from which the bells may ring for the raid again.
	nextBell int64
}

// snapshot is what goals read of a village while mobs think.
type snapshot struct {
	box  behavior.Box
	free [kinds][]behavior.POI
	// beds and inhabitants are what WantsBabies compares.
	beds, inhabitants int
}

// Bounds is the box around the village's POIs. Safe from any goroutine.
func (v *Village) Bounds() behavior.Box {
	if s := v.snap.Load(); s != nil {
		return s.box
	}
	return behavior.Box{}
}

// FreePOI is the nearest POI of the kind to p that has room for another owner. Safe from
// any goroutine.
func (v *Village) FreePOI(kind Kind, p behavior.Pos) (behavior.POI, bool) {
	s := v.snap.Load()
	if s == nil || kind < 0 || int(kind) >= kinds {
		return behavior.POI{}, false
	}
	best, bestD := -1, int64(math.MaxInt64)
	for i, f := range s.free[kind] {
		dx, dy, dz := int64(f.Pos.X-p.X), int64(f.Pos.Y-p.Y), int64(f.Pos.Z-p.Z)
		if d := dx*dx + dy*dy + dz*dz; d < bestD {
			best, bestD = i, d
		}
	}
	if best < 0 {
		return behavior.POI{}, false
	}
	return s.free[kind][best], true
}

// WantsBabies is Village's room test for make_love: the beds, at least
// one, outnumber the inhabitants. BDS counts its unclaimed beds plus the claimed ones whose
// bed still exists, which is every bed here. Its no-breed timer (set by nothing Helix runs)
// is not kept. Safe from any goroutine.
func (v *Village) WantsBabies() bool {
	s := v.snap.Load()
	if s == nil {
		return false
	}
	return max(s.beds, 1) > s.inhabitants
}

// centre is the middle of the village's POI box.
func (v *Village) centre() behavior.Vec3 {
	return behavior.Vec3{X: float32(v.min[0]+v.max[0]) / 2, Y: float32(v.min[1]+v.max[1]) / 2, Z: float32(v.min[2]+v.max[2]) / 2}
}

// radius is the village's approximate radius: half the diagonal of a square box, else its half sizes
// scaled.
func (v *Village) radius() float32 {
	x, z := float32(v.max[0]-v.min[0])/2, float32(v.max[2]-v.min[2])/2
	if x == z {
		return float32(math.Hypot(float64(x), float64(z)))
	}
	return (x + z) * radiusScale
}

// chunk is the chunk of the village's centre: the region holding it ticks the village.
func (v *Village) chunk() mcdb.ChunkPos {
	c := v.centre()
	return mcdb.ChunkPos{int32(math.Floor(float64(c.X))) >> 4, int32(math.Floor(float64(c.Z))) >> 4}
}

// publish rebuilds the snapshot after a change.
func (v *Village) publish() {
	s := &snapshot{box: behavior.Box{
		Min: behavior.Vec3{X: float32(v.min[0]), Y: float32(v.min[1]), Z: float32(v.min[2])},
		Max: behavior.Vec3{X: float32(v.max[0]), Y: float32(v.max[1]), Z: float32(v.max[2])},
	}}
	for k := range kinds {
		for _, p := range v.pois[k] {
			if !p.full() {
				s.free[k] = append(s.free[k], p.view())
			}
		}
	}
	s.beds = len(v.pois[Bed])
	for _, m := range v.members {
		if m.role == roleInhabitant {
			s.inhabitants++
		}
	}
	v.snap.Store(s)
}

// around makes the box the one of a village whose first POI is at p.
func (v *Village) around(p cube.Pos) {
	v.min = cube.Pos{p[0] - boxReach, p[1] - boxRise, p[2] - boxReach}
	v.max = cube.Pos{p[0] + boxReach, p[1] + boxRise, p[2] + boxReach}
}

// measure works the box out again from the POIs dwellers claimed: around the first, and out to any
// farther one. BDS takes the first as its hash map has it, here it is the oldest bed. Without claims
// the box stays, where BDS's falls to the world's origin.
func (v *Village) measure() {
	first := true
	for k := range kinds {
		for _, p := range v.pois[k] {
			if len(p.owners) == 0 {
				continue
			}
			if first {
				v.around(p.Pos)
				first = false
			}
			for i := range 3 {
				v.min[i], v.max[i] = min(v.min[i], p.Pos[i]), max(v.max[i], p.Pos[i])
			}
		}
	}
}

func (v *Village) member(id behavior.ID) *member {
	for _, m := range v.members {
		if m.id == id {
			return m
		}
	}
	return nil
}

func (v *Village) beds() int { return len(v.pois[Bed]) }

// query is a dweller waiting for a POI scan around its position.
type query struct {
	id  behavior.ID
	pos cube.Pos
}

// Manager is one dimension's villages as BDS keeps them. Its methods run on the
// goroutine of the region they are given; a lock keeps regions that tick at once apart.
type Manager struct {
	env   Env
	table *Table
	mu    sync.Mutex
	// villages in founding order; byDweller finds a dweller's.
	villages  []*Village
	byDweller map[behavior.ID]*Village
	// known are the POI blocks villages hold.
	known map[cube.Pos]*POI
	// queue waits for scans; scanning is the one being read, at cursor i.
	queue    []query
	scanning bool
	scan     query
	cursor   int
	// tick is the world tick of the last scan step: one per tick, whichever region runs it.
	tick int64
	// chunks are the chunks with work: village centres and the scan's dweller. Read
	// without the lock by every chunk tick.
	chunks atomic.Pointer[map[mcdb.ChunkPos]struct{}]
	// list is the villages as published, for goals reading while mobs think.
	list atomic.Pointer[[]*Village]
	// raids are the raids as published, nil for none.
	raids atomic.Pointer[[]RaidView]
	rnd   func(n int32) int32
	// now is the latest world tick the manager ran on, saved as the village's Tick.
	now int64
	// removed are villages removed since the last save, whose keys the save deletes.
	removed []uuid.UUID
}

// SetRoll has the manager draw its numbers in [0, n) with rnd from now on. Runs: before its villages
// tick, or their region.
func (m *Manager) SetRoll(rnd func(n int32) int32) {
	m.mu.Lock()
	m.rnd = rnd
	m.mu.Unlock()
}

// NewManager makes a dimension's village manager. rnd draws a number in [0, n).
func NewManager(env Env, table *Table, rnd func(n int32) int32) *Manager {
	m := &Manager{env: env, table: table, byDweller: map[behavior.ID]*Village{}, known: map[cube.Pos]*POI{}, rnd: rnd}
	m.reindex()
	return m
}

// Table is the POI table the manager runs on.
func (m *Manager) Table() *Table { return m.table }

// reindex republishes the chunks with work. Call with the lock held.
func (m *Manager) reindex() {
	c := make(map[mcdb.ChunkPos]struct{}, len(m.villages)+1)
	for _, v := range m.villages {
		c[v.chunk()] = struct{}{}
	}
	if q, ok := m.current(); ok {
		c[mcdb.ChunkPos{int32(q.pos[0] >> 4), int32(q.pos[2] >> 4)}] = struct{}{} //nolint:gosec // chunk positions fit
	}
	m.chunks.Store(&c)
	list := slices.Clone(m.villages)
	m.list.Store(&list)
}

// NearestView is the village whose published box is centred nearest p within limit blocks
// (no limit when limit is negative). Safe from any goroutine: it reads only what villages
// published.
func (m *Manager) NearestView(p behavior.Vec3, limit float32) (*Village, bool) {
	l := m.list.Load()
	if l == nil {
		return nil, false
	}
	var best *Village
	bestD := float32(math.MaxFloat32)
	if limit >= 0 {
		bestD = limit * limit
	}
	for _, v := range *l {
		b := v.Bounds()
		dx, dy, dz := (b.Min.X+b.Max.X)/2-p.X, (b.Min.Y+b.Max.Y)/2-p.Y, (b.Min.Z+b.Max.Z)/2-p.Z
		if d := dx*dx + dy*dy + dz*dz; d <= bestD {
			best, bestD = v, d
		}
	}
	return best, best != nil
}

// current is the scan to run: the one under way, else the first queued.
func (m *Manager) current() (query, bool) {
	if m.scanning {
		return m.scan, true
	}
	if len(m.queue) > 0 {
		return m.queue[0], true
	}
	return query{}, false
}

// Submit queues a POI scan around a dweller at tick now: at most 64 wait, one each.
// Runs: the dweller's region.
func (m *Manager) Submit(id behavior.ID, p behavior.Vec3, now int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
	m.dropStuck()
	if len(m.queue) >= queryLimit || m.scanning && m.scan.id == id || slices.ContainsFunc(m.queue, func(q query) bool { return q.id == id }) {
		return
	}
	if len(m.queue) == 0 && !m.scanning {
		m.tick = m.now
	}
	m.queue = append(m.queue, query{id: id, pos: blockOf(p)})
	m.reindex()
}

// dropStuck gives up the scan under way once its place has not ticked for scanPatience ticks: its
// dweller left the ticking area, and every other scan waits behind it.
func (m *Manager) dropStuck() {
	if _, ok := m.current(); !ok || m.now-m.tick <= scanPatience {
		return
	}
	if !m.scanning {
		m.queue = m.queue[1:]
	}
	m.scanning, m.tick = false, m.now
	m.reindex()
}

func blockOf(p behavior.Vec3) cube.Pos {
	return cube.Pos{int(math.Floor(float64(p.X))), int(math.Floor(float64(p.Y))), int(math.Floor(float64(p.Z)))}
}

// ChunkTick runs the village work of one ticking chunk: the scan step when the scan's
// dweller stands in it, and the tick of each village centred in it. Runs: the chunk's
// region, once per world tick.
func (m *Manager) ChunkTick(r *world.Region, pos mcdb.ChunkPos) {
	if c := m.chunks.Load(); c == nil {
		return
	} else if _, ok := (*c)[pos]; !ok {
		return
	}
	m.mu.Lock()
	now := r.CurrentTick()
	m.now = now
	if q, ok := m.current(); ok && q.pos[0]>>4 == int(pos[0]) && q.pos[2]>>4 == int(pos[1]) {
		// The place ticks, however long ago the last step was.
		if m.tick != now {
			m.tick = now
			m.scanStep(r)
		}
	} else {
		m.dropStuck()
	}
	changed := false
	var here []*Village
	for i := 0; i < len(m.villages); i++ {
		v := m.villages[i]
		if v.chunk() != pos {
			continue
		}
		if m.env.PlayerNear(r, v.Bounds()) {
			changed = m.tickVillage(r, v, now) || changed
			here = append(here, v)
		}
		if v.over() {
			m.removeVillage(r, i)
			i--
			changed = true
		}
	}
	if changed {
		m.reindex()
	}
	raided := m.raidsAt(pos)
	m.mu.Unlock()
	for _, v := range here {
		m.spawnTick(r, v, now)
	}
	for _, v := range raided {
		m.tickRaid(r, v)
	}
}

// scanStep reads up to 1024 blocks of the current scan, as BDS does.
func (m *Manager) scanStep(r *world.Region) {
	if !m.scanning {
		m.scan, m.queue = m.queue[0], m.queue[1:]
		m.scanning, m.cursor = true, 0
	}
	const sx, sy = 2 * scanXZ, scanBelow + scanAbove + 1
	total := sx * sy * sx
	end := min(m.cursor+scanPerTick, total)
	for ; m.cursor < end; m.cursor++ {
		i := m.cursor
		p := cube.Pos{m.scan.pos[0] - scanXZ + i%sx, m.scan.pos[1] - scanBelow + (i/sx)%sy, m.scan.pos[2] - scanXZ + i/(sx*sy)}
		if _, ok := m.known[p]; ok {
			continue
		}
		if d, _ := m.env.POIAt(r, p); d != nil {
			m.found(p, d)
		}
	}
	if m.cursor >= total {
		m.scanning = false
	}
	m.reindex()
}

// found places a POI the scan found: a bed joins a village or founds one, and the rest
// only join one, matching BDS.
func (m *Manager) found(p cube.Pos, d *Def) {
	poi := &POI{Pos: p, Def: d}
	v, past := m.within(behavior.Vec3{X: float32(p[0]), Y: float32(p[1]), Z: float32(p[2])}, joinRange)
	full := v != nil && len(v.pois[d.Kind]) >= mostPOIs
	if d.Kind == Bed && (v == nil || full && past > foundMargin) {
		v, full = &Village{ID: uuid.New()}, false
		m.villages = append(m.villages, v)
	}
	if v == nil || full {
		return
	}
	if d.Kind == Bed && v.beds() == 0 && !v.claimed() {
		v.around(p)
	}
	v.pois[d.Kind] = append(v.pois[d.Kind], poi)
	m.known[p] = poi
	v.publish()
}

// claimed reports whether a dweller has claimed one of the village's POIs.
func (v *Village) claimed() bool {
	return slices.ContainsFunc(v.members, func(mem *member) bool { return mem.pois != [kinds]*POI{} })
}

// within is the village p belongs to: the one whose box holds it, else the nearest of those whose box
// is within margin blocks of it, and how far p is past its radius. nil without one. Call with the
// lock held.
func (m *Manager) within(p behavior.Vec3, margin float32) (best *Village, past float32) {
	inside := false
	for _, v := range m.villages {
		b := v.Bounds()
		in := Within(b, p)
		if !Within(grown(b, margin), p) || inside && !in {
			continue
		}
		d := float32(math.Sqrt(distSq(v.centre(), p))) - v.radius()
		if in && !inside || best == nil || in && d < past || !in && math.Abs(float64(d)) < math.Abs(float64(past)) {
			best, past, inside = v, d, in
		}
	}
	return best, past
}

// closest is the village whose centre is nearest p within limit blocks.
func (m *Manager) closest(p behavior.Vec3, limit float32) *Village {
	var best *Village
	bestD := float64(limit) * float64(limit)
	for _, v := range m.villages {
		if d := distSq(v.centre(), p); d <= bestD {
			best, bestD = v, d
		}
	}
	return best
}

// Nearest is the village nearest p within limit blocks, for a mob with none. Runs: the
// caller's region; it takes the lock, so never while mobs think.
func (m *Manager) Nearest(p behavior.Vec3, limit float32) (*Village, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.closest(p, limit)
	return v, v != nil
}

// NearestBell is the bell nearest p of the village p is in, or else of the nearest one within
// margin blocks of p; false without a village there or for one without a bell. Runs: anywhere but
// where mobs think, since it takes the lock.
func (m *Manager) NearestBell(p behavior.Vec3, margin float32) (cube.Pos, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	home, _ := m.within(p, margin)
	if home == nil {
		return cube.Pos{}, false
	}
	var bell cube.Pos
	var best float64
	found := false
	for _, poi := range home.pois[Meeting] {
		at := behavior.Vec3{X: float32(poi.Pos[0]), Y: float32(poi.Pos[1]), Z: float32(poi.Pos[2])}
		if d := distSq(at, p); !found || d < best {
			bell, best, found = poi.Pos, d, true
		}
	}
	return bell, found
}

// tickVillage is one tick of a village: the POIs still there, then every
// 30 ticks the dwellers that left, and the claims. It reports a change.
func (m *Manager) tickVillage(r *world.Region, v *Village, now int64) bool {
	changed := m.checkPOIs(r, v)
	if now%ClaimEvery == claimAt {
		changed = m.dropInactive(r, v, now) || changed
		changed = m.claim(r, v) || changed
	}
	if changed {
		v.measure()
		v.publish()
	}
	return changed
}

// over counts the ticks a village has been without beds or dwellers, and reports whether it is no
// village any more.
func (v *Village) over() bool {
	if v.beds() == 0 || len(v.members) == 0 {
		v.dead++
		return v.dead >= deadTicks
	}
	v.dead = 0
	return false
}

// checkPOIs drops POIs whose block is no longer theirs, with the claims on them.
func (m *Manager) checkPOIs(r *world.Region, v *Village) bool {
	changed := false
	for k := range kinds {
		list := v.pois[k]
		for i := 0; i < len(list); i++ {
			p := list[i]
			d, loaded := m.env.POIAt(r, p.Pos)
			if !loaded || d == p.Def {
				continue
			}
			m.releasePOI(r, v, p)
			delete(m.known, p.Pos)
			list = slices.Delete(list, i, i+1)
			i--
			changed = true
		}
		v.pois[k] = list
	}
	return changed
}

// releasePOI takes a POI from its owners, running the job loss on those loaded here.
func (m *Manager) releasePOI(r *world.Region, v *Village, p *POI) {
	for _, id := range p.owners {
		mem := v.member(id)
		if mem == nil {
			continue
		}
		mem.pois[p.Def.Kind] = nil
		if d, ok := m.env.Dweller(r, id); ok {
			m.lose(r, d, p.Def)
		} else if p.Def.Kind == Job {
			mem.lostJob = true
		}
	}
	p.owners = nil
}

// removeVillage drops a dead village and tells its loaded dwellers.
func (m *Manager) removeVillage(r *world.Region, i int) {
	v := m.villages[i]
	for _, mem := range v.members {
		m.forget(v, mem)
		if d, ok := m.env.Dweller(r, mem.id); ok {
			m.sync(d, nil, 0)
		}
	}
	for k := range kinds {
		for _, p := range v.pois[k] {
			delete(m.known, p.Pos)
		}
	}
	m.villages = slices.Delete(m.villages, i, i+1)
	m.removed = append(m.removed, v.ID)
	if v.raid != nil {
		m.publishRaids()
	}
}

// claim hands free POIs to the dwellers loaded in r, one of each kind a
// dweller lacks, matching BDS.
func (m *Manager) claim(r *world.Region, v *Village) bool {
	changed := false
	for _, mem := range v.members {
		d, ok := m.env.Dweller(r, mem.id)
		if !ok {
			continue
		}
		for k := range Kind(kinds) {
			if mem.pois[k] != nil {
				continue
			}
			p := m.available(v, d, k)
			if p == nil {
				continue
			}
			m.give(r, d, mem, p)
			changed = true
		}
	}
	return changed
}

// available picks the POI a dweller would take: the first free bed or bell; for a job
// site, the first free one of its preferred profession, else a weighted random free one.
func (m *Manager) available(v *Village, d Dweller, k Kind) *POI {
	if k != Job {
		for _, p := range v.pois[k] {
			if !p.full() {
				return p
			}
		}
		return nil
	}
	if d.Baby() || d.Role() != RoleInhabitant || d.Nitwit() {
		return nil
	}
	if pref := d.Profession(); pref != "" {
		for _, p := range v.pois[Job] {
			if !p.full() && p.Def.Name == pref {
				return p
			}
		}
		return nil
	}
	if d.Locked() {
		return nil
	}
	var total int32
	for _, p := range v.pois[Job] {
		if !p.full() {
			total += max(p.Def.Weight, 0)
		}
	}
	if total <= 0 {
		return nil
	}
	n := m.rnd(total)
	for _, p := range v.pois[Job] {
		if p.full() {
			continue
		}
		if n -= max(p.Def.Weight, 0); n < 0 {
			return p
		}
	}
	return nil
}

// give is a claim, as BDS makes it: the POI goes to the dweller, its init event runs, a job
// site sets the preferred profession, happy villager particles show over the dweller and the
// block, and the dweller says yes.
func (m *Manager) give(r *world.Region, d Dweller, mem *member, p *POI) {
	shown := len(p.owners) < shownOwners
	p.owners = append(p.owners, mem.id)
	mem.pois[p.Def.Kind] = p
	d.SetPOI(p.Def.Kind, p.view(), true)
	if p.Def.InitEvent != "" {
		d.Fire(p.Def.InitEvent)
	}
	if p.Def.Kind == Job && !d.Locked() {
		d.SetProfession(p.Def.Name)
	}
	m.showMood(r, d, happyParticle)
	if shown {
		for range moodCount {
			m.env.LevelEvent(r, particleEvent, happyParticle, m.env.BlockSpot(r, p.Pos))
		}
	}
	m.say(r, d, claimSound)
}

// showMood shows the particles of a claim made or lost over the dweller.
func (m *Manager) showMood(r *world.Region, d Dweller, particle int32) {
	for range moodCount {
		m.env.LevelEvent(r, particleEvent, particle, d.BodySpot())
	}
}

// say plays a level sound at the dweller's head.
func (m *Manager) say(r *world.Region, d Dweller, sound string) {
	at := d.Pos()
	at.Y += d.HeadY()
	m.env.Sound(r, sound, at)
}
