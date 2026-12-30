package sim_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/hxdb"
)

// console runs a line on the server console and writes the answer as commandCase.want does.
func console(w *sim.World, line string) string {
	return answerText(w.Server.RunCommandAndWait(line).Messages())
}

// answerText is a command's answer as commandCase.want writes it.
func answerText(list []command.Message) string {
	lines := make([]string, 0, len(list))
	for _, m := range list {
		s := "-"
		if m.Success {
			s = "+"
		}
		s += strings.TrimPrefix(m.Text, "commands.")
		if len(m.Params) > 0 {
			s += fmt.Sprintf(" %q", m.Params)
		}
		lines = append(lines, s)
	}
	return strings.Join(lines, " | ")
}

// TestConsoleBlocks checks the commands that work on blocks from the console, which runs on no
// region.
func TestConsoleBlocks(t *testing.T) {
	t.Parallel()
	const missed = `-execute.falseCondition ["if" "block"]`
	runCommandCasesOn(t, []commandCase{
		{"testforblock 5 100 5 dirt", `+testforblock.success ["5" "100" "5"]`},
	}, func(w *sim.World) {
		for _, c := range []commandCase{
			{"setblock 5 100 5 stone", `+setblock.success`},
			{"setblock 5 100 5 stone", `-setblock.noChange`},
			{"testforblock 5 100 5 stone", `+testforblock.success ["5" "100" "5"]`},
			{"fill 5 100 5 6 100 5 dirt", `+fill.success ["2"]`},
			{"clone 5 100 5 6 100 5 5 102 5", `+clone.success ["2"]`},
			{"testforblocks 5 100 5 6 100 5 5 102 5", `+compare.success ["2"]`},
			{`setblock 7 100 5 oak_log ["pillar_axis"="x"]`, `+setblock.success`},
			{`execute if block 7 100 5 oak_log ["pillar_axis"="x"]`, `+execute.trueCondition`},
			{`execute if block 7 100 5 oak_log`, `+execute.trueCondition`},
			{`execute if block 7 100 5 oak_log ["pillar_axis"="y"]`, missed},
			{`execute if block 7 100 5 oak_log ["nosuch"=1]`, `-blockstate.stateError ["nosuch" "minecraft:oak_log"] | ` + missed},
			{`execute if block 7 100 5 oak_log run setblock 7 101 5 dirt`, `+setblock.success`},
			{"setblock 5000 -60 5 stone", `-setblock.outOfWorld`},
			{"fill 5000 -60 5 5001 -60 5 stone", `-fill.outOfWorld`},
			{"clone 5000 -60 5 5001 -60 5 0 -60 0", `-generic.outOfWorld`},
			{"testforblock 5000 -60 5 stone", `-testforblock.outOfWorld`},
			{"execute if block 5000 -60 5 stone", `-execute.outRangedDetectPosition ["5000" "-60" "5"] | ` + missed},
		} {
			if got := console(w, c.line); got != c.want {
				t.Errorf("%s: %s, want %s", c.line, got, c.want)
			}
		}
	})
}

// commandTorch checks what a torch set by a command hangs on.
func commandTorch(t *testing.T, w *sim.World) {
	t.Helper()
	is := func(z, dir string) commandCase {
		return commandCase{`testforblock 5 100 ` + z + ` torch ["torch_facing_direction"="` + dir + `"]`, `+testforblock.success ["5" "100" "` + z + `"]`}
	}
	runCommandCasesIn(t, w, []commandCase{
		{"tp @s 0 100 0", ""},
		{"setblock 6 100 5 stone", ""}, {"setblock 5 100 6 stone", ""},
		{"setblock 5 100 5 torch", ""}, is("5", "east"),
		{"setblock 4 100 5 glass", ""},
		{"fill 5 100 5 5 100 5 torch", ""}, is("5", "west"),
		{"setblock 5 99 9 stone", ""}, {"setblock 4 100 9 oak_fence", ""},
		{"setblock 5 100 9 torch", ""}, is("9", "top"),
		{"setblock 5 100 12 torch", ""}, {"testforblock 5 100 12 air", `+testforblock.success ["5" "100" "12"]`},
		{"setblock 4 100 15 stone", ""},
		{"setblock 5 100 15 redstone_torch", ""}, {"testforblock 5 100 15 air", `+testforblock.success ["5" "100" "15"]`},
	})
}

