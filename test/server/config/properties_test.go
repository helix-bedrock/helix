package config_test

import (
	"bytes"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/server/config"
	"github.com/helix-bedrock/helix/server/ops"
)

// TestServerPort checks that server-port moves both listen addresses and that a new
// settings file is written with the current port.
func TestServerPort(t *testing.T) {
	wantAddress := ":" + strconv.Itoa(config.DefaultServerPort)
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	c := helix.DefaultConfig()
	if err := c.LoadProperties(path); err != nil {
		t.Fatal(err)
	}
	if c.RakNet.Address != wantAddress {
		t.Fatalf("default address = %q, want %q", c.RakNet.Address, wantAddress)
	}
	if written, err := os.ReadFile(path); err != nil || !strings.Contains(string(written), "\nserver-port="+strconv.Itoa(config.DefaultServerPort)+"\n") {
		t.Fatalf("the new settings file has no server-port=%d: %v", config.DefaultServerPort, err)
	}
	if err := os.WriteFile(path, []byte("server-port=19140\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.LoadProperties(path); err != nil {
		t.Fatal(err)
	}
	if c.RakNet.Address != ":19140" || c.NetherNet.Address != ":19140" {
		t.Fatalf("addresses = %q, %q, want :19140", c.RakNet.Address, c.NetherNet.Address)
	}
	if err := os.WriteFile(path, []byte("server-port=70000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.LoadProperties(path); err == nil {
		t.Fatal("port 70000 was accepted")
	}
}

// TestDefaultPermissionLevel checks the levels default-player-permission-level takes, and that
// anything else stops the start instead of giving a level nobody asked for.
func TestDefaultPermissionLevel(t *testing.T) {
	var level *ops.Level
	c := config.Properties{DefaultPermission: &level}
	for value, want := range map[string]ops.Level{"visitor": ops.Visitor, "member": ops.Member, "operator": ops.Operator} {
		if err := c.Set(config.KeyDefaultPermission, value); err != nil || *level != want {
			t.Errorf("%s: %v, %v", value, level, err)
		}
	}
	for _, value := range []string{"custom", "op", "", "2"} {
		if c.Set(config.KeyDefaultPermission, value) == nil {
			t.Errorf("%q was accepted", value)
		}
	}
}

// TestNewFileKeepsSettings checks that a new settings file says what the program set, so reading
// it back changes nothing.
func TestNewFileKeepsSettings(t *testing.T) {
	seed, level := int64(-42), ops.Visitor
	c := helix.DefaultConfig()
	c.Seed, c.DefaultPermission, c.WorldType, c.MaxPlayers = &seed, &level, "flat", 33
	if err := c.LoadProperties(filepath.Join(t.TempDir(), "server.properties")); err != nil {
		t.Fatal(err)
	}
	if c.Seed == nil || *c.Seed != -42 || *c.DefaultPermission != ops.Visitor || c.WorldType != "flat" || c.MaxPlayers != 33 {
		t.Errorf("read back seed %v, permission %v, type %q, %d players", c.Seed, *c.DefaultPermission, c.WorldType, c.MaxPlayers)
	}
}

// TestPropertiesWithByteOrderMark: a file saved as UTF-8 with a byte order mark loads, its first
// line included.
func TestPropertiesWithByteOrderMark(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "server.properties")
	if err := os.WriteFile(path, []byte("\uFEFFmax-players=3\n# a comment\nview-distance=12\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := helix.DefaultConfig()
	if err := c.LoadProperties(path); err != nil {
		t.Fatal(err)
	}
	if c.MaxPlayers != 3 || c.ViewDistance != 12 {
		t.Errorf("max-players %d, view-distance %d, want 3 and 12", c.MaxPlayers, c.ViewDistance)
	}
	if err := os.WriteFile(path, []byte("\uFEFF# a comment first\nmax-players=4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.LoadProperties(path); err != nil || c.MaxPlayers != 4 {
		t.Errorf("comment after the mark: max-players %d, %v", c.MaxPlayers, err)
	}
}

// TestPropertiesNumbers checks numbers as BDS reads them: a value past what 32 bits hold is
// taken as the nearest that fits, with a warning, an empty value keeps the default, and text
// that is no number still stops the start.
func TestPropertiesNumbers(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "server.properties")
	var logged bytes.Buffer
	for _, c := range []struct {
		file    string
		players int
		warns   bool
		fails   bool
	}{
		{"max-players=99999999999\n", math.MaxInt32, true, false},
		{"max-players=-99999999999\n", math.MinInt32, true, false},
		{"max-players=\n", helix.DefaultConfig().MaxPlayers, false, false},
		{"max-players=many\n", 0, false, true},
	} {
		if err := os.WriteFile(path, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		logged.Reset()
		conf := helix.DefaultConfig()
		conf.Log = slog.New(slog.NewTextHandler(&logged, nil))
		err := conf.LoadProperties(path)
		if (err != nil) != c.fails {
			t.Errorf("%q: error %v, want one: %v", c.file, err, c.fails)
			continue
		}
		if c.fails {
			continue
		}
		if conf.MaxPlayers != c.players {
			t.Errorf("%q: max-players %d, want %d", c.file, conf.MaxPlayers, c.players)
		}
		if warned := strings.Contains(logged.String(), "max-players"); warned != c.warns {
			t.Errorf("%q: warned %v, want %v (%s)", c.file, warned, c.warns, logged.String())
		}
	}
}
