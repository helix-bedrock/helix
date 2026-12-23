package player

import (
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// villageStore is a levelStore whose keys can be walked, as villages are read.
type villageStore struct{ levelStore }

// ForEachLevel calls fn with every key that starts with prefix until it returns false.
func (s *villageStore) ForEachLevel(prefix string, fn func(key string, value []byte) bool) error {
	for k, v := range s.keys {
		if strings.HasPrefix(k, prefix) && !fn(k, v) {
			break
		}
	}
	return nil
}

// waitVillage is waitRegion with the villages of chunk 0,0 ticked, as a server's worlds do.
func waitVillage(t *testing.T, p *Player, d *world.Dimension, cond func(r *world.Region) bool) {
	t.Helper()
	waitRegion(t, d, func(r *world.Region) bool {
		p.s.villages.chunkTick(r, mcdb.ChunkPos{})
		return cond(r)
	})
}

// raidWorld is a frozen world with a bed, a villager and the village they make, and the
// listeners register adds.
func raidWorld(t *testing.T, register func(*Setup)) (*Player, *world.Dimension, *village.Manager) {
	t.Helper()
	p, d, mgr, _ := raidWorldHeld(t, register)
	return p, d, mgr
}

// raidWorldHeld is raidWorld with the ticket that holds the chunks around the village's own,
// which stays loaded without it.
func raidWorldHeld(t *testing.T, register func(*Setup)) (*Player, *world.Dimension, *village.Manager, *world.Ticket) {
	t.Helper()
	p, d := apiWorldOf(t, register, true)
	ticket := d.KeepLoaded(world.Radius(8, 8, raidWorldReach), true)
	t.Cleanup(ticket.Release)
	freeze(d)
	p.s.setUpMobs()
	p.s.global = newGlobal(func(v any, _ []byte) { t.Errorf("global owner panicked: %v", v) })
	p.s.global.list.Store(&[]*Player{p})
	var y int
	waitRegion(t, d, func(r *world.Region) bool {
		for c := range world.Radius(8, 8, raidWorldReach) { // a wave may come in on any of them
			if _, ok := r.Block(cube.Pos{int(c[0]) * 16, 0, int(c[1]) * 16}, 0); !ok {
				return false
			}
		}
		y = surface(r, p.s.reg.Blocks.Air(), 8, 8)
		return true
	})
	p.s.difficulty.Store(1)
	p.uniqueID = p.entity.UniqueID()
	p.flush = func() {}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, cube.Pos{8, y, 8}, blockname.Bed, map[string]any{"direction": int32(0), "head_piece_bit": uint8(1)})
	})
	if _, ok := p.s.SpawnMob(d, entityname.VillagerV2, mgl32.Vec3{8.5, float32(y) + 1, 6.5}, 0); !ok {
		t.Fatal("no villager")
	}
	var mgr *village.Manager
	waitVillage(t, p, d, func(r *world.Region) bool {
		mgr = p.s.villages.Manager(r)
		in := mgl32.Vec3{8.5, float32(y), 8.5}
		_, ok := mgr.At(vec(in))
		return ok && p.entity.Apply(world.Movement{Pos: positionAt(in)})
	})
	return p, d, mgr, ticket
}

// raidWorldReach is how far, in blocks, a raidWorld holds the chunks around its village.
const raidWorldReach = 64

// raiderTypes are the mobs of a raid.
var raiderTypes = map[string]bool{
	entityname.Pillager: true, entityname.Vindicator: true, entityname.Ravager: true,
	entityname.Witch: true, entityname.EvocationIllager: true,
}

// raiders are the raid's mobs in r.
func raiders(r *world.Region) (l []*Mob) {
	for _, e := range r.AppendEntities(nil) {
		if m, ok := e.Owner().(*Mob); ok && !m.gone && raiderTypes[m.m.Type()] {
			l = append(l, m)
		}
	}
	return l
}

// TestRaidRuns calls a raid with Raid Omen, lets its first wave in, saves and loads it there,
// has the player kill the waves, and sees the village celebrate.
func TestRaidRuns(t *testing.T) {
	t.Parallel()
	var waves int
	var end *RaidEndEvent
	p, d, mgr := raidWorld(t, func(s *Setup) {
		if err := OnRaidWave(s, func(*RaidWaveEvent) { waves++ }, Normal); err != nil {
			t.Error(err)
		}
		if err := OnRaidEnd(s, func(e *RaidEndEvent) { end = &RaidEndEvent{Raid: e.Raid, Heroes: slices.Clone(e.Heroes)} }, Normal); err != nil {
			t.Error(err)
		}
	})
	onRegion(d, func(r *world.Region) {
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		b := v.Bounds()
		p.raid.omen = &behavior.Pos{X: int32(b.Min.X), Y: int32(b.Min.Y), Z: int32(b.Min.Z)}
		raidOmenExpired(p)
		if len(mgr.Raids()) != 1 || mgr.StartRaid(r, b.Min) {
			t.Error("not one raid")
		}
	})
	fighting := func(*world.Region) bool {
		l := mgr.Raids()
		return len(l) == 1 && l[0].State == raid.Fight
	}
	waitVillage(t, p, d, fighting)
	onRegion(d, func(r *world.Region) {
		if got := mgr.Raids()[0]; got.Raiders != 4 || got.Waves != 3 || got.Bar != 1 {
			t.Errorf("first wave %+v", got)
		}
		st := &villageStore{levelStore{keys: map[string][]byte{}}}
		dim := mcdb.Dimension(p.s.dimensionID(d))
		if err := mgr.Save(st, dim); err != nil {
			t.Fatal(err)
		}
		again := village.NewManager(villageEnv{p.s.villages}, p.s.villages.table, func(int32) int32 { return 0 })
		if err := again.Load(st, dim); err != nil {
			t.Fatal(err)
		}
		if l := again.Raids(); len(l) != 1 || l[0].Raiders != 4 || l[0].State != raid.Fight || l[0].Area != mgr.Raids()[0].Area {
			t.Errorf("loaded %+v", l)
		}
	})
	waitVillage(t, p, d, func(r *world.Region) bool {
		for _, m := range raiders(r) {
			if !m.m.IsDweller() {
				t.Error("a raider is no dweller of the village")
			}
			m.leaveVillage(r, p)
			m.remove(m.entity)
		}
		l := mgr.Raids()
		return len(l) == 1 && l[0].Status == raid.Won
	})
	onRegion(d, func(*world.Region) {
		if waves != 3 || end == nil || end.Raid.Status != raid.Won || !slices.Equal(end.Heroes, []int64{p.uniqueID}) || len(p.runs.in) == 0 {
			t.Errorf("%d waves, end %+v, %d things to tell the hero", waves, end, len(p.runs.in))
		}
	})
	// The villager lets off rockets of one bursting star.
	waitVillage(t, p, d, func(r *world.Region) bool {
		for _, e := range r.AppendEntities(nil) {
			if f, ok := e.Owner().(*FireworkRocket); ok {
				l, _ := fireworksTag(f.item)[rocketExplosionsTag].([]any)
				if star, _ := l[0].(map[string]any); len(l) != 1 || star[starShapeTag] != uint8(starBurst) {
					t.Errorf("rocket %+v", f.item)
				}
				return true
			}
		}
		return false
	})
}

