package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// bedWorld is a frozen world with a player in survival beside a bed on a stone floor.
type bedWorld struct {
	*playertest.World
	// head is the block of the bed's head, and beside the place next to it.
	head   cube.Pos
	beside mgl32.Vec3
}

// at is the place off away from the corner of the bed's head.
func (w *bedWorld) at(off mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{float32(w.head[0]), float32(w.head[1]), float32(w.head[2])}.Add(off)
}

// openBed opens a bedWorld; register adds listeners, nil for none.
func openBed(t *testing.T, register func(*player.Setup)) *bedWorld {
	t.Helper()
	foot := cube.Pos{3, 20, 8}
	w := &bedWorld{World: playertest.Open(t, player.Start{Register: register, Owned: true}), head: foot.Side(cube.FaceSouth)}
	w.beside = w.at(mgl32.Vec3{1.5, 0, 0.5})
	w.HostIn.SetUpMobs()
	*w.In.Flush = func() {}
	w.Freeze()
	*w.HostIn.Overworld, *w.In.GameMode = w.Dim, player.GameModeSurvival
	w.Run(func(r *world.Region) {
		regiontest.StoneFloor(t, r, w.Blocks, foot[1]-1)
		bed, _ := w.Blocks.Block(blockname.Bed)
		bed = blockuse.BedWithFacing(w.Blocks, bed, 0)
		r.SetBlock(foot, 0, bed)
		r.SetBlock(w.head, 0, blockuse.BedSet(w.Blocks, bed, blockuse.BedHead, true))
	})
	return w
}

// spawn puts a mob of that type at at and waits for it.
func (w *bedWorld) spawn(t *testing.T, typ string, at mgl32.Vec3) *player.Mob {
	t.Helper()
	var m *player.Mob
	w.Run(func(*world.Region) { m, _ = w.Host.SpawnMobEvent(w.Dim, typ, at, 0, "") })
	if m == nil {
		t.Fatal("no mob")
	}
	w.Wait(t, func(*world.Region) bool { return m.Entity().Region() != nil })
	return m
}

// A monster within 8 blocks across and 5 up or down of a bed keeps players out of it, not a cow,
// not in creative and not in a peaceful world.
func TestMonstersKeepPlayersUp(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		typ        string
		off        mgl32.Vec3
		mode       int32
		difficulty int32
		want       player.BedResult
	}{
		"near":     {entityname.Zombie, mgl32.Vec3{5, 0, 0}, player.GameModeSurvival, player.DifficultyHard, player.BedNotSafe},
		"above":    {entityname.Zombie, mgl32.Vec3{0, 4, 5}, player.GameModeSurvival, player.DifficultyHard, player.BedNotSafe},
		"far":      {entityname.Zombie, mgl32.Vec3{9, 0, 0}, player.GameModeSurvival, player.DifficultyHard, player.BedOK},
		"below":    {entityname.Zombie, mgl32.Vec3{0, -8, 0}, player.GameModeSurvival, player.DifficultyHard, player.BedOK},
		"cow":      {entityname.Cow, mgl32.Vec3{5, 0, 0}, player.GameModeSurvival, player.DifficultyHard, player.BedOK},
		"creative": {entityname.Zombie, mgl32.Vec3{5, 0, 0}, player.GameModeCreative, player.DifficultyHard, player.BedOK},
		"peaceful": {entityname.Zombie, mgl32.Vec3{5, 0, 0}, player.GameModeSurvival, player.DifficultyPeaceful, player.BedOK},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := openBed(t, nil)
			*w.In.GameMode = c.mode
			w.HostIn.Difficulty(c.difficulty)
			at := w.at(c.off)
			m := w.spawn(t, c.typ, at)
			w.Run(func(r *world.Region) {
				m.Entity().Apply(world.Movement{Pos: at})
				w.In.Place(w.beside)
				got, ok := w.In.Sleep(r, w.head, false)
				if asleep := w.Player.Sleeping(); !ok || got != c.want || asleep != (c.want == player.BedOK) {
					t.Errorf("answer %v (%v), want %v (asleep %v)", got, ok, c.want, asleep)
				}
			})
		})
	}
}

