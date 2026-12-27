package village

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The mobs a village brings in by itself: an iron golem when enough of its villagers work, and
// cats. Both stand still while mobs do not spawn (SpawnEnv.MobsSpawn), whatever the difficulty, the
// time of day or a raid.

// The rules of BDS 1.26.70, which no data file has. A golem comes to a village with bedsForGolem
// beds, and a bed for every villager, of whose villagers workShare worked in the last workLasts
// ticks, for every golemVillagers of them; each tick it may, one in golemOdds.
const (
	bedsForGolem   = 20
	golemVillagers = 10
	workShare      = 0.75
	workLasts      = daytime.DayLength
	golemOdds      = 700
	// catEvery is how many ticks lie between two tries for a cat; one for every catVillagers
	// villagers may live within catReach blocks of the centre, mostCats at most.
	catEvery     = 1200
	catVillagers = 4
	mostCats     = 5
	catReach     = 48
	// blackCatOdds is one in how many cats is black while the moon is full.
	blackCatOdds = 2
	// A place is drawn placeTries times, up to placeReach blocks from the centre to each side, and the
	// ground looked for from placeRise blocks above the centre to as far below.
	placeTries = 10
	placeReach = 8
	placeRise  = 6
)

// SpawnEnv is what a village's spawning needs of the engine. Runs: the region's goroutine, outside
// the manager's lock.
type SpawnEnv interface {
	// MobsSpawn reports the domobspawning game rule.
	MobsSpawn() bool
	// Footing reports whether a mob can stand in the block at pos: it is passable and the one
	// below solid. False where r has no blocks.
	Footing(r *world.Region, pos cube.Pos) bool
	// SpawnGolem and SpawnCat put a new one in the block at pos, false when it does not fit there. A
	// black cat is a full moon's.
	SpawnGolem(r *world.Region, pos cube.Pos) (behavior.ID, bool)
	SpawnCat(r *world.Region, pos cube.Pos, black bool) (behavior.ID, bool)
	// Cats counts the cats in box, tame or not.
	Cats(r *world.Region, box behavior.Box) int
	// FullMoon reports a full moon over r.
	FullMoon(r *world.Region) bool
}

// Worked notes that a villager worked just now, which golems come for. Runs: the villager's region,
// outside its think.
func (m *Manager) Worked(id behavior.ID, now int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v := m.byDweller[id]; v != nil {
		if mem := v.member(id); mem != nil && mem.role == roleInhabitant {
			mem.worked, mem.hasWorked = now, true
		}
	}
}

// count is how many members have a role.
func (v *Village) count(role uint8) (n int) {
	for _, mem := range v.members {
		if mem.role == role {
			n++
		}
	}
	return n
}

// wantsGolem reports whether the village may get a golem at the tick now.
func (v *Village) wantsGolem(now int64) bool {
	villagers := v.count(roleInhabitant)
	if v.beds() < max(villagers, bedsForGolem) || v.count(roleDefender) >= villagers/golemVillagers {
		return false
	}
	workers := 0
	for _, mem := range v.members {
		if mem.role == roleInhabitant && mem.hasWorked && now-mem.worked < workLasts {
			workers++
		}
	}
	return float32(workers) >= workShare*float32(villagers)
}

// spawnTick brings in what the village may get at the tick now. Runs: r's tick, without the lock.
func (m *Manager) spawnTick(r *world.Region, v *Village, now int64) {
	if !m.env.MobsSpawn() {
		return
	}
	m.mu.Lock()
	golem := v.wantsGolem(now) && m.rnd(golemOdds) == 0
	cat := now >= v.nextCat
	if cat {
		v.nextCat = now + catEvery
	}
	villagers := v.count(roleInhabitant)
	m.mu.Unlock()
	if golem {
		m.place(r, v, roleDefender, m.env.SpawnGolem)
	}
	if !cat || villagers < catVillagers {
		return
	}
	centre := middle(v.Bounds())
	near := grown(behavior.Box{Min: centre, Max: centre}, catReach)
	if n := m.env.Cats(r, near); n >= min(villagers/catVillagers, mostCats) {
		return
	}
	black := m.env.FullMoon(r) && m.rnd(blackCatOdds) == 0
	m.place(r, v, rolePassive, func(r *world.Region, pos cube.Pos) (behavior.ID, bool) {
		return m.env.SpawnCat(r, pos, black)
	})
}

// place looks for a place for a new mob around the village's centre, has spawn put it there and
// makes it one of the village. Runs: r's tick, without the lock.
func (m *Manager) place(r *world.Region, v *Village, role uint8, spawn func(*world.Region, cube.Pos) (behavior.ID, bool)) {
	box := v.Bounds()
	centre := blockOf(middle(box))
	for range placeTries {
		at := centre
		at[0] += int(m.rnd(2*placeReach+1)) - placeReach
		at[2] += int(m.rnd(2*placeReach+1)) - placeReach
		if !Within(box, behavior.Vec3{X: float32(at[0]), Y: float32(centre[1]), Z: float32(at[2])}) {
			continue
		}
		pos, ok := m.footing(r, at)
		if !ok {
			continue
		}
		if id, ok := spawn(r, pos); ok {
			m.mu.Lock()
			m.add(v, &member{id: id, role: role, pos: pos})
			m.mu.Unlock()
			return
		}
	}
}

// footing is the highest place to stand in the column of centre, no farther from it than placeRise.
func (m *Manager) footing(r *world.Region, centre cube.Pos) (cube.Pos, bool) {
	for up := placeRise; up >= -placeRise; up-- {
		if pos := (cube.Pos{centre[0], centre[1] + up, centre[2]}); m.env.Footing(r, pos) {
			return pos, true
		}
	}
	return cube.Pos{}, false
}

// add makes mem a member of the village if it is none yet. Call with the lock held.
func (m *Manager) add(v *Village, mem *member) {
	if v.member(mem.id) == nil {
		v.members = append(v.members, mem)
		m.byDweller[mem.id] = v
		v.publish()
	}
}
