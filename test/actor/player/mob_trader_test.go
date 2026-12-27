package player_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/trader"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// mobsOf are the mobs of a type in r.
func mobsOf(r *world.Region, typ string) (l []*player.Mob) {
	for _, e := range r.AppendEntities(nil) {
		if m, ok := e.Owner().(*player.Mob); ok && !playertest.Mob(m).Gone() && playertest.Mob(m).Brain.Type() == typ {
			l = append(l, m)
		}
	}
	return l
}

// keptAway is farther than a player keeps a trader from being replaced, and still close enough to the
// village for the next one to come to its bell.
const keptAway = trader.KeepRange + 4

// TestWanderingTraderComes checks a trader due comes to the bell of the player's village with two
// llamas on leads, that the player next to him keeps the next one away, and that he is replaced,
// llamas and all, when nobody is near.
func TestWanderingTraderComes(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	*w.HostIn.Overworld = w.Dim
	w.HostIn.Rules().DoMobSpawning = true
	bell, _ := w.Blocks.Block(blockname.Bell)
	at := cube.Pos{12, int(w.feet().Y), 12}
	w.Run(func(r *world.Region) {
		r.SetBlock(at, 0, bell)
		w.In.PublishState()
	})
	w.waitVillage(t, func(*world.Region) bool {
		got, ok := w.villages.NearestBell(w.feet(), 0)
		return ok && got == at
	})
	step := func(cond func(r *world.Region) bool) {
		w.Wait(t, func(r *world.Region) bool {
			w.HostIn.TickTraders()
			return cond(r)
		})
	}
	w.HostIn.DueTrader()
	var first *player.Mob
	step(func(r *world.Region) bool {
		l := mobsOf(r, entityname.WanderingTrader)
		if len(l) == 0 {
			return false
		}
		first = l[0]
		p := first.Entity().Position()
		if d := math.Hypot(float64(p[0])-float64(at[0]), float64(p[2])-float64(at[2])); d > 3 {
			t.Errorf("came %.1f blocks from the bell", d)
		}
		return true
	})
	step(func(r *world.Region) bool { return len(mobsOf(r, entityname.TraderLlama)) == 2 })
	w.Run(func(r *world.Region) {
		for _, l := range mobsOf(r, entityname.TraderLlama) {
			if got := playertest.Mob(l).Brain.LeashHolder(); int64(got) != first.Entity().UniqueID() {
				t.Errorf("llama led by %d", got)
			}
		}
	})
	w.HostIn.DueTrader()
	for range 20 {
		w.HostIn.TickTraders()
		w.Run(func(r *world.Region) {
			if l := mobsOf(r, entityname.WanderingTrader); len(l) != 1 || l[0] != first {
				t.Errorf("%d traders with a player near the first", len(l))
			}
		})
	}
	// Away from everybody he makes room for the next.
	w.Run(func(*world.Region) {
		if !w.In.Place(mgl32.Vec3{float32(at[0]) - keptAway, float32(at[1]), float32(at[2])}) {
			t.Error("player not moved")
		}
		w.In.PublishState()
	})
	step(func(r *world.Region) bool {
		l, llamas := mobsOf(r, entityname.WanderingTrader), mobsOf(r, entityname.TraderLlama)
		return len(l) == 1 && l[0] != first && len(llamas) == 2
	})
}
