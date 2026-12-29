package village

import (
	"math"
	"slices"

	"github.com/google/uuid"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// A raid is part of its village (raid.Raid holds what it is): the region with the village's
// centre ticks it after the village, under the manager's lock, and does what the tick asks
// for with the lock let go, since spawning mobs and plugins' listeners may come back here.
// Raiders are dwellers of the village, so where they walk does not matter: one that crossed
// into another region stays a raider, and its death there is told to Died.

// The definition events a raid runs on mobs.
const (
	// celebrateEvent starts the joy of whoever won.
	celebrateEvent = "minecraft:start_celebrating"
	// expiredEvent lets a raider despawn as other mobs do.
	expiredEvent = "minecraft:raid_expired"
)

// hornSound is the horn that tells where raiders are.
const hornSound = "raid.horn"

// The bells ring while a wave is prepared, every bellEvery ticks and up to bellSpread more.
const bellEvery, bellSpread = 60, 40

// RaidEnv is the engine's side of raids. Runs: the goroutine of the region with the
// village's centre, never with the manager's lock held.
type RaidEnv interface {
	// Difficulty is the world's difficulty, 0 for peaceful.
	Difficulty() int32
	// RaidStarting tells of a raid about to begin; false refuses it.
	RaidStarting(r *world.Region, v RaidView) bool
	// RaidPlace looks for where a wave comes in, by way attempt (0 to raid.Attempts-1).
	RaidPlace(r *world.Region, attempt int, box behavior.Box) (raid.Pos, bool)
	// RaidWave spawns the wave for the raid and returns its mobs, those that ride others included. One that gets
	// on later is added with JoinRaid.
	RaidWave(r *world.Region, v RaidView, at raid.Pos) []Raider
	// RaidSpawned tells of a wave that came in.
	RaidSpawned(r *world.Region, v RaidView)
	// RaidEnded tells of a raid that was won, lost or given up (its status is still
	// Ongoing then), with the players who killed a raider.
	RaidEnded(r *world.Region, v RaidView, heroes []int64)
	// RaidAlarm tells each player in area that the bell of its raided village warned the
	// villagers, unless first (safe from any goroutine) says it was told in this raid before.
	RaidAlarm(r *world.Region, area behavior.Box, first func(player int64) bool)
	// RemoveMob takes the mob out of the world.
	RemoveMob(r *world.Region, id behavior.ID)
	// RingBell rings the bell at pos.
	RingBell(r *world.Region, pos cube.Pos)
}

// Raider is a mob of a wave as it came in.
type Raider struct {
	// ID is its unique ID and Health what it came with.
	ID     behavior.ID
	Health float32
}

// RaidView is a raid as others see it, as it was at the end of its last tick.
type RaidView struct {
	// Village is the raided village.
	Village uuid.UUID
	// Area is what is raided: the village as it was when the raid began, and raid.Margin
	// around it.
	Area behavior.Box
	// State and Status are what the raid does and how it went.
	State  raid.State
	Status raid.Status
	// Wave is the wave under way, counted from 0, of Waves.
	Wave, Waves uint8
	// Raiders is how many raiders are left.
	Raiders int
	// Bar is how full the raid's bar is, 0 to 1.
	Bar float32
}

// view is the village's raid for others. Call with the lock held.
func (v *Village) view() RaidView {
	rd := v.raid
	return RaidView{
		Village: v.ID, Area: v.raidArea, State: rd.State(), Status: rd.Status(), Wave: rd.Wave(), Waves: rd.Waves(),
		Raiders: len(rd.Raiders()), Bar: rd.Bar(v.raiderHealth),
	}
}

// raiderHealth is the health the raiders have left, as each was last seen.
func (v *Village) raiderHealth() float32 {
	var sum float32
	for _, id := range v.raid.Raiders() {
		if mem := v.member(behavior.ID(id)); mem != nil {
			sum += mem.health
		}
	}
	return sum
}

// publishRaids lets others see the raids as they are now; nil while there is none. Call with
// the lock held.
func (m *Manager) publishRaids() {
	var l []RaidView
	for _, v := range m.villages {
		if v.raid == nil {
			v.raided.Store(notRaided)
			continue
		}
		l = append(l, v.view())
		if v.raid.Status() == raid.Ongoing {
			v.raided.Store(raidOngoing)
		} else {
			v.raided.Store(raidDecided)
		}
	}
	if l == nil {
		m.raids.Store(nil)
		return
	}
	m.raids.Store(&l)
}

// What a village tells its dwellers of its raid.
const (
	// notRaided is a village without a raid.
	notRaided int32 = iota
	// raidOngoing is a raid not decided yet, its first wave perhaps still to come.
	raidOngoing
	// raidDecided is a raid won or lost whose bar still shows.
	raidDecided
)

// Raid reports whether the village has a raid, and whether that is still undecided, as at the
// end of the raid's last tick. Safe from any goroutine.
func (v *Village) Raid() (exists, running bool) {
	now := v.raided.Load()
	return now != notRaided, now == raidOngoing
}

// Raids are the dimension's raids, nil when there is none. The caller must not change them.
// Safe from any goroutine.
func (m *Manager) Raids() []RaidView {
	if l := m.raids.Load(); l != nil {
		return *l
	}
	return nil
}

// NearestRaid is the raid whose area is centred nearest p. Safe from any goroutine.
func (m *Manager) NearestRaid(p behavior.Vec3) (RaidView, bool) {
	best, bestD := -1, math.MaxFloat64
	l := m.Raids()
	for i := range l {
		c := middle(l[i].Area)
		if d := distSq(c, p); d < bestD {
			best, bestD = i, d
		}
	}
	if best < 0 {
		return RaidView{}, false
	}
	return l[best], true
}

// middle is the centre of a box.
func middle(b behavior.Box) behavior.Vec3 {
	return behavior.Vec3{X: (b.Min.X + b.Max.X) / 2, Y: (b.Min.Y + b.Max.Y) / 2, Z: (b.Min.Z + b.Max.Z) / 2}
}

// grown is a box by blocks larger on every side.
func grown(b behavior.Box, by float32) behavior.Box {
	b.Min.X, b.Min.Y, b.Min.Z = b.Min.X-by, b.Min.Y-by, b.Min.Z-by
	b.Max.X, b.Max.Y, b.Max.Z = b.Max.X+by, b.Max.Y+by, b.Max.Z+by
	return b
}

// distSq is the square of the distance between two points.
func distSq(a, b behavior.Vec3) float64 {
	dx, dy, dz := float64(a.X-b.X), float64(a.Y-b.Y), float64(a.Z-b.Z)
	return dx*dx + dy*dy + dz*dz
}

// Within reports p inside b, its faces included.
func Within(b behavior.Box, p behavior.Vec3) bool {
	return p.X >= b.Min.X && p.X <= b.Max.X && p.Y >= b.Min.Y && p.Y <= b.Max.Y && p.Z >= b.Min.Z && p.Z <= b.Max.Z
}

// Holds reports whether p is inside the raided area.
func (v RaidView) Holds(p behavior.Vec3) bool { return Within(v.Area, p) }

// At is the village p is in, the nearest if several hold it. Safe from any goroutine.
func (m *Manager) At(p behavior.Vec3) (*Village, bool) {
	l := m.list.Load()
	if l == nil {
		return nil, false
	}
	var best *Village
	bestD := math.MaxFloat64
	for _, v := range *l {
		b := v.Bounds()
		if !Within(b, p) {
			continue
		}
		if d := distSq(middle(b), p); d < bestD {
			best, bestD = v, d
		}
	}
	return best, best != nil
}

// Near reports whether p is in a village or within border blocks of one's bounds. Safe from
// any goroutine.
func (m *Manager) Near(p behavior.Vec3, border float32) bool {
	l := m.list.Load()
	return l != nil && slices.ContainsFunc(*l, func(v *Village) bool { return Within(grown(v.Bounds(), border), p) })
}

// StartRaid begins a raid on the village p is in. It reports false when there is no village,
// it is raided already, the world is peaceful or a plugin refused. Runs: r's tick, which
// needs not hold the village.
func (m *Manager) StartRaid(r *world.Region, p behavior.Vec3) bool {
	v, ok := m.At(p)
	if !ok {
		return false
	}
	rd := raid.New(m.env.Difficulty())
	if rd == nil {
		return false
	}
	b := v.Bounds()
	area := grown(b, raid.Margin)
	if m.raided(v) || !m.env.RaidStarting(r, RaidView{Village: v.ID, Area: area, Waves: rd.Waves()}) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if v.raid != nil || m.village(v.ID) != v { // meanwhile raided, or gone
		return false
	}
	v.raid, v.raidArea, v.alarmed = rd, area, nil
	m.publishRaids()
	return true
}

// raided reports whether v has a raid. It takes the lock.
func (m *Manager) raided(v *Village) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return v.raid != nil
}

