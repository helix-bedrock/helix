package image_test

import (
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/debug/playback/image"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

const (
	// floorY is the lowest height a flat world's things stand at, sceneHeight how high the scenes reach above it.
	floorY, sceneHeight = -60, 16
	// sceneSide is the side in blocks of the square around 0, 0 that is compared.
	sceneSide = 48
	// ticks is how long each scene runs, blocksEvery the ticks between two comparisons of every block: the ones between are
	// compared by how often each chunk changed (world.Held.Sum).
	ticks, blocksEvery = 300, 30
)

// scenes are the scenes run twice, by name: the commands that build each.
func scenes() map[string][]string {
	return map[string][]string{
		"redstone": {
			"setblock 0 -60 0 redstone_block", "setblock 1 -60 0 observer [\"minecraft:facing_direction\"=\"west\"]",
			"setblock 5 -60 5 observer [\"minecraft:facing_direction\"=\"east\"]", "setblock 6 -60 5 observer [\"minecraft:facing_direction\"=\"west\"]",
			"setblock 5 -60 6 sticky_piston [\"facing_direction\"=1]", "setblock 5 -59 6 slime", "setblock 5 -58 6 stone", "setblock 4 -60 5 redstone_wire",
			"setblock 5 -60 4 dispenser [\"facing_direction\"=2]", "replaceitem block 5 -60 4 slot.container 0 arrow 64",
		},
		"tnt": {
			"fill 8 -60 8 12 -56 12 stone", "fill 9 -59 9 11 -57 11 tnt", "fill 8 -55 8 12 -52 12 sand", "setblock 8 -58 10 redstone_block", "summon tnt 10 -45 10",
		},
		"items": {
			"fill 0 -50 0 4 -48 4 gravel", "setblock 2 -60 2 hopper", "setblock 2 -58 2 chest",
			"replaceitem block 2 -58 2 slot.container 0 stone 64", "fill -8 -60 -8 -4 -60 -4 water", "setblock -6 -56 -6 stone",
			"setblock -6 -56 -6 air destroy", "summon arrow -10 -50 -10", "summon xp_orb -9 -55 -9",
		},
		"mobs": {
			"summon cow 0 -60 0", "summon sheep 3 -60 0", "summon chicken 0 -60 3", "summon zombie -6 -60 0", "summon iron_golem -10 -60 0",
			"summon bat 5 -55 5", "summon villager 9 -60 9",
		},
		// What rolls on its own: shots, a boat's waves, lightning, weathering, dripstone and orbs over lava.
		"rolls": {
			"gamerule randomtickspeed 300", "time set midnight", "summon skeleton -6 -60 -6", "summon iron_golem 2 -60 -6", "summon witch 8 -60 -8",
			"fill 10 -60 4 14 -60 8 water", "summon boat 12 -59 6", "summon lightning_bolt 4 -60 12", "fill -12 -60 6 -8 -58 10 copper_block",
			"fill -16 -50 -16 -14 -50 -14 dripstone_block", "fill -16 -51 -16 -14 -51 -14 pointed_dripstone [\"hanging\"=true]", "fill -16 -49 -16 -14 -49 -14 water",
			"fill -4 -60 14 -2 -60 16 lava", "summon xp_orb -3 -58 15", "summon xp_orb -3 -57 15",
		},
	}
}

// tickState is what a tick left: every entity, and the blocks as one number.
type tickState struct {
	entities []string
	blocks   uint64
}

// stateOf reads the state of the held world.
func stateOf(h *world.Held, blocks bool) tickState {
	s := tickState{blocks: h.Sum()}
	if !blocks {
		return s.withEntities(h)
	}
	sum := fnv.New64a()
	r, ok := h.Regions()[0], len(h.Regions()) > 0
	if !ok {
		return s
	}
	for x := -sceneSide / 2; x < sceneSide/2; x++ {
		for z := -sceneSide / 2; z < sceneSide/2; z++ {
			for y := floorY; y < floorY+sceneHeight; y++ {
				b, _ := r.Block(cube.Pos{x, y, z}, 0)
				_, _ = sum.Write([]byte{byte(b), byte(b >> 8), byte(b >> 16), byte(b >> 24)})
			}
		}
	}
	s.blocks ^= sum.Sum64()
	return s.withEntities(h)
}

// withEntities adds every entity to s.
func (s tickState) withEntities(h *world.Held) tickState {
	for _, r := range h.Regions() {
		for _, e := range r.AppendEntities(nil) {
			s.entities = append(s.entities, fmt.Sprintf("%d %T %v %v %v", e.RuntimeID(), e.Owner(), e.Position(), e.Rotation(), velocity(e)))
		}
	}
	return s
}

// TestRepeats runs each scene, puts the world back and runs it again: every tick must come out the same.
func TestRepeats(t *testing.T) {
	for name, lines := range scenes() {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			w, err := sim.Start(ctx, sim.Config{Cores: 1}, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := w.Close(); err != nil {
					t.Error(err)
				}
			}()
			w.Dim.Scheduler().Freeze()
			for _, line := range append([]string{"gamerule domobspawning false", "gamerule doweathercycle false", "gamerule dodaylightcycle false"}, lines...) {
				if out := w.Server.RunCommandAndWait(line).Messages(); len(out) == 0 || !out[0].Success {
					t.Fatalf("%s: %+v", line, out)
				}
			}
			h, ok := w.Dim.Hold()
			if !ok {
				t.Fatal("the dimension closed")
			}
			defer h.Release()
			hostTick, release, ok := w.Host.HoldClock()
			if !ok {
				t.Fatal("the server stopped")
			}
			defer release()
			start := time.Now()
			h.Quiet()
			var img *image.Image
			w.Host.Still(func() { img, err = image.Take(image.WorldRules(0), nil, w.Dim, w.Host) })
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("image: %d kB in %v, regions %d", img.Size()>>10, time.Since(start), len(h.Regions()))
			var top strings.Builder
			for i, ty := range img.Types() {
				if i == 8 {
					break
				}
				fmt.Fprintf(&top, "%s x%d %dkB; ", ty.Type, ty.Count, ty.Bytes>>10)
			}
			t.Log(top.String())
			run := func() []tickState {
				out := make([]tickState, 0, ticks)
				for i := range ticks {
					world.Tick(h)
					hostTick()
					h.Quiet()
					out = append(out, stateOf(h, i%blocksEvery == blocksEvery-1))
				}
				return out
			}
			first := run()
			happened(t, first)
			start = time.Now()
			w.Host.Still(func() { err = img.Restore() })
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("restored in %v; the first run ended with %d entities, blocks changed: %v", time.Since(start), len(first[ticks-1].entities), first[0].blocks != first[ticks-1].blocks)
			compare(t, first, run())
		})
	}
}

