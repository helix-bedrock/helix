package player

import (
	"errors"
	"math/rand/v2"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/trader"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
)

// The wandering trader's coming (package trader) as the Host runs it: the global owner rolls and
// draws the places, the region of a place finds its ground and makes the trader. What he does once
// he is there, his llamas and when he leaves are his definition's.
//
// Every dimension has a schedule of its own, and all of them send their trader to a player of the
// overworld and share one saved key, so up to three traders come at once. That is BDS's own way,
// measured there: a due schedule brought several traders in one tick, with or without anybody
// having been in the other dimensions.

// traderScheduled is the event of the trader's definition he comes with.
const traderScheduled = "minecraft:scheduled"

// traderPatience is after how many ticks a search no region answered is given up: its region went
// away meanwhile.
const traderPatience = 100

// traders is a schedule with the search for a place under way.
type traders struct {
	s        *Host
	mu       sync.Mutex
	schedule *trader.Schedule
	// search is the one under way, nil for none.
	search *traderSearch
	// unsaved is set while the schedule differs from the saved one.
	unsaved bool
}

// traderSearch is one search for a place: the columns left to try.
type traderSearch struct {
	t       *traders
	columns []trader.Column
	// began is the game tick it began.
	began int64
}

// globalRand is the random numbers of the global owner.
type globalRand struct{}

func (globalRand) Float32() float32 { return rand.Float32() } //nolint:gosec // gameplay randomness
func (globalRand) IntN(n int) int   { return rand.IntN(n) }   //nolint:gosec // gameplay randomness

// setUpTraders makes the schedule of every open dimension, read from the world. Runs: boot, before
// the dimensions tick.
func (s *Host) setUpTraders() {
	for _, d := range []*world.Dimension{s.overworld, s.nether, s.end} {
		if d == nil {
			continue
		}
		schedule, err := s.loadTraderSchedule()
		if err != nil {
			s.log.Error("load wandering trader schedule", "err", err)
		}
		s.traders = append(s.traders, &traders{s: s, schedule: schedule})
	}
}

// loadTraderSchedule reads the saved schedule, a new world's when there is none or on an error.
func (s *Host) loadTraderSchedule() (*trader.Schedule, error) {
	st := s.levelStore()
	if st == nil {
		return trader.New(), nil
	}
	value, err := st.LoadLevel(dbkey.WanderingTraderScheduler)
	if errors.Is(err, mcdb.ErrNotFound) {
		return trader.New(), nil
	} else if err != nil {
		return trader.New(), err
	}
	return trader.Load(value)
}

// save writes the schedule if it changed. Runs: anywhere.
func (t *traders) save() {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.s.levelStore()
	if !t.unsaved || st == nil {
		return
	}
	value, err := t.schedule.Save()
	if err == nil {
		err = st.StoreLevel(dbkey.WanderingTraderScheduler, value)
	}
	if err != nil {
		t.s.log.Error("save wandering trader schedule", "err", err)
		return
	}
	t.unsaved = false
}

// saveTraders writes the schedules that changed. Runs: anywhere.
func (s *Host) saveTraders() {
	for _, t := range s.traders {
		t.save()
	}
}

// traderTick is a tick of every schedule: they stand still while mobs do not spawn or the mob event
// is off. Runs: the global owner.
func (s *Host) traderTick() {
	if s.overworld == nil || !s.naturalSpawning() || !s.mobEvents.Allowed(gamerule.WanderingTrader) {
		return
	}
	for _, t := range s.traders {
		t.tick(s.overworld.CurrentTick())
	}
}

// tick rolls for a trader and starts the search for the place of one that is due. now is the
// world's game tick. Runs: the global owner.
func (t *traders) tick(now int64) {
	if f := t.next(now); f != nil {
		f.advance()
	}
	t.save()
}

// next is the search to start at the game tick now, nil for none.
func (t *traders) next(now int64) *traderSearch {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.schedule.Tick(now, globalRand{}) {
		t.unsaved = true
	}
	if !t.schedule.Due() || t.search != nil && now-t.search.began <= traderPatience {
		return nil
	}
	t.search = nil
	if columns := t.s.traderColumns(globalRand{}); len(columns) > 0 {
		t.search = &traderSearch{t: t, columns: columns, began: now}
	}
	return t.search
}

// traderColumns are the places to try this tick. Runs: the global owner.
func (s *Host) traderColumns(rnd trader.Random) []trader.Column {
	var feet []mgl32.Vec3
	for _, p := range s.global.online() {
		if st := p.State(); st.Region != nil && st.Region.Dimension() == s.overworld {
			feet = append(feet, positionAt(st.Position))
		}
	}
	return trader.Places(feet, func(at mgl32.Vec3) (trader.Column, bool) {
		m := s.villages.manager(s.overworld)
		if m == nil {
			return trader.Column{}, false
		}
		bell, ok := m.NearestBell(vec(at), trader.VillageMargin)
		return trader.Column{bell[0], bell[2]}, ok
	}, rnd)
}

