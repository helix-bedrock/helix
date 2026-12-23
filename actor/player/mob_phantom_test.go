package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// savedPlayer is a player store that gives one player's data.
type savedPlayer struct {
	mcdb.PlayerStore
	data map[string]any
}

func (s savedPlayer) LoadPlayer(mcdb.PlayerIDs) (map[string]any, bool, error) {
	return s.data, true, nil
}

// nightWorld is a frozen world with mobs and a player in survival in its overworld.
func nightWorld(t *testing.T) (*Player, *world.Dimension) {
	t.Helper()
	p, d := apiWorldOf(t, nil, true)
	p.s.setUpMobs()
	p.flush = func() {}
	freeze(d)
	p.s.overworld, p.gameMode = d, GameModeSurvival
	return p, d
}

// TestTimeSinceRest checks when the time without sleep counts, stands still and starts again, and that it is saved.
func TestTimeSinceRest(t *testing.T) {
	t.Parallel()
	p, d := nightWorld(t)
	onRegion(d, func(r *world.Region) {
		bed := cube.Pos{3, 20, 8}
		setNamed(t, p, r, bed, blockname.Bed, map[string]any{statename.HeadPieceBit: uint8(1)})
		p.lieDown(r, bed)
		since := func(what string, want int32) {
			t.Helper()
			if got := p.sleep.sinceRest.Load(); got != want {
				t.Errorf("%s: %d ticks, want %d", what, got, want)
			}
		}
		rules := *p.s.rules()
		rules.DoInsomnia = true
		p.s.ruleSet.Store(&rules)
		p.sleep.sinceRest.Store(500)
		p.countSinceRest()
		since("asleep", restedTicks)
		p.StopSleeping()
		p.countSinceRest()
		p.countSinceRest()
		since("awake", restedTicks+2)
		p.gameMode = GameModeSpectator
		p.countSinceRest()
		since("spectating", restedTicks+2)
		p.gameMode = GameModeSurvival
		data := p.saveCopy(p.entity.Position(), p.entity.Rotation())
		p.sleep.sinceRest.Store(0)
		p.s.playerStore = savedPlayer{data: data}
		if _, _, _, err := p.load(); err != nil {
			t.Error(err)
		}
		since("saved", restedTicks+2)
		off := rules
		off.DoInsomnia = false
		p.s.ruleSet.Store(&off)
		p.countSinceRest()
		since("without the rule", restedTicks)
		p.sleep.sinceRest.Store(500)
		p.s.handlers.movement = applyMovement
		vanillaRespawn(p, p.entity.Position())
		since("respawned", restedTicks)
	})
}

// TestPhantomsSeePlayers checks what the natural spawner is told of players without sleep and of phantoms near.
func TestPhantomsSeePlayers(t *testing.T) {
	t.Parallel()
	p, d := nightWorld(t)
	p.s.global = newGlobal(func(v any, _ []byte) { t.Errorf("global owner panicked: %v", v) })
	t.Cleanup(p.s.global.close)
	p.s.global.call(func() { p.s.global.add(p) })
	at := mgl32.Vec3{8, 40, 8}
	var m *Mob
	onRegion(d, func(r *world.Region) { m, _ = p.s.SpawnMobEvent(d, entityname.Phantom, at, 0, "") })
	if m == nil {
		t.Fatal("no phantom")
	}
	waitRegion(t, d, func(*world.Region) bool { return m.entity.Region() != nil })
	onRegion(d, func(r *world.Region) {
		p.sleep.sinceRest.Store(500)
		p.publishState()
		w := spawnWorld{s: p.s, r: r, d: d}
		var seen []spawn.Sleeper
		w.Players(func(s spawn.Sleeper) bool { seen = append(seen, s); return true })
		eyes := p.entity.Position()
		const threeDays = 72000
		if want := (spawn.Sleeper{Pos: path.Vec3{X: eyes[0], Y: eyes[1], Z: eyes[2]}, SinceRest: 500, Insomnia: threeDays}); len(seen) != 1 || seen[0] != want {
			t.Errorf("players %v, want %v", seen, want)
		}
		around := func(y float32) path.Box {
			return path.Box{Min: path.Vec3{X: 0, Y: y, Z: 0}, Max: path.Vec3{X: 16, Y: y + 10, Z: 16}}
		}
		if near, far, cows := w.MobsIn(around(35), entityname.Phantom), w.MobsIn(around(80), entityname.Phantom), w.MobsIn(around(35), entityname.Cow); near != 1 || far != 0 || cows != 0 {
			t.Errorf("%d phantoms near, %d far, %d cows", near, far, cows)
		}
	})
}
