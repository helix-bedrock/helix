package sim_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/world/cube"
)

const (
	// crashDirEnv makes the test binary the server that TestKilledServer kills, in this folder.
	crashDirEnv = "HELIX_TEST_CRASH_DIR"
	// crashReady is the line it prints once its machines run.
	crashReady = "machines run"
	// crashFound begins the line it prints before that, with the items it found in the world.
	crashFound = "found"
)

// crashScene is machines that pass items on over chunk and region borders, a different item in each, and the
// commands that switch their power on and off.
func crashScene() (scene midway, want map[string]int, on, off []string) {
	scene = midway{corner: cube.Pos{-16, 99, 0}, size: [3]int32{48, 6, 32}}
	want = map[string]int{}
	add := func(format string, args ...any) { scene.start = append(scene.start, fmt.Sprintf(format, args...)) }
	hold := func(x, y, z int, item string, n int) {
		add("replaceitem block %d %d %d slot.container 0 %s %d", x, y, z, item, n)
		want["minecraft:"+item] += n
	}
	power := func(x, y, z int) {
		on = append(on, fmt.Sprintf("setblock %d %d %d redstone_block", x, y, z))
		off = append(off, fmt.Sprintf("setblock %d %d %d air", x, y, z))
	}
	add("fill -16 99 0 31 99 31 bedrock")
	// Rings of hoppers, two rows each, over the borders at x = 0 and x = 16.
	const down, north, south, west, east = 0, 2, 3, 4, 5
	hopper := func(x, y, z, facing int) { add("setblock %d %d %d hopper [\"facing_direction\"=%d]", x, y, z, facing) }
	for i, item := range []string{"diamond", "emerald"} {
		x0, z := 16*i-3, 2
		for x := x0; x < x0+5; x++ {
			hopper(x, 100, z, east)
			hopper(x+1, 100, z+1, west)
		}
		hopper(x0+5, 100, z, south)
		hopper(x0, 100, z+1, north)
		hold(x0, 100, z, item, 60)
		hold(x0+3, 100, z+1, item, 60)
	}
	// Droppers that throw over the border into hoppers above a chest, between walls.
	for i, item := range []string{"gold_ingot", "iron_ingot"} {
		x, z := 16*i-1, 8
		add("fill %d 100 %d %d 104 %d glass", x-1, z-1, x+5, z+1)
		add("fill %d 101 %d %d 103 %d air", x+1, z, x+4, z)
		for h := x + 1; h < x+4; h++ {
			hopper(h, 100, z, east)
		}
		add("setblock %d 100 %d chest", x+4, z)
		add("setblock %d 102 %d dropper [\"facing_direction\"=%d]", x, z, east)
		hold(x, 102, z, item, 64)
		power(x, 103, z)
	}
	// Sticky pistons that carry a chest and a barrel over the border and back.
	for i, item := range []string{"coal", "redstone"} {
		x, z := 16*i-3, 13
		add("setblock %d 101 %d sticky_piston [\"facing_direction\"=4]", x, z)
		add("setblock %d 101 %d slime", x+1, z)
		add("setblock %d 101 %d chest", x+2, z)
		add("setblock %d 101 %d barrel", x+1, z+1)
		hold(x+2, 101, z, item, 64)
		hold(x+1, 101, z+1, item, 64)
		power(x-1, 101, z)
	}
	return scene, want, on, off
}

// TestCrashServer is the server that TestKilledServer kills; alone it does nothing.
func TestCrashServer(t *testing.T) {
	dir := os.Getenv(crashDirEnv)
	if dir == "" {
		t.Skip("run by TestKilledServer")
	}
	scene, _, on, off := crashScene()
	w, err := sim.Start(t.Context(), sim.Config{Dir: dir}, 128)
	if err != nil {
		t.Fatal(err)
	}
	w.Dim.Scheduler().Freeze()
	fmt.Println(crashFound, itemCounts(midwayState(t.Context(), t, w, scene)))
	w.Dim.Scheduler().Unfreeze()
	fmt.Println(crashReady)
	for {
		runLines(t, w, on)
		time.Sleep(200 * time.Millisecond)
		runLines(t, w, off)
		time.Sleep(200 * time.Millisecond)
	}
}

// TestKilledServer kills a server while items move between chunks, at a different moment each time, and starts it
// again: the world opens and every item is there exactly once.
func TestKilledServer(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	dir := t.TempDir()
	scene, want, _, _ := crashScene()
	start := func() *sim.World {
		w, err := sim.Start(ctx, sim.Config{Dir: dir}, 128)
		if err != nil {
			t.Fatal(err)
		}
		w.Dim.Scheduler().Freeze()
		return w
	}
	w := start()
	runLines(t, w, scene.start)
	sprint(t, w.Dim.Scheduler(), 1)
	check := func(when string, got any) {
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	check("before", itemCounts(midwayState(ctx, t, w, scene)))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	// Each server tells what it found: what the kill before it left.
	for i := range 4 {
		found := runAndKill(ctx, t, "TestCrashServer", dir, time.Duration(700+530*i)*time.Millisecond)
		check(fmt.Sprint("found by server ", i), strings.TrimPrefix(found, crashFound+" "))
	}
	w = start()
	check("after the last kill", itemCounts(midwayState(ctx, t, w, scene)))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

// runAndKill runs the server of the test named server in dir and kills it a while after its machines run. It gives the
// last line the server printed before that.
func runAndKill(ctx context.Context, t *testing.T, server, dir string, after time.Duration) (found string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+server+"$") //nolint:gosec // this test binary
	cmd.Env = append(os.Environ(), crashDirEnv+"="+dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := false
	var said strings.Builder
	for lines := bufio.NewScanner(out); !ready && lines.Scan(); {
		if ready = lines.Text() == crashReady; !ready {
			found = lines.Text()
			said.WriteString(found + "\n")
		}
	}
	if ready {
		time.Sleep(after)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Error(err)
	}
	_ = cmd.Wait() // it was killed
	if !ready {
		t.Fatalf("the server did not start:\n%s", said.String())
	}
	return found
}

// itemCounts adds up the items of a midwayState, in blocks and lying about.
func itemCounts(state map[string]string) map[string]int {
	counts := map[string]int{}
	for k, v := range state {
		held, times := v, 1
		if n, err := strconv.Atoi(v); err == nil {
			held, times = k, n
		}
		for word := range strings.FieldsSeq(held) {
			if name, count, ok := strings.Cut(word, "*"); ok {
				n, _ := strconv.Atoi(count)
				counts[name] += n * times
			}
		}
	}
	return counts
}
