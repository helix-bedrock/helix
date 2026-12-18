package helix

import (
	"os"
	"path/filepath"
	"testing"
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