// TestRaidEndsOnPeaceful checks a world turned peaceful has no raid and no raiders.
func TestRaidEndsOnPeaceful(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	onRegion(d, func(r *world.Region) {
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		mgr.StartRaid(r, v.Bounds().Min)
	})
	waitVillage(t, p, d, func(r *world.Region) bool { return len(raiders(r)) == 4 })
	p.s.difficulty.Store(difficultyPeaceful)
	waitVillage(t, p, d, func(r *world.Region) bool { return mgr.Raids() == nil && len(raiders(r)) == 0 })
}

// TestNoRaidCostsNothing checks a player's bar allocates nothing while there is no raid.
func TestNoRaidCostsNothing(t *testing.T) {
	p, d, _ := raidWorld(t, func(*Setup) {})
	onRegion(d, func(*world.Region) {
		if n := testing.AllocsPerRun(100, p.tickRaidBar); n != 0 {
			t.Errorf("%v allocations a tick", n)
		}
	})
}

// TestVillagersHide checks a bell sends a villager in for a while, and a raid until it is over.
func TestVillagersHide(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	hides := func(r *world.Region) (raided, rung bool) {
		for _, e := range r.AppendEntities(nil) {
			if m, ok := e.Owner().(*Mob); ok && m.m.Type() == entityname.VillagerV2 {
				raided, rung, _ = m.m.Hide()
			}
		}
		return raided, rung
	}
	onRegion(d, func(r *world.Region) {
		p.s.BellHeard(r, world.BlockAt(p.feet().Add(mgl32.Vec3{0, bellHeight + 3, 0})))
		if _, rung := hides(r); rung {
			t.Error("heard a bell far above")
		}
		p.s.BellHeard(r, world.BlockAt(p.feet()))
		if raided, rung := hides(r); raided || !rung {
			t.Error("did not hear the bell")
		}
	})
	waitVillage(t, p, d, func(r *world.Region) bool { _, rung := hides(r); return !rung })
	onRegion(d, func(r *world.Region) {
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		mgr.StartRaid(r, v.Bounds().Min)
	})
	waitVillage(t, p, d, func(r *world.Region) bool { raided, _ := hides(r); return raided })
	p.s.difficulty.Store(difficultyPeaceful)
	waitVillage(t, p, d, func(r *world.Region) bool { raided, _ := hides(r); return !raided && mgr.Raids() == nil })
}

// TestSoundTheAlarm checks a bell that sends a villager in tells the player so while raiders are
// about, once a raid, and not without a raid.
func TestSoundTheAlarm(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	told := 0
	onRegion(d, func(*world.Region) {
		p.unsent = func(pk packet.Packet) {
			if a, ok := pk.(*packet.AwardAchievement); ok && a.AchievementID == protocol.AchievementSoundTheAlarm {
				told++
			}
			if e, ok := pk.(*packet.Event); ok {
				if a, ok := e.Event.(*protocol.AchievementAwardedEvent); ok && int32(a.AchievementID) == protocol.AchievementSoundTheAlarm {
					told++
				}
			}
		}
	})
	// ring rings until the villager looked up from hiding ticks times.
	ring := func(ticks int, enough func() bool) {
		waitVillage(t, p, d, func(r *world.Region) bool {
			for _, e := range r.AppendEntities(nil) {
				if m, ok := e.Owner().(*Mob); ok && m.m.Type() == entityname.VillagerV2 {
					m.m.SetHide(false, false) // no raid sent it in before the bell
				}
			}
			p.s.BellHeard(r, world.BlockAt(p.feet()))
			p.runQueued()
			ticks--
			return ticks <= 0 && enough()
		})
	}
	always := func() bool { return true }
	ring(40, always)
	if told != 0 {
		t.Fatalf("told %d times without a raid", told)
	}
	fightingRaid(t, p, d, mgr, firstWave)
	ring(0, func() bool { return told > 0 })
	ring(40, always)
	if told != 1 {
		t.Errorf("told %d times in one raid, want once", told)
	}
}
