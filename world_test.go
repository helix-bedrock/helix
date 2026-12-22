package helix

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// TestNewWorld checks that a new world is made in WorldsDir/LevelName with
// LevelName as its name, and saved when the server closes it.
func TestNewWorld(t *testing.T) {
	conf := DefaultConfig()
	conf.WorldsDir, conf.LevelName, conf.Log = t.TempDir(), "Test level", slog.New(slog.DiscardHandler)
	s := &Server{conf: conf, log: conf.Log}
	if err := s.buildRegistry(); err != nil {
		t.Fatal(err)
	}
	if err := s.openWorld(); err != nil {
		t.Fatal(err)
	}
	if s.level.Name != "Test level" {
		t.Fatalf("name %q, want %q", s.level.Name, "Test level")
	}
	if _, ok, err := s.PlayerStore().LoadPlayer(mcdb.PlayerIDs{MsaID: "a", SelfSignedID: "b"}); ok || err != nil {
		t.Fatalf("LoadPlayer of an unknown player: %v %v", ok, err)
	}
	if err := s.closeWorld(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"level.dat", "levelname.txt", "world.hx"} {
		if _, err := os.Stat(filepath.Join(conf.WorldsDir, conf.LevelName, f)); err != nil {
			t.Error(err)
		}
	}
}

// TestWorldAchievements checks which worlds give achievements: one that never had cheats on and is
// not creative. A world last saved with cheats loses them for good, and with the setting off
// nothing in the world changes.
func TestWorldAchievements(t *testing.T) {
	conf := DefaultConfig()
	conf.WorldsDir, conf.LevelName, conf.Log = t.TempDir(), "Test level", slog.New(slog.DiscardHandler)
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
		conf.LevelName, conf.Achievements = c.level, c.setting
		s := &Server{conf: conf, log: conf.Log}
		if err := s.buildRegistry(); err != nil {
			t.Fatal(err)
		}
		if err := s.openWorld(); err != nil {
			t.Fatal(err)
		}
		d := s.db.LevelDat()
		if s.level.Achievements != c.want || d.HasBeenLoadedInCreative != c.lost || s.level.NoCheats != c.want {
			t.Errorf("%s: achievements %v, lost %v, no cheats %v", c.name, s.level.Achievements, d.HasBeenLoadedInCreative, s.level.NoCheats)
		}
		if c.change != nil {
			c.change(d)
		}
		if err := s.closeWorld(); err != nil {
			t.Fatal(err)
		}
	}
}