// velocity is how fast what e shows moves, nothing when it has no velocity.
func velocity(e *world.Entity) any {
	if v, ok := e.Owner().(interface{ Velocity() mgl32.Vec3 }); ok {
		return v.Velocity()
	}
	return nil
}

// happened fails a scene in which less than a tenth of the ticks changed anything: two runs of nothing are always equal.
func happened(t *testing.T, states []tickState) {
	t.Helper()
	changed := 0
	for i := 1; i < len(states); i++ {
		if states[i].blocks != states[i-1].blocks || !slices.Equal(states[i].entities, states[i-1].entities) {
			changed++
		}
	}
	t.Logf("%d of %d ticks changed something", changed, len(states))
	if changed < len(states)/10 {
		t.Error("too little happened to compare")
	}
}

// compare reports the first tick the runs differ in, and what differs.
func compare(t *testing.T, first, second []tickState) {
	t.Helper()
	for i := range first {
		a, b := first[i], second[i]
		differs := a.blocks != b.blocks
		if a.blocks != b.blocks {
			t.Errorf("tick %d: blocks differ", i+1)
		}
		for n := range max(len(a.entities), len(b.entities)) {
			at := func(l []string) string {
				if n < len(l) {
					return l[n]
				}
				return "none"
			}
			if at(a.entities) != at(b.entities) {
				differs = true
				t.Errorf("tick %d: entity %q, the second time %q", i+1, at(a.entities), at(b.entities))
				break
			}
		}
		if differs {
			return
		}
	}
}
