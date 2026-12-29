package open_test

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/level"
	"github.com/helix-bedrock/helix/world/open"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// opened makes a world in dir named name, with vanilla's blocks and no players, and opens it.
func opened(t *testing.T, dir, name string, achievements bool) *open.World {
	t.Helper()
	w := open.New(open.Config{
		Log: slog.New(slog.DiscardHandler), Registry: regtest.Vanilla(t), Host: func() *player.Host { return nil },
		OnPanic:  func(v any, stack []byte) { t.Errorf("panic: %v\n%s", v, stack) },
		Redstone: circuit.NewSettings(circuit.DefaultConfig()), WorldsDir: dir, LevelName: name,
		TickDistance: world.DefaultConfig().SimulationDistance, EntityViewRadius2: world.DefaultConfig().EntityViewRadius2,
		Achievements: achievements, AllowCheats: true,
	})
	if err := w.Open(); err != nil {
		t.Fatal(err)
	}
	return w
}

// TestNewWorld checks that a new world is made in WorldsDir/LevelName with
// LevelName as its name, and saved when the server closes it.
func TestNewWorld(t *testing.T) {
	dir := t.TempDir()
	w := opened(t, dir, "Test level", false)
	if w.Level.Name != "Test level" {
		t.Fatalf("name %q, want %q", w.Level.Name, "Test level")
	}
	if _, ok, err := w.PlayerSaves.LoadPlayer(mcdb.PlayerIDs{MsaID: "a", SelfSignedID: "b"}); ok || err != nil {
		t.Fatalf("LoadPlayer of an unknown player: %v %v", ok, err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"level.dat", "levelname.txt", "world.hx"} {
		if _, err := os.Stat(filepath.Join(dir, "Test level", f)); err != nil {
			t.Error(err)
		}
	}
}

// TestWorldAchievements checks which worlds give achievements: one that never had cheats on and is
// not creative. A world last saved with cheats loses them for good, and with the setting off
// nothing in the world changes.
func TestWorldAchievements(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		// name says what the start checks.
		name string
		// level is the world's folder; one named again was opened before.
		level string
		// setting is the achievements setting.
		setting bool
		// change edits the opened level.dat before it is saved.
		change func(*leveldat.Data)
		// want is whether the world gives achievements, lost whether level.dat says it never will.
		want, lost bool
	}{
		{name: "new", level: "a", setting: true, want: true},
		{name: "again, then cheats on", level: "a", setting: true, want: true, change: func(d *leveldat.Data) { d.CommandsEnabled = true }},
		{name: "after cheats", level: "a", setting: true, lost: true, change: func(d *leveldat.Data) { d.CommandsEnabled = false }},
		{name: "cheats off again", level: "a", setting: true, lost: true},
		{name: "setting off", level: "b", lost: true},
		{name: "turned on later", level: "b", setting: true, lost: true},
	} {
		w := opened(t, dir, c.level, c.setting)
		d := w.Inside(inside.Open()).LevelDat()
		if w.Level.Achievements != c.want || d.HasBeenLoadedInCreative != c.lost || w.Level.NoCheats != c.want {
			t.Errorf("%s: achievements %v, lost %v, no cheats %v", c.name, w.Level.Achievements, d.HasBeenLoadedInCreative, w.Level.NoCheats)
		}
		// The run plays in the game mode level.dat keeps; a world that gives achievements is never
		// creative, a new one not even on its first start.
		if w.Level.GameMode != d.GameType || c.want && d.GameType == level.GameTypeCreative {
			t.Errorf("%s: game mode %d, level.dat %d", c.name, w.Level.GameMode, d.GameType)
		}
		if c.change != nil {
			c.change(d)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// fullStore is a world store whose disk takes no level keys while full is set.
type fullStore struct {
	mcdb.WorldStore
	full bool
	keys map[string][]byte
}

// StoreLevel keeps a key, or fails while the disk is full.
func (f *fullStore) StoreLevel(key string, value []byte) error {
	if f.full {
		return errors.New("disk full")
	}
	f.keys[key] = value
	return nil
}

// TestLevelKeysSavedAfterFullDisk checks scores and mob event switches the disk refused are
// written by the next save, with nothing changed in between.
func TestLevelKeysSavedAfterFullDisk(t *testing.T) {
	st := &fullStore{full: true, keys: map[string][]byte{}}
	board, err := scoreboard.Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	events, err := gamerule.LoadMobEvents(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &open.World{Store: st, Scoreboard: board, MobEvents: events}
	if err := board.AddObjective("kills", "", "dummy"); err != nil {
		t.Fatal(err)
	}
	events.SetEnabled(false)
	err = w.SaveLevel()
	if err == nil || !strings.Contains(err.Error(), "save scoreboard") || !strings.Contains(err.Error(), "save mob events") {
		t.Fatalf("a full disk was not reported for both keys: %v", err)
	}
	st.full = false
	if err := w.SaveLevel(); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{dbkey.Scoreboard, dbkey.MobEvents} {
		if st.keys[key] == nil {
			t.Errorf("%s was not saved once the disk had room again", key)
		}
	}
}

// TestPausedClockStaysPaused checks that a world keeps whether its clock is paused.
func TestPausedClockStaysPaused(t *testing.T) {
	dir := t.TempDir()
	for _, paused := range []bool{true, false} {
		w := opened(t, dir, "Clock", false)
		w.Clock.Set(3000)
		w.Clock.SetPaused(paused)
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		w = opened(t, dir, "Clock", false)
		if w.Clock.Paused() != paused || w.Clock.Time() < 3000 || paused && w.Clock.Time() != 3000 {
			t.Errorf("opened again: paused %v at %d, want paused %v from 3000", w.Clock.Paused(), w.Clock.Time(), paused)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