// Who sits in a cart gets off it to sleep.
func TestRiderSleeps(t *testing.T) {
	t.Parallel()
	w := openBed(t, nil)
	cart := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, w.at(mgl32.Vec3{2, 0, 0}))
	w.Wait(t, func(*world.Region) bool { return cart.Entity().Region() != nil })
	w.Run(func(r *world.Region) {
		w.In.Place(w.beside)
		if w.In.Mount(cart); w.In.Vehicle() == nil {
			t.Error("not riding")
			return
		}
		if got, ok := w.In.Sleep(r, w.head, false); !ok || got != player.BedOK || !w.Player.Sleeping() || w.In.Vehicle() != nil {
			t.Errorf("answer %v (%v), asleep %v, still riding %v", got, ok, w.Player.Sleeping(), w.In.Vehicle() != nil)
		}
	})
}

// asleep is openBed with the player lying in the bed.
func asleep(t *testing.T) *bedWorld {
	t.Helper()
	w := openBed(t, nil)
	w.Run(func(r *world.Region) {
		w.In.Place(w.beside)
		if got, ok := w.In.Sleep(r, w.head, false); !ok || got != player.BedOK {
			t.Errorf("answer %v, %v", got, ok)
		}
	})
	return w
}

// A hurt gets a sleeper out of bed, but not suffocating, which does not hurt one asleep.
func TestHurtWakes(t *testing.T) {
	t.Parallel()
	w := asleep(t)
	p := w.Player
	w.Run(func(*world.Region) {
		if p.TakeDamage(2, player.DamageSource{Cause: player.DamageSuffocation}); !p.Sleeping() || p.Health() != p.MaxHealth() {
			t.Errorf("after suffocating: asleep %v, health %v", p.Sleeping(), p.Health())
		}
		if p.TakeDamage(2, player.DamageSource{Cause: player.DamageMagic}); p.Sleeping() || p.Health() != p.MaxHealth()-2 {
			t.Errorf("after a hurt: asleep %v, health %v", p.Sleeping(), p.Health())
		}
	})
}

// A teleported sleeper is out of bed and stays where it was put.
func TestTeleportWakes(t *testing.T) {
	t.Parallel()
	w := asleep(t)
	p := w.Player
	w.Run(func(*world.Region) {
		to := w.at(mgl32.Vec3{6.5, 0, 0.5})
		if p.Teleport(nil, to, p.Entity().Rotation()); p.Sleeping() || p.Position() != to {
			t.Errorf("asleep %v, at %v, want %v", p.Sleeping(), p.Position(), to)
		}
		p.StopSleeping()
		if p.Position() != to {
			t.Errorf("put back to %v", p.Position())
		}
	})
}

// A sleeper whose pearl lands stays in bed, unhurt; awake, the same pearl moves it.
func TestPearlLeavesSleeper(t *testing.T) {
	t.Parallel()
	w := asleep(t)
	p := w.Player
	w.Run(func(*world.Region) {
		inBed, at := p.Position(), w.at(mgl32.Vec3{6.5, 0, 0.5})
		if w.In.PearlLanded(at); !p.Sleeping() || p.Position() != inBed || p.Health() != p.MaxHealth() {
			t.Errorf("asleep %v, at %v, want %v, health %v", p.Sleeping(), p.Position(), inBed, p.Health())
		}
		p.StopSleeping()
		if w.In.PearlLanded(at); p.Position() != at {
			t.Errorf("awake at %v, want %v", p.Position(), at)
		}
	})
}

// A plugin is told that monsters are near, and may let the player sleep all the same.
func TestBedEventTellsOfMonsters(t *testing.T) {
	t.Parallel()
	told := player.BedOK
	w := openBed(t, func(s *player.Setup) {
		if err := player.OnBedEnter(s, func(e *player.BedEnterEvent) { told, e.Result = e.Result, player.BedOK }, player.Normal); err != nil {
			t.Error(err)
		}
	})
	w.HostIn.Difficulty(player.DifficultyHard)
	w.spawn(t, entityname.Zombie, w.at(mgl32.Vec3{5, 0, 0}))
	w.Run(func(r *world.Region) {
		w.In.Place(w.beside)
		if got, ok := w.In.Sleep(r, w.head, false); told != player.BedNotSafe || !ok || got != player.BedOK {
			t.Errorf("the event said %v, the answer is %v (%v)", told, got, ok)
		}
	})
}