// advance tries the next column on its region, and ends the search after the last. Runs: anywhere.
func (f *traderSearch) advance() {
	for len(f.columns) > 0 {
		c := f.columns[0]
		f.columns = f.columns[1:]
		if f.t.s.overworld.RunIfLoaded(chunkPosOf(c[0], c[1]), func(r *world.Region) {
			if pos, ok := f.t.s.traderGround(r, c); ok {
				f.found(r, pos)
				return
			}
			f.advance()
		}) {
			return
		}
	}
	f.end()
}

// end ends the search. Runs: anywhere.
func (f *traderSearch) end() {
	f.t.mu.Lock()
	defer f.t.mu.Unlock()
	if f.t.search == f {
		f.t.search = nil
	}
}

// current reports whether the search is still the one under way, not given up for a newer one.
func (f *traderSearch) current() bool {
	f.t.mu.Lock()
	defer f.t.mu.Unlock()
	return f.t.search == f
}

// found has the trader come to pos. One that is out already goes first; a player near him keeps
// him, and the new one away. Runs: owner of r, which holds pos.
func (f *traderSearch) found(r *world.Region, pos cube.Pos) {
	t := f.t
	t.mu.Lock()
	out := t.schedule.Out()
	t.mu.Unlock()
	old := f.t.s.liveEntity(out)
	if old == nil {
		f.spawn(r, pos)
		return
	}
	old.Do(func(r *world.Region, e *world.Entity) {
		if f.t.s.playerWithin(r.Dimension(), e.Position(), trader.KeepRange) {
			f.end()
			return
		}
		f.t.s.takeOut(e, RemoveDespawned)
		if !f.t.s.overworld.RunIfLoaded(chunkPosOf(pos[0], pos[2]), func(r *world.Region) { f.spawn(r, pos) }) {
			f.end()
		}
	})
}

// spawn puts the trader at pos, at the block's corner as BDS does. One that a plugin refuses has come
// and gone: the next waits for its own roll. Runs: owner of r.
func (f *traderSearch) spawn(r *world.Region, pos cube.Pos) {
	if !f.current() {
		return
	}
	at := mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
	id := int64(trader.NoTrader)
	o, ok := f.t.s.newMob(entityname.WanderingTrader, at, 0, definition.InitEvent, traderScheduled)
	if ok && o.spawn(r, SpawnNatural) {
		id = int64(o.m.ID())
	}
	t := f.t
	t.mu.Lock()
	defer t.mu.Unlock()
	t.schedule.Came(id)
	t.unsaved, t.search = true, nil
}

// traderGround is the block over the ground of a column where the trader can stand: room for feet
// and head, no water or lava, and no ground mobs never spawn on. Runs: owner of r.
func (s *Host) traderGround(r *world.Region, c trader.Column) (cube.Pos, bool) {
	y, ok := r.Height(c[0], c[1])
	if !ok || s.spawning == nil {
		return cube.Pos{}, false
	}
	facts := func(p cube.Pos) spawn.Block {
		b, _ := r.Block(p, 0)
		return s.spawning.blocks.Block(b)
	}
	lowest := r.Dimension().Range()[0]
	for ; y > lowest; y-- {
		ground := facts(cube.Pos{c[0], y - 1, c[1]})
		if ground.Material == spawn.MaterialAir {
			continue
		}
		pos := cube.Pos{c[0], y, c[1]}
		feet, head := facts(pos), facts(pos.Add(cube.Pos{0, 1}))
		return pos, ground.Flags&spawn.FlagNoSpawnBelow == 0 && (feet.Flags|head.Flags)&spawn.FlagSolidBlocking == 0 &&
			feet.Material != spawn.MaterialWater && feet.Material != spawn.MaterialLava
	}
	return cube.Pos{}, false
}

// liveEntity is the entity with the unique ID in any dimension, nil for one not loaded. Runs:
// anywhere.
func (s *Host) liveEntity(id int64) *world.Entity {
	for _, d := range [...]*world.Dimension{s.overworld, s.nether, s.end} {
		if d == nil {
			continue
		}
		if e := d.LiveEntity(id); e != nil {
			return e
		}
	}
	return nil
}

// playerWithin reports whether a player of d is within reach blocks of at. Runs: anywhere.
func (s *Host) playerWithin(d *world.Dimension, at mgl32.Vec3, reach float32) bool {
	for _, p := range s.global.online() {
		st := p.State()
		if st.Region == nil || st.Region.Dimension() != d {
			continue
		}
		if off := positionAt(st.Position).Sub(at); off.Dot(off) <= reach*reach {
			return true
		}
	}
	return false
}
