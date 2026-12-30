// Package servertest starts a real helix.Server for a test through its exported API (helix.New,
// Server.Run). The tests that need a whole server are in test/, in the folder of what they test.
//
// API: internal, for the engine's own tests.
package servertest

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/banlist"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/generator"
	"github.com/helix-bedrock/world/mcdb"
)

// Config is a server on a new flat world that no network reaches, with plugins. All it writes goes to folders
// of the test.
func Config(t testing.TB, plugins ...helix.AnyPlugin) helix.Config {
	t.Helper()
	conf := helix.DefaultConfig()
	conf.WorldsDir, conf.Log, conf.Plugins = t.TempDir(), slog.New(slog.DiscardHandler), plugins
	files := t.TempDir()
	conf.OperatorsFile = filepath.Join(files, ops.FileName)
	conf.AllowlistFile = filepath.Join(files, allowlist.FileName)
	conf.Bans.PlayersFile = filepath.Join(files, banlist.PlayersFileName)
	conf.Bans.AddressesFile = filepath.Join(files, banlist.AddressesFileName)
	conf.PacketLimitsFile = filepath.Join(files, network.PacketLimitsFileName)
	conf.WorldType, conf.OnlineMode, conf.NetherNet.Enabled = generator.NameFlat, false, false
	conf.Transports = []network.Transport{network.NewMemory()}
	return conf
}

// Run starts a server and returns it once its plugins were enabled, and what stops it. However long the start
// takes on a busy machine it is waited for: one that hangs runs into go test's own timeout, which prints where.
// No block gets a random tick unless the test turns them on: copper that ages or a plant that grows while a test
// looks at it would fail it now and then.
func Run(t testing.TB, conf helix.Config) (s *helix.Server, stop func()) {
	t.Helper()
	s, err := helix.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	s.SetRandomTickSpeed(0)
	ctx, cancel := context.WithCancel(context.Background())
	var ended error // Run's error, once done is closed
	done := make(chan struct{})
	go func() {
		defer close(done)
		ended = s.Run(ctx)
	}()
	stop = sync.OnceFunc(func() {
		cancel()
		select {
		case <-done:
			if ended != nil {
				t.Error(ended)
			}
		case <-time.After(testwait.Limit):
			t.Error("the server did not stop")
		}
	})
	t.Cleanup(stop)
	select {
	case <-s.Plugins().Started():
	case <-done:
		t.Fatal("the server ended before its plugins were enabled")
	}
	return s, stop
}

// WaitSquare waits until the n by n chunks from chunk 0,0 on are all loaded (SquareLoaded): only then
// does a command find every block in them.
func WaitSquare(t testing.TB, d *world.Dimension, n int32) {
	t.Helper()
	WaitFor(t, "the chunks to load", func() (ok bool) {
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) { ok = SquareLoaded(r, n) })
		return ok
	})
}

// SquareLoaded reports whether the n by n chunks from chunk 0,0 on are all loaded: they come in
// any order, and blocks put in one that is not there yet are lost.
func SquareLoaded(r *world.Region, n int32) bool {
	for x := range n {
		for z := range n {
			if !r.ChunkLoaded(world.ChunkPos(x*16, z*16)) {
				return false
			}
		}
	}
	return true
}

// WaitFor waits until ok is true, a minute at most; what names it in the failure.
func WaitFor(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(testwait.Limit); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}