// Died tells that a dweller died, killed by the player with the unique ID by (0 for none):
// it leaves its village, and who kills a raider becomes one of the raid's heroes. Runs: the
// dweller's region.
func (m *Manager) Died(id behavior.ID, by int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.byDweller[id]
	if v == nil {
		return
	}
	mem := v.member(id)
	if mem == nil {
		return
	}
	if v.raid != nil && mem.role == roleHostile && by != 0 {
		v.raid.AddHero(by)
	}
	m.forget(v, mem)
	v.drop(mem)
	v.publish()
}

// drop takes a member off the village's list.
func (v *Village) drop(mem *member) {
	for i, o := range v.members {
		if o == mem {
			v.members = append(v.members[:i], v.members[i+1:]...)
			return
		}
	}
}

// inhabited reports whether the village has a bed and somebody to sleep in it: a raid is
// lost without.
func (v *Village) inhabited() bool {
	if v.beds() == 0 {
		return false
	}
	for _, mem := range v.members {
		if mem.role == roleInhabitant {
			return true
		}
	}
	return false
}

// tell runs a definition event on the members pick chooses: now on those in r, on the others
// at their next update where they are. Call with the lock held.
func (m *Manager) tell(r *world.Region, v *Village, event string, pick func(*member) bool) {
	for _, mem := range v.members {
		if !pick(mem) {
			continue
		}
		if d, ok := m.env.Dweller(r, mem.id); ok {
			d.Fire(event)
		} else {
			mem.pending = event
		}
	}
}

