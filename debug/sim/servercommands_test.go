package sim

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
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/hxdb"
)

// console runs a line on the server console and writes the answer as commandCase.want does.
func console(w *World, line string) string {
	return answerText(w.Server.RunCommand(line).Messages())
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

// TestCheatsOff checks what BDS lets an operator run while the world's cheats are off.
func TestCheatsOff(t *testing.T) {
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
	}, func(w *World) { console(w, "changesetting allow-cheats false") })
}

// TestServerCommands checks the console's server commands, up to /stop, which must end the
// server as a normal shutdown does.
func TestServerCommands(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	w, err := Start(ctx, Config{Dir: dir}, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = w.Close()
		}
	}()
	var lat latencies
	b, err := newBot(ctx, w.memory, "Probe", 1, &lat, packet.IDSetCommandsEnabled, packet.IDDisconnect)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	eventually(t, "the player online", func() bool { return len(w.Server.Players()) == 1 })
	notDone := `-save-on.notDone`
	for _, c := range []commandCase{
		{"setmaxplayers 5", `+setmaxplayers.success ["5"]`},
		{"setmaxplayers 0", `+setmaxplayers.success ["1"] | +setmaxplayers.success.lowerbound`},
		{"setmaxplayers 100000", `+setmaxplayers.success ["` + strconv.Itoa(maxBots) + `"] | +setmaxplayers.success.upperbound`},
		{"changesetting allow-cheats false", `+change-setting.success ["allow-cheats"]`},
		{"changesetting difficulty hard", `+change-setting.success ["difficulty"]`},
		{"changesetting difficulty 7", `-generic.num.tooBig ["7" "3"]`},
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
	case err := <-w.done:
		if err != nil {
			t.Error(err)
		}
		w.done <- err
	case <-time.After(time.Minute):
		t.Fatal("the server did not stop")
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
	closed = true
}

// checkHeldSave waits for /save hold's files, reads them as a backup tool would and lets go.
func checkHeldSave(t *testing.T, w *World, worlds string) {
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
