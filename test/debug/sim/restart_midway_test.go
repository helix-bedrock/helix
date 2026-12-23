package sim_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// midway is a scene to stop in the middle: commands, and the box the end is looked at in.
type midway struct {
	// before sets it up and runs for set ticks, when there is any; start sets it going, all at once in a frozen world.
	before, start []string
	set           int64
	// corner and size are the box.
	corner cube.Pos
	size   [3]int32
}

// midwayScene is the commands that set the scene of TestRestartMidway going, all at once in a frozen
// world. Each thing stands 4 blocks from the next on a bedrock floor.
var midwayScene = []string{
	"fill 0 99 0 63 99 15 bedrock",
	// A block falling onto the ground, one onto a torch (its item), and lit TNT beside glass, between
	// walls that keep its blast from the rest.
	"setblock 2 112 2 sand", "setblock 6 100 2 torch", "setblock 6 112 2 gravel",
	"fill 12 100 0 12 107 8 bedrock", "fill 16 100 0 16 107 8 bedrock",
	"fill 13 100 1 15 100 3 glass", "summon tnt 14 104 2",
	// Machines: a furnace, a brewing stand, a hopper emptying a chest.
	"setblock 18 100 2 furnace", "replaceitem block 18 100 2 slot.container 0 raw_iron 3", "replaceitem block 18 100 2 slot.container 1 coal 1",
	"setblock 22 100 2 brewing_stand", "replaceitem block 22 100 2 slot.container 0 nether_wart 1",
	"replaceitem block 22 100 2 slot.container 1 potion 1", "replaceitem block 22 100 2 slot.container 4 blaze_powder 1",
	"setblock 26 100 2 chest", "setblock 26 101 2 hopper", "setblock 26 102 2 chest", "replaceitem block 26 102 2 slot.container 3 cobblestone 40",
	// A button that is pressed and a dispenser with power.
	"setblock 38 100 2 stone_button [\"button_pressed_bit\"=true,\"facing_direction\"=1]",
	"setblock 42 100 2 dispenser [\"facing_direction\"=1]", "replaceitem block 42 100 2 slot.container 0 snowball 4", "setblock 43 100 2 redstone_block",
	// Water running, concrete powder falling into it, a loose scaffold, leaves that decay.
	"setblock 46 100 2 water", "setblock 47 108 2 red_concrete_powder", "setblock 50 104 2 scaffolding",
	// Entities on others, items, orbs, shots.
	"summon minecart 54.5 100 2.5", "summon pig 54.5 100 2.5", "ride @e[type=pig] start_riding @e[type=minecart]",
	"summon arrow 58 110 2", "summon xp_orb 58 108 6", "summon armor_stand 62 106 2", "summon chest_boat 62 108 8",
	"summon ender_crystal 58 100 12",
}

// TestRestartMidway stops the server while blocks fall, TNT burns, and machines work, starts it
// again, and compares how everything ends with the same scene left alone: nothing is lost, doubled or stuck.
func TestRestartMidway(t *testing.T) {
	t.Parallel()
	restartMidway(t, midway{start: midwayScene, corner: cube.Pos{0, 99, 0}, size: [3]int32{64, 30, 16}}, 700, 1, 3, 9, 30)
}

// pistonScene is pistons that push (at x) and sticky ones that pull (32 blocks on), one kind every 8 blocks along z.
func pistonScene() midway {
	scene := midway{set: 20, corner: cube.Pos{-24, 99, 0}, size: [3]int32{64, 8, 64}, before: []string{"fill -24 99 0 39 99 63 bedrock"}}
	// Each row is what stands in front of the piston, which points along x.
	for i, row := range [][]string{
		{"gold_block", "chest"},
		{"slime", "chest", "gold_block", "barrel"},
		{"honey_block", "observer", "chest"},
		{"piston", "furnace", "torch"},
		{"slime", "hopper"},
	} {
		z := 8*i + 4
		for _, side := range []struct {
			x     int
			block string
		}{{-20, "piston"}, {-2, "piston"}, {12, "sticky_piston"}, {30, "sticky_piston"}} {
			line := fmt.Sprintf("setblock %d 100 %d %s [\"facing_direction\"=4]", side.x, z, side.block)
			scene.before = append(scene.before, line)
			for j, b := range row {
				at := fmt.Sprintf("%d 100 %d", side.x+1+j, z)
				scene.before = append(scene.before, "setblock "+at+" "+b)
				if slices.Contains([]string{"chest", "barrel", "furnace", "hopper"}, b) {
					scene.before = append(scene.before, "replaceitem block "+at+" slot.container 0 diamond 5")
				}
			}
			power := fmt.Sprintf("setblock %d 100 %d ", side.x-1, z)
			if side.block == "sticky_piston" {
				scene.before = append(scene.before, power+"redstone_block")
				scene.start = append(scene.start, power+"air")
			} else {
				scene.start = append(scene.start, power+"redstone_block")
			}
		}
	}
	return scene
}