// tickRaid is one tick of the village's raid. Runs: the region holding the village's centre,
// without the lock.
func (m *Manager) tickRaid(r *world.Region, v *Village) {
	if m.env.Difficulty() == 0 {
		m.abandon(r, v)
		return
	}
	m.mu.Lock()
	rd := v.raid
	if rd == nil {
		m.mu.Unlock()
		return
	}
	for _, id := range rd.Raiders() {
		if mem := v.member(behavior.ID(id)); mem != nil {
			if d, ok := m.env.Dweller(r, mem.id); ok {
				mem.health = d.HealthValue()
			}
		}
	}
	act := rd.Tick(r.CurrentTick(),
		func(id int64) bool { return v.member(behavior.ID(id)) != nil },
		func() bool { return !v.inhabited() })
	raider := func(mem *member) bool { return rd.Fighting(int64(mem.id)) }
	ended := false
	switch act {
	case raid.Win:
		m.tell(r, v, celebrateEvent, func(mem *member) bool { return mem.role == roleInhabitant })
		ended = true
	case raid.Lose:
		m.tell(r, v, celebrateEvent, raider)
		ended = true
	case raid.Expire:
		m.tell(r, v, expiredEvent, raider)
		ended = true
	}
	view, attempt, place, heroes := v.view(), rd.Attempt(), rd.Place(), rd.Heroes()
	bells := rd.State() == raid.Prepare && view.Status == raid.Ongoing && r.CurrentTick() >= v.nextBell
	if bells {
		v.nextBell = r.CurrentTick() + bellEvery + int64(m.rnd(bellSpread))
	}
	m.mu.Unlock()

	switch act {
	case raid.FindPlace:
		m.findPlace(r, v, rd, view, attempt)
	case raid.SpawnWave:
		m.spawnWave(r, v, rd, view, place)
	case raid.SoundHelp:
		m.soundHelp(r, v)
	case raid.Expire, raid.Drop:
		m.dropRaid(v)
	}
	if ended {
		m.env.RaidEnded(r, view, heroes)
	}
	if bells {
		m.ringBells(r, v)
	}
	m.mu.Lock()
	m.publishRaids()
	m.mu.Unlock()
}

