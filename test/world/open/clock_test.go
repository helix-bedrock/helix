package open_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// clockTime is the time of day of the saved worlds here.
const clockTime = 6295

// The WorldClocks key of a clock that runs at clockTime, in pieces: bdsClocks + intTime + clocksEnd
// is byte for byte what BDS 1.26.70 wrote.
const (
	bdsClocks = "\x0a\x00\x00\x09\x06\x00clocks\x0a\x01\x00\x00\x00" + running + "\x08\x04\x00Name\x13\x00minecraft:overworld"
	running   = "\x01\x08\x00IsPaused\x00"
	paused    = "\x01\x08\x00IsPaused\x01"
	intTime   = "\x03\x04\x00Time\x97\x18\x00\x00"
	longTime  = "\x04\x04\x00Time\x97\x18\x00\x00\x00\x00\x00\x00"
	clocksEnd = "\x00\x00"
)

// levelStore is the part of a world's storage that has its clock, in Helix's format or BDS's.
type levelStore interface {
	LevelDat() *leveldat.Data
	StoreLevel(key string, value []byte) error
	LoadLevel(key string) ([]byte, error)
	Close() error
}

// TestClockOfOtherVersions checks that a world keeps its time and whether its clock is paused, whoever
// saved it: BDS, or a Helix that saved the clock's time as an int, as a long or not at all. What
// Helix saves then is byte for byte what BDS saves: BDS lets a paused clock run whose time is a long.
func TestClockOfOtherVersions(t *testing.T) {
	const name = "Clock"
	stopped := strings.Replace(bdsClocks, running, paused, 1)
	helix := func(t *testing.T, dir string) (levelStore, error) {
		return hxdb.Config{Blocks: regtest.Vanilla(t).Blocks}.Open(dir)
	}
	bds := func(t *testing.T, dir string) (levelStore, error) {
		return mcdb.Config{Blocks: regtest.Vanilla(t).Blocks}.Open(dir)
	}
	for _, c := range []struct {
		name        string
		store       func(t *testing.T, dir string) (levelStore, error)
		saved, want string
	}{
		{"BDS", bds, bdsClocks + intTime, bdsClocks},
		{"BDS paused", bds, stopped + intTime, stopped},
		{"int", helix, bdsClocks + intTime, bdsClocks},
		{"int paused", helix, stopped + intTime, stopped},
		{"long", helix, bdsClocks + longTime, bdsClocks},
		{"long paused", helix, stopped + longTime, stopped},
		{"no key", helix, "", bdsClocks},
	} {
		t.Run(c.name, func(t *testing.T) {
			worlds := t.TempDir()
			dir := filepath.Join(worlds, name)
			db, err := c.store(t, dir)
			if err != nil {
				t.Fatal(err)
			}
			// Without days passing the time stands, however long the test takes.
			db.LevelDat().Time, db.LevelDat().DoDayLightCycle = clockTime, false
			if c.saved != "" {
				err = db.StoreLevel(dbkey.WorldClocks, []byte(c.saved+clocksEnd))
			}
			if err := errors.Join(err, db.Close()); err != nil {
				t.Fatal(err)
			}
			w := opened(t, worlds, name, false)
			if stands := c.want == stopped; w.Clock.Time() != clockTime || w.Clock.Paused() != stands {
				t.Errorf("opened at %d, paused %v, want %d, %v", w.Clock.Time(), w.Clock.Paused(), clockTime, stands)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if db, err = helix(t, dir); err != nil {
				t.Fatal(err)
			}
			want := c.want + intTime + clocksEnd
			if got, err := db.LoadLevel(dbkey.WorldClocks); err != nil || string(got) != want {
				t.Errorf("saved again: %v\n%q, want\n%q", err, got, want)
			}
			if got := db.LevelDat().Time; got != clockTime {
				t.Errorf("level.dat has time %d, want %d", got, clockTime)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