// TestRestartPistons stops the server at each tick of a piston's push and pull: every block carried arrives with what it holds.
func TestRestartPistons(t *testing.T) {
	t.Parallel()
	restartMidway(t, pistonScene(), 40, 1, 2, 3, 4, 5, 6)
}

// restartMidway compares the scene after settled ticks with it stopped after each of stops ticks and started again.
func restartMidway(t *testing.T, scene midway, settled int64, stops ...int64) {
	t.Helper()
	want := midwayEnd(t, scene, settled)
	for _, at := range stops {
		got := midwayEnd(t, scene, at, settled)
		for _, k := range slices.Sorted(maps.Keys(want)) {
			if got[k] != want[k] {
				t.Errorf("stopped after %d ticks: %s is %q, want %q", at, k, got[k], want[k])
			}
		}
		for _, k := range slices.Sorted(maps.Keys(got)) {
			if _, ok := want[k]; !ok {
				t.Errorf("stopped after %d ticks: %s %q too much", at, k, got[k])
			}
		}
	}
}

// midwayEnd runs the scene for each of runs in ticks, with a restart between two of them, and tells what is
// there in the end by its place, entities by their kind.
func midwayEnd(t *testing.T, scene midway, runs ...int64) map[string]string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	conf := sim.Config{Dir: t.TempDir()}
	var end map[string]string
	for i, n := range runs {
		w, err := sim.Start(ctx, conf, 128)
		if err != nil {
			t.Fatal(err)
		}
		clock := w.Dim.Scheduler()
		clock.Freeze()
		if i == 0 {
			if len(scene.before) > 0 {
				runLines(t, w, scene.before)
				sprint(t, clock, scene.set)
			}
			runLines(t, w, scene.start)
		}
		sprint(t, clock, n)
		if i == len(runs)-1 {
			end = midwayState(ctx, t, w, scene)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return end
}

// runLines runs commands that must all succeed.
func runLines(t *testing.T, w *sim.World, lines []string) {
	t.Helper()
	for _, line := range lines {
		if out := w.Server.RunCommandAndWait(line).Messages(); len(out) == 0 || !out[0].Success {
			t.Errorf("%s: %+v", line, out)
		}
	}
}

// sprint runs exactly n ticks of a frozen world.
func sprint(t *testing.T, clock *world.Scheduler, n int64) {
	t.Helper()
	ran := make(chan world.SprintResult, 1)
	if err := clock.Sprint(n, func(res world.SprintResult) { ran <- res }); err != nil {
		t.Fatal(err)
	}
	if res := <-ran; !res.Complete {
		t.Fatalf("ran %d of %d ticks", res.Ran, n)
	}
}

// midwayState is what stands in the box of scene: blocks and what they hold by place, entities counted by kind.
func midwayState(ctx context.Context, t *testing.T, w *sim.World, scene midway) map[string]string {
	t.Helper()
	const name = "mystructure:midway"
	size, corner := scene.size, scene.corner
	done := make(chan error, 1)
	if err := w.Do(ctx, mcdb.ChunkPos{}, func(r *world.Region) {
		w.Host.SaveStructureFrom(r, name, corner, size, player.StructureSave{IncludeBlocks: true, IncludeEntities: true}, func(err error) { done <- err })
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	s, err := w.Host.Structure(name)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	items := func(v any) (all string) {
		list, _ := v.([]any)
		for _, e := range list {
			if m, ok := e.(map[string]any); ok && m[nbtkey.Name] != "" {
				all += fmt.Sprintf(" %v*%v", m[nbtkey.Name], m[nbtkey.Count])
			}
		}
		return all
	}
	for cell, b := range s.Layers[0] {
		z := cell % int(size[2])
		y := cell / int(size[2]) % int(size[1])
		pos := fmt.Sprintf("%d %d %d", corner[0]+cell/int(size[2])/int(size[1]), corner[1]+y, corner[2]+z)
		if b < 0 {
			continue
		}
		what := fmt.Sprint(s.Palette[b][nbtkey.BlockName], s.Palette[b][nbtkey.States])
		if data, ok := s.PositionData[int32(cell)]["block_entity_data"].(map[string]any); ok { //nolint:gosec // a small box
			what += items(data[nbtkey.Items])
			if carried, ok := data["movingEntity"].(map[string]any); ok {
				what += items(carried[nbtkey.Items])
			}
		}
		out[pos] = what
	}
	counts := map[string]int{}
	for _, e := range s.Entities {
		what := fmt.Sprint(e[nbtkey.Identifier])
		if it, ok := e[nbtkey.Item].(map[string]any); ok {
			what += items([]any{it})
		}
		if links, ok := e["LinksTag"].([]any); ok {
			what += fmt.Sprintf(" carrying %d", len(links))
		}
		counts[what]++
	}
	for k, n := range counts {
		out[k] = fmt.Sprint(n)
	}
	return out
}