// findPlace looks for where the wave comes in, with the horn once it is found.
func (m *Manager) findPlace(r *world.Region, v *Village, rd *raid.Raid, view RaidView, attempt int) {
	var at raid.Pos
	found := false
	if attempt < raid.Attempts {
		at, found = m.env.RaidPlace(r, attempt, v.Bounds())
	}
	m.mu.Lock()
	goesOn, heroes := rd.Placed(at, found), rd.Heroes()
	m.mu.Unlock()
	if found {
		m.env.Sound(r, hornSound, behavior.Vec3(at))
	}
	if !goesOn {
		m.env.RaidEnded(r, view, heroes)
	}
}

// spawnWave brings the wave in: its mobs become dwellers of the village.
func (m *Manager) spawnWave(r *world.Region, v *Village, rd *raid.Raid, view RaidView, at raid.Pos) {
	wave := m.env.RaidWave(r, view, at)
	ids := make([]int64, len(wave))
	var health float32
	m.mu.Lock()
	for i, w := range wave {
		m.enlist(v, w.ID, r.CurrentTick()).health = w.Health
		ids[i] = int64(w.ID)
		health += w.Health
	}
	rd.Spawned(ids, health)
	view = v.view()
	heroes := rd.Heroes()
	m.mu.Unlock()
	switch view.State {
	case raid.Fight:
		m.env.RaidSpawned(r, view)
	case raid.Finished:
		m.env.RaidEnded(r, view, heroes)
	}
}

// enlist makes a mob of the raid a hostile dweller of the village. Call with the lock held.
func (m *Manager) enlist(v *Village, id behavior.ID, now int64) *member {
	if mem := v.member(id); mem != nil {
		return mem
	}
	mem := &member{id: id, seen: now, role: roleHostile}
	v.members = append(v.members, mem)
	m.byDweller[id] = v
	return mem
}

// JoinRaid makes a rider a raider of the raid its vehicle fights in. It does nothing for a
// vehicle of no raid. Runs: the vehicle's region.
func (m *Manager) JoinRaid(r *world.Region, vehicle behavior.ID, rider Dweller) {
	if m.raids.Load() == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.byDweller[vehicle]
	if v == nil || v.raid == nil || !v.raid.Fighting(int64(vehicle)) {
		return
	}
	mem := m.enlist(v, rider.ID(), r.CurrentTick())
	mem.health = rider.HealthValue()
	v.raid.Join(int64(rider.ID()), mem.health)
	rider.SetVillage(v)
}

// loadedRaider is a raider in some region: far is set for another region's, in or near the
// chunk it was last seen in.
type loadedRaider struct {
	id    behavior.ID
	chunk mcdb.ChunkPos
	far   bool
}

