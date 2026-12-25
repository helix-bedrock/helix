package sim_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/server/pack"
)

// functionPack is the behaviour pack of the function tests: its functions by name.
var functionPack = map[string]string{
	"count":    "scoreboard players add runs n 1\n",
	"twice":    "function count\nfunction count\n",
	"deep/one": "# a comment\nsay hi\nsay hi\n",
	"nothing":  "# only a comment\n",
	"bad":      "say fine\nnosuch\n",
	"forever":  "scoreboard players add runs n 1\nfunction forever\n",
	"where":    "setblock ~ ~ ~ gold_block\n",
	"every":    "scoreboard players add ticks n 1\n",
}

// functionWorld makes the folder of a world with functionPack and dialogueFile, and returns it.
func functionWorld(t *testing.T) string {
	t.Helper()
	const id = "11111111-2222-4333-8444-5555555555aa"
	dir := t.TempDir()
	world := filepath.Join(dir, "sim")
	files := map[string]string{
		pack.ListFile: `[{"pack_id":"` + id + `","version":[1,0,0]}]`,
		pack.Folder + "/p/manifest.json": `{"format_version":2,"header":{"name":"p","uuid":"` + id +
			`","version":[1,0,0]},"modules":[{"type":"data","uuid":"11111111-2222-4333-8444-5555555555ab","version":[1,0,0]}]}`,
		pack.Folder + "/p/functions/tick.json": `{"values":["every"]}`,
		pack.Folder + "/p/dialogue/d.json":     dialogueFile,
	}
	for name, lines := range functionPack {
		files[pack.Folder+"/p/functions/"+name+".mcfunction"] = lines
	}
	for name, text := range files {
		name = filepath.Join(world, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// functionServer starts a server on a functionWorld, with an objective n.
func functionServer(ctx context.Context, t *testing.T, dir string) *sim.World {
	t.Helper()
	w, err := sim.Start(ctx, sim.Config{Dir: dir}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// scoreIs waits until the console finds a score of n in a range.
func scoreIs(t *testing.T, w *sim.World, who, scores string) {
	t.Helper()
	last := ""
	defer func() {
		if t.Failed() {
			t.Log("last answer:", last)
		}
	}()
	eventually(t, who+" to have "+scores, func() bool {
		last = console(w, "scoreboard players test "+who+" n "+scores)
		return strings.HasPrefix(last, "+")
	})
}

// TestFunctionCommand checks /function and /schedule against answers recorded from BDS 1.26.70.
func TestFunctionCommand(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w := functionServer(ctx, t, functionWorld(t))
	defer func() { _ = w.Close() }()
	console(w, "scoreboard objectives add n dummy")
	scoreIs(t, w, "ticks", "3 *")
	const unknown = `-function.functionNameNotFound `
	runCommandCasesIn(t, w, []commandCase{
		{"function deep/one", `+function.success ["2"]`},
		{"function twice", `+function.success ["4"]`},
		{"execute as @s run function twice", `+function.success ["4"]`},
		{"function nothing", silent},
		{"function bad", unknown + `["bad"]`},
		{"function Twice", unknown + `["Twice"]`},
		{`function "a b"`, `-function.invalidCharacters ["a b" " "]`},
		{"gamerule functioncommandlimit 5", ""},
		{"function forever", `+function.success ["5"]`},
		{"schedule delay add nosuch 5t", unknown + `["nosuch"]`},
		{"schedule delay add count -1s", `-schedule.delay.negativeTime`},
		{"schedule clear count", `-schedule.clear.failure ["count"]`},
		{"schedule on_area_loaded add 90000 0 0 90005 0 5 count", `+schedule.functionQueued`},
		{"schedule on_area_loaded add tickingarea spot count", `+schedule.functionQueued`},
		{"schedule on_area_loaded add circle 90000 0 0 -1 count", `-generic.radiusNegative`},
		{"schedule on_area_loaded clear tickingarea SPOT count", `+schedule.tickingarea.func.clear.success ["1" "SPOT" "count"]`},
		{"schedule on_area_loaded clear tickingarea spot", `-schedule.tickingarea.clear.failure ["spot"]`},
		{"schedule on_area_loaded clear function count", `+schedule.clear.success ["1" "count"]`},
		{"schedule on_area_loaded add ~ ~ ~ ~ ~ ~ count", silent},
	})
	scoreIs(t, w, "runs", "8 8")
}

// TestScheduledFunctions checks that functions run at their time and once their area is there, after a
// restart too.
func TestScheduledFunctions(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dir := functionWorld(t)
	w := functionServer(ctx, t, dir)
	run := func(line string) {
		t.Helper()
		if got := console(w, line); strings.HasPrefix(got, "-") {
			t.Fatalf("%s: %s", line, got)
		}
	}
	run("scoreboard objectives add n dummy")
	run("schedule delay add count 2t")
	run("schedule delay add count 3t append")
	scoreIs(t, w, "runs", "2 2")
	run("schedule delay add count 0")
	scoreIs(t, w, "runs", "3 3")
	run("schedule delay add count 100t")
	run("execute positioned 900 100 900 run schedule on_area_loaded add tickingarea spot where")
	run("schedule on_area_loaded add 896 0 896 920 0 920 count")
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	w = functionServer(ctx, t, dir)
	defer func() { _ = w.Close() }()
	scoreIs(t, w, "runs", "4 4")
	run("tickingarea add 896 0 896 920 0 920 spot")
	scoreIs(t, w, "runs", "5 5")
	eventually(t, "the block of the function that waited", func() bool {
		return strings.HasPrefix(console(w, "testforblock 900 100 900 gold_block"), "+")
	})
}
