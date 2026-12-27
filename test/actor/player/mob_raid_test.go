package player_test

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob/villager"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/alloctest"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// raidWorld is a frozen world with the player in a village of one bed and one villager.
type raidWorld struct {
	*playertest.World
	// villages are the world's villages.
	villages *village.Manager
	// held holds the chunks around the village's own, which stays loaded without it.
	held *world.Ticket
}

// raidWorldReach is how far, in blocks, a raidWorld holds the chunks around its village.
const raidWorldReach = 64

// openRaid opens a raidWorld with the listeners register adds, nil for none.
func openRaid(t *testing.T, register func(*player.Setup)) *raidWorld {
	t.Helper()
	w := &raidWorld{World: playertest.Open(t, player.Start{Register: register, Owned: true})}
	w.held = w.Dim.KeepLoaded(world.Radius(8, 8, raidWorldReach), true)
	t.Cleanup(w.held.Release)
	w.Freeze()
	w.HostIn.SetUpMobs()
	w.StartGlobal(t)
	var y int
	w.Wait(t, func(r *world.Region) bool {
		for c := range world.Radius(8, 8, raidWorldReach) { // a wave may come in on any of them
			if _, ok := r.Block(cube.Pos{int(c[0]) * 16, 0, int(c[1]) * 16}, 0); !ok {
				return false
			}
		}
		y = regiontest.Surface(r, w.Blocks.Air(), 8, 8)
		return true
	})
	w.HostIn.Difficulty(player.DifficultyEasy)
	*w.In.UniqueID = w.Player.Entity().UniqueID()
	*w.In.Flush = func() {}
	w.Run(func(r *world.Region) {
		bed, _ := w.Blocks.Block(blockname.Bed)
		bed = blockuse.BedSet(w.Blocks, blockuse.BedWithFacing(w.Blocks, bed, 0), blockuse.BedHead, true)
		if !r.SetBlock(cube.Pos{8, y, 8}, 0, bed) {
			t.Error("no bed")
		}
	})
	if _, ok := w.Host.SpawnMob(w.Dim, entityname.VillagerV2, mgl32.Vec3{8.5, float32(y) + 1, 6.5}, 0); !ok {
		t.Fatal("no villager")
	}
	w.waitVillage(t, func(r *world.Region) bool {
		w.villages = w.HostIn.Villages(r)
		in := mgl32.Vec3{8.5, float32(y), 8.5}
		_, ok := w.villages.At(behavior.Vec3{X: in[0], Y: in[1], Z: in[2]})
		return ok && w.In.Place(in)
	})
	return w
}

// waitVillage is Wait with the villages of chunk 0,0 ticked, as a server's worlds do.
func (w *raidWorld) waitVillage(t *testing.T, cond func(r *world.Region) bool) {
	t.Helper()
	w.Wait(t, func(r *world.Region) bool {
		w.HostIn.TickVillages(r, mcdb.ChunkPos{})
		return cond(r)
	})
}

// feet is where the player's feet are, as the villages take a place.
func (w *raidWorld) feet() behavior.Vec3 {
	p := w.Player.Position()
	return behavior.Vec3{X: p[0], Y: p[1], Z: p[2]}
}

// startRaid starts a raid on the village the player is nearest to. Runs: r's region.
func (w *raidWorld) startRaid(r *world.Region) {
	v, _ := w.villages.NearestView(w.feet(), -1)
	w.villages.StartRaid(r, v.Bounds().Min)
}

// raiderTypes are the mobs of a raid.
var raiderTypes = map[string]bool{
	entityname.Pillager: true, entityname.Vindicator: true, entityname.Ravager: true,
	entityname.Witch: true, entityname.EvocationIllager: true,
}