// loadedRaiders are the raiders of the village's raid that are loaded, wherever they are. Call
// with the lock held.
func (m *Manager) loadedRaiders(r *world.Region, v *Village) (l []loadedRaider) {
	d := r.Dimension()
	for _, id := range v.raid.Raiders() {
		mem := v.member(behavior.ID(id))
		if mem == nil {
			continue
		}
		if _, here := m.env.Dweller(r, mem.id); here {
			l = append(l, loadedRaider{id: mem.id})
			continue
		}
		at := world.ChunkPos(int32(mem.pos[0]), int32(mem.pos[2]))
		if o := d.RegionIDAt(at); o != 0 && o != r.ID() {
			l = append(l, loadedRaider{id: mem.id, chunk: at, far: true})
		}
	}
	return l
}

// soundHelp sounds the horn at a loaded raider, any of them. One that walked into another
// region sounds it there.
func (m *Manager) soundHelp(r *world.Region, v *Village) {
	m.mu.Lock()
	loaded := m.loadedRaiders(r, v)
	m.mu.Unlock()
	if len(loaded) == 0 {
		return
	}
	one := loaded[m.rnd(int32(len(loaded)))] //nolint:gosec // a wave's size
	sound := func(o *world.Region) {
		if mob, ok := m.env.Dweller(o, one.id); ok {
			m.env.Sound(o, hornSound, mob.Pos())
		}
	}
	if one.far {
		r.Dimension().RunAt(one.chunk, sound)
	} else {
		sound(r)
	}
}

// alarmReach is how far, in blocks, past the village's bounds players count as there when its
// bell sounds the alarm.
const alarmReach = 16

// SoundAlarm is a bell sending the dweller id in: while its village is raided and a raider is
// about, the players there are told, each once a raid. Runs: the dweller's region.
func (m *Manager) SoundAlarm(r *world.Region, id behavior.ID) {
	if m.raids.Load() == nil {
		return
	}
	m.mu.Lock()
	v := m.byDweller[id]
	raided := v != nil && v.raid != nil && len(m.loadedRaiders(r, v)) > 0
	m.mu.Unlock()
	if !raided {
		return
	}
	m.env.RaidAlarm(r, grown(v.Bounds(), alarmReach), func(player int64) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		if slices.Contains(v.alarmed, player) {
			return false
		}
		v.alarmed = append(v.alarmed, player)
		return true
	})
}

// ringBells rings every bell of the village.
func (m *Manager) ringBells(r *world.Region, v *Village) {
	m.mu.Lock()
	at := make([]cube.Pos, 0, len(v.pois[Meeting]))
	for _, p := range v.pois[Meeting] {
		at = append(at, p.Pos)
	}
	m.mu.Unlock()
	for _, p := range at {
		m.env.RingBell(r, p)
	}
}

// abandon ends the raid of a village in a world turned peaceful: its raiders go.
func (m *Manager) abandon(r *world.Region, v *Village) {
	m.mu.Lock()
	rd := v.raid
	if rd == nil {
		m.mu.Unlock()
		return
	}
	ids, view := rd.Raiders(), v.view()
	for _, id := range ids {
		mem := v.member(behavior.ID(id))
		if mem == nil {
			continue
		}
		if _, here := m.env.Dweller(r, mem.id); !here { // in another region, or in no loaded chunk
			mem.pending = expiredEvent
		}
	}
	v.raid = nil
	m.publishRaids()
	m.mu.Unlock()
	for _, id := range ids {
		m.env.RemoveMob(r, behavior.ID(id))
	}
	m.env.RaidEnded(r, view, rd.Heroes())
}

// dropRaid takes the finished raid off the village.
func (m *Manager) dropRaid(v *Village) {
	m.mu.Lock()
	v.raid = nil
	m.mu.Unlock()
}

// raidsAt are the villages with a raid whose centre is in the chunk; nil without allocating
// when there is none. Call with the lock held.
func (m *Manager) raidsAt(pos mcdb.ChunkPos) []*Village {
	if m.raids.Load() == nil {
		return nil
	}
	var l []*Village
	for _, v := range m.villages {
		if v.raid != nil && v.chunk() == pos {
			l = append(l, v)
		}
	}
	return l
}
