package sim_test

import (
	"context"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/world/mcdb"
)

// modesPlugin listens to real players moving in each listener mode: where the move
// happens, scoped to a dimension, and on the global owner.
type modesPlugin struct {
	helix.Plugin
	region, overworld, nether, global, globalNether atomic.Int64
	// The mistakes: a region listener on the global owner, a Global one elsewhere, and two
	// Global listeners running at once.
	regionOnGlobal, globalElsewhere, overlap atomic.Int64
	busy                                     atomic.Bool
}

func (*modesPlugin) Info() helix.Info {
	return helix.Info{Name: "Modes", Description: "Listens in every mode."}
}

// onGlobal reports whether the caller runs on the global owner's goroutine.
func onGlobal() bool { return strings.Contains(string(debug.Stack()), "(*global).loop") }

func (p *modesPlugin) Setup(s *helix.Setup) error {
	listen := func(fn func(e *player.MoveEvent), prio player.Priority, opts ...player.ListenOption) error {
		return player.OnMove(s.Player, fn, prio, opts...)
	}
	for _, err := range []error{
		listen(func(*player.MoveEvent) {
			p.region.Add(1)
			if onGlobal() {
				p.regionOnGlobal.Add(1)
			}
		}, player.Normal),
		listen(func(*player.MoveEvent) { p.overworld.Add(1) }, player.Normal, player.InDimension(mcdb.Overworld)),
		listen(func(*player.MoveEvent) { p.nether.Add(1) }, player.Normal, player.InDimension(mcdb.Nether)),
		listen(func(*player.MoveEvent) {
			if !p.busy.CompareAndSwap(false, true) {
				p.overlap.Add(1)
			}
			if !onGlobal() {
				p.globalElsewhere.Add(1)
			}
			p.global.Add(1)
			p.busy.Store(false)
		}, player.Monitor, player.Global()),
		listen(func(*player.MoveEvent) { p.globalNether.Add(1) }, player.Monitor, player.Global(), player.InDimension(mcdb.Nether)),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

// Real players walking: region listeners run in the regions, scoped ones only for their
// dimension, and the Global listener on the global owner, one move at a time, until it has
// heard every move the regions heard.
func TestListenerModes(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	p := &modesPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{p}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	bots, err := w.JoinBots(ctx, 3, player.GameModeSurvival)
	if err != nil {
		t.Fatal(err)
	}
	bots.Drive(w, sim.Walker)
	eventually(t, "moves in the regions and on the global owner", func() bool {
		return p.region.Load() > 200 && p.global.Load() > 100 && p.overworld.Load() > 100
	})
	bots.Close()
	eventually(t, "the global owner to hear every move", func() bool {
		n := p.region.Load()
		return n > 0 && p.global.Load() == n
	})
	if n, o := p.region.Load(), p.overworld.Load(); o > n {
		t.Errorf("the overworld listener heard %d moves of %d", o, n)
	}
	for name, n := range map[string]int64{
		"nether listener calls":                 p.nether.Load(),
		"Global nether listener calls":          p.globalNether.Load(),
		"region listener calls on global owner": p.regionOnGlobal.Load(),
		"Global listener calls elsewhere":       p.globalElsewhere.Load(),
		"Global listener calls at once":         p.overlap.Load(),
	} {
		if n != 0 {
			t.Errorf("%d %s, want 0", n, name)
		}
	}
}