// TestCheatsOff checks what BDS lets an operator run while the world's cheats are off.
func TestCheatsOff(t *testing.T) {
	t.Parallel()
	const off = `-generic.disabled`
	runCommandCasesOn(t, []commandCase{
		{"give @s stick", off},
		{"time query day", off},
		{"stop", off},
		{"changesetting allow-cheats true", off},
		{"execute run say hi", off},
		{"nosuch", off},
		{"list", `+players.list ["1" "10000"] | +players.list.names ["Probe"]`},
		{"say hi", silent},
		{"op nobody", `-generic.error.permissions ["op"]`},
		{"gamerule showcoordinates true", `+gamerule.success ["showcoordinates" "true"]`},
		{"gamerule dodaylightcycle false", `-gamerule.type.nocheatsenabled ["dodaylightcycle"]`},
	}, func(w *sim.World) { console(w, "changesetting allow-cheats false") })
}

// TestServerCommands checks the console's server commands, up to /stop, which must end the
// server as a normal shutdown does.
func TestServerCommands(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	w, err := sim.Start(ctx, sim.Config{Dir: dir}, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = w.Close()
		}
	}()
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "Probe", 1, &lat, packet.IDSetCommandsEnabled, packet.IDDisconnect)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player online", func() bool { return len(w.Server.Players()) == 1 })
	notDone := `-save-on.notDone`
	for _, c := range []commandCase{
		{"setmaxplayers 5", `+setmaxplayers.success ["5"]`},
		{"setmaxplayers 0", `+setmaxplayers.success ["1"] | +setmaxplayers.success.lowerbound`},
		{"setmaxplayers 100000", `+setmaxplayers.success ["` + strconv.Itoa(sim.MaxBots) + `"] | +setmaxplayers.success.upperbound`},
		{"changesetting allow-cheats false", `+change-setting.success ["allow-cheats"]`},
		{"changesetting difficulty hard", `+change-setting.success ["difficulty"]`},
		{"changesetting difficulty 7", `-generic.num.tooBig ["7" "3"]`},
		{"simdistance 3", `-generic.num.tooSmall ["3" "4"]`},
		{"simdistance 13", `-generic.num.tooBig ["13" "12"]`},
		{"simdistance 6", `+The simulation distance is now 6 chunks, until the server stops. To keep it, set tick-distance in server.properties.`},
		{"simdistance", `+The simulation distance is 6 chunks.`},
		{"changesetting difficulty -1", `-generic.num.tooSmall ["-1" "0"]`},
		{"save query", notDone},
		{"save resume", notDone},
		{"save hold", `+save.start`},
		{"save hold", `-generic.running`},
	} {
		if got := console(w, c.line); got != c.want {
			t.Errorf("%s: %s, want %s", c.line, got, c.want)
		}
	}
	if d := w.Host.Difficulty(); d != 3 {
		t.Errorf("difficulty %d", d)
	}
	eventually(t, "the client told cheats are off", func() bool {
		got := b.Received(packet.IDSetCommandsEnabled)
		last, _ := got[len(got)-1].(*packet.SetCommandsEnabled)
		return last != nil && !last.Enabled
	})
	checkHeldSave(t, w, dir)
	if got := console(w, "stop"); got != "" {
		t.Errorf("stop answered %s", got)
	}
	select {
	case err := <-w.Done:
		if err != nil {
			t.Error(err)
		}
		w.Done <- err
	case <-time.After(testwait.Limit):
		t.Fatal("the server did not stop")
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
	closed = true
}

// checkHeldSave waits for /save hold's files, reads them as a backup tool would and lets go.
func checkHeldSave(t *testing.T, w *sim.World, worlds string) {
	t.Helper()
	var list string
	eventually(t, "the world held", func() bool {
		out := w.Server.RunCommand("save query").Messages()
		if len(out) == 2 && out[0].Success {
			list = out[1].Text
		}
		return list != ""
	})
	dir := ""
	for _, f := range strings.Split(list, ", ") {
		i := strings.LastIndexByte(f, ':')
		path := filepath.Join(worlds, filepath.FromSlash(f[:i]))
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if strconv.FormatInt(info.Size(), 10) != f[i+1:] {
			t.Errorf("%s has %d bytes", f, info.Size())
		}
		if filepath.Base(path) == "level.dat" {
			dir = filepath.Dir(path)
		}
	}
	db, err := hxdb.Config{}.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if db.LevelDat().Difficulty != 3 {
		t.Error("the held world is not the world as it was when held")
	}
	if err := db.Close(); err != nil {
		t.Error(err)
	}
	if got := console(w, "save resume"); got != `+save-on.success` {
		t.Errorf("save resume: %s", got)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the held files are still there")
	}
}
