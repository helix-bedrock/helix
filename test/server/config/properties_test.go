package config_test

import (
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
		if err := c.Set("default-player-permission-level", value); err != nil || *level != want {
			t.Errorf("%s: %v, %v", value, level, err)
		}
	}
	for _, value := range []string{"custom", "op", "", "2"} {
		if c.Set("default-player-permission-level", value) == nil {
			t.Errorf("%q was accepted", value)
		}
	}
}
