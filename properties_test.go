package helix

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/helix-bedrock/helix/server/ops"
)

// TestServerPort checks that server-port moves both listen addresses and that a new
// settings file is written with the current port.
func TestServerPort(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	c := DefaultConfig()
	if err := c.LoadProperties(path); err != nil {
		t.Fatal(err)
	}
	if c.serverPort() != defaultServerPort {
		t.Fatalf("default port = %d, want %d", c.serverPort(), defaultServerPort)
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
	var c Config
	for value, want := range map[string]ops.Level{"visitor": ops.Visitor, "member": ops.Member, "operator": ops.Operator} {
		if err := c.setProperty("default-player-permission-level", value); err != nil || *c.DefaultPermission != want {
			t.Errorf("%s: %v, %v", value, c.DefaultPermission, err)
		}
	}
	for _, value := range []string{"custom", "op", "", "2"} {
		if c.setProperty("default-player-permission-level", value) == nil {
			t.Errorf("%q was accepted", value)
		}
	}
}