// raiders are the raid's mobs in r.
func raiders(r *world.Region) (l []*player.Mob) {
	for _, e := range r.AppendEntities(nil) {
		if m, ok := e.Owner().(*player.Mob); ok && !playertest.Mob(m).Gone() && raiderTypes[playertest.Mob(m).Brain.Type()] {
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
	var end *player.RaidEndEvent
	w := openRaid(t, func(s *player.Setup) {
		if err := player.OnRaidWave(s, func(*player.RaidWaveEvent) { waves++ }, player.Normal); err != nil {
			t.Error(err)
		}
		if err := player.OnRaidEnd(s, func(e *player.RaidEndEvent) { end = &player.RaidEndEvent{Raid: e.Raid, Heroes: slices.Clone(e.Heroes)} }, player.Normal); err != nil {
			t.Error(err)
		}
	})
	w.Run(func(r *world.Region) {
		v, _ := w.villages.NearestView(w.feet(), -1)
		b := v.Bounds()
		*w.In.RaidOmen = &behavior.Pos{X: int32(b.Min.X), Y: int32(b.Min.Y), Z: int32(b.Min.Z)}
		w.In.RaidOmenExpired()
		if len(w.villages.Raids()) != 1 || w.villages.StartRaid(r, b.Min) {
			t.Error("not one raid")
		}
	})
	fighting := func(*world.Region) bool {
		l := w.villages.Raids()
		return len(l) == 1 && l[0].State == raid.Fight
	}
	w.waitVillage(t, fighting)
	w.Run(func(r *world.Region) {
		if got := w.villages.Raids()[0]; got.Raiders != 4 || got.Waves != 3 || got.Bar != 1 {
			t.Errorf("first wave %+v", got)
		}
		st, dim := &regiontest.LevelStore{Keys: map[string][]byte{}}, mcdb.Overworld
		if err := w.villages.Save(st, dim); err != nil {
			t.Fatal(err)
		}
		pois, err := village.Vanilla()
		if err != nil {
			t.Fatal(err)
		}
		again := village.NewManager(w.HostIn.VillageEnv(), pois, func(int32) int32 { return 0 })
		if err := again.Load(st, dim); err != nil {
			t.Fatal(err)
		}
		if l := again.Raids(); len(l) != 1 || l[0].Raiders != 4 || l[0].State != raid.Fight || l[0].Area != w.villages.Raids()[0].Area {
			t.Errorf("loaded %+v", l)
		}
	})
	w.waitVillage(t, func(r *world.Region) bool {
		for _, m := range raiders(r) {
			if !playertest.Mob(m).Brain.IsDweller() {
				t.Error("a raider is no dweller of the village")
			}
			playertest.Mob(m).LeaveVillage(r, w.Player)
			m.Remove()
		}
		l := w.villages.Raids()
		return len(l) == 1 && l[0].Status == raid.Won
	})
	w.Run(func(*world.Region) {
		if waves != 3 || end == nil || end.Raid.Status != raid.Won || !slices.Equal(end.Heroes, []int64{*w.In.UniqueID}) || w.In.Queued() == 0 {
			t.Errorf("%d waves, end %+v, %d things to tell the hero", waves, end, w.In.Queued())
		}
	})
	// The villager lets off rockets of one bursting star.
	w.waitVillage(t, func(r *world.Region) bool {
		for _, e := range r.AppendEntities(nil) {
			if f, ok := e.Owner().(*player.FireworkRocket); ok {
				rocket, _ := f.Item().Tag[player.RocketTag].(map[string]any)
				l, _ := rocket[player.RocketExplosionsTag].([]any)
				if star, _ := l[0].(map[string]any); len(l) != 1 || star[player.StarShapeTag] != uint8(player.StarBurst) {
					t.Errorf("rocket %+v", f.Item())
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
	w := openRaid(t, nil)
	w.Run(func(r *world.Region) {
		w.startRaid(r)
	})
	w.waitVillage(t, func(r *world.Region) bool { return len(raiders(r)) == 4 })
	w.HostIn.Difficulty(player.DifficultyPeaceful)
	w.waitVillage(t, func(r *world.Region) bool { return w.villages.Raids() == nil && len(raiders(r)) == 0 })
}

// TestNoRaidCostsNothing checks a player's bar allocates nothing while there is no raid.
func TestNoRaidCostsNothing(t *testing.T) {
	w := openRaid(t, nil)
	w.Run(func(*world.Region) {
		if n := alloctest.PerCall(w.In.TickRaidBar); n != 0 {
			t.Errorf("%v allocations a tick", n)
		}
	})
}

// TestVillagersHide checks a bell sends a villager in for a while, and a raid until it is over.
func TestVillagersHide(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	hides := func(r *world.Region) (raided, rung bool) {
		for _, e := range r.AppendEntities(nil) {
			if m, ok := e.Owner().(*player.Mob); ok && playertest.Mob(m).Brain.Type() == entityname.VillagerV2 {
				raided, rung, _ = playertest.Mob(m).Brain.Hide()
			}
		}
		return raided, rung
	}
	w.Run(func(r *world.Region) {
		w.Host.BellHeard(r, world.BlockAt(w.Player.Position().Add(mgl32.Vec3{0, villager.BellHeight + 3, 0})))
		if _, rung := hides(r); rung {
			t.Error("heard a bell far above")
		}
		w.Host.BellHeard(r, world.BlockAt(w.Player.Position()))
		if raided, rung := hides(r); raided || !rung {
			t.Error("did not hear the bell")
		}
	})
	w.waitVillage(t, func(r *world.Region) bool { _, rung := hides(r); return !rung })
	w.Run(func(r *world.Region) {
		w.startRaid(r)
	})
	w.waitVillage(t, func(r *world.Region) bool { raided, _ := hides(r); return raided })
	w.HostIn.Difficulty(player.DifficultyPeaceful)
	w.waitVillage(t, func(r *world.Region) bool { raided, _ := hides(r); return !raided && w.villages.Raids() == nil })
}

// TestSoundTheAlarm checks a bell that sends a villager in tells the player so while raiders are
// about, once a raid, and not without a raid.
func TestSoundTheAlarm(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	told := 0
	w.Run(func(*world.Region) {
		*w.In.Unsent = func(pk packet.Packet) {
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
	// ringLimit is well past the wait for a first wave and a villager's time in hiding, in ticks.
	const ringLimit = 2400
	// ring rings until the villager looked up from hiding ticks times.
	ring := func(ticks int, enough func() bool) {
		w.waitVillage(t, func(r *world.Region) bool {
			for _, e := range r.AppendEntities(nil) {
				if m, ok := e.Owner().(*player.Mob); ok && playertest.Mob(m).Brain.Type() == entityname.VillagerV2 {
					playertest.Mob(m).Brain.SetHide(false, false) // no raid sent it in before the bell
					m.SetHealth(m.MaxHealth())                    // and no raider ends it before it hears one
				}
			}
			w.Host.BellHeard(r, world.BlockAt(w.Player.Position()))
			w.In.RunQueued()
			if ticks--; ticks < -ringLimit {
				t.Fatalf("told %d times after %d ticks of ringing", told, ringLimit)
			}
			return ticks <= 0 && enough()
		})
	}
	always := func() bool { return true }
	ring(40, always)
	if told != 0 {
		t.Fatalf("told %d times without a raid", told)
	}
	// The bell rings on from before the first wave: a villager the raid sent in no longer minds it.
	w.Run(func(r *world.Region) { w.startRaid(r) })
	ring(0, func() bool { return told > 0 })
	ring(40, always)
	if told != 1 {
		t.Errorf("told %d times in one raid, want once", told)
	}
}
