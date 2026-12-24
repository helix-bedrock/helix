// Package regtest gives tests vanilla's registry and tables without building them again for each.
//
// API: internal (tests only).
package regtest

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// shared is the registry Vanilla hands out, built by the first test that asks.
var shared = sync.OnceValues(build)

// upgrader is the block upgrader Upgrader hands out, built by the first test that asks.
var upgrader = sync.OnceValues(chunk.NewUpgrader)

// blockLoot is vanilla's block loot, read by the first test that asks.
var blockLoot = sync.OnceValues(loot.New)

// build makes and freezes vanilla's registry.
func build() (*registry.Registry, error) {
	s := registry.NewSetup(nil, plugin.OwnerVanilla)
	if err := registry.Vanilla(s); err != nil {
		return nil, fmt.Errorf("regtest: %w", err)
	}
	reg, err := s.Freeze()
	if err != nil {
		return nil, fmt.Errorf("regtest: %w", err)
	}
	return reg, nil
}

// Vanilla returns vanilla's registry, the same one to every test of the package. A test that
// changes the registry (its recipes) takes one of its own from Own. Runs: anywhere.
func Vanilla(tb testing.TB) *registry.Registry {
	tb.Helper()
	reg, err := shared()
	if err != nil {
		tb.Fatal(err)
	}
	return reg
}

// Upgrader returns the upgrader of old block states, for mcdb.Config: the same one to every
// world a test opens, which would each read the upgrade tables again. Runs: anywhere.
func Upgrader(tb testing.TB) *chunk.Upgrader {
	tb.Helper()
	up, err := upgrader()
	if err != nil {
		tb.Fatal(err)
	}
	return up
}

// BlockLoot returns what vanilla's blocks drop, the same table to every test: they only roll it.
// Runs: anywhere.
func BlockLoot(tb testing.TB) *loot.Table {
	tb.Helper()
	t, err := blockLoot()
	if err != nil {
		tb.Fatal(err)
	}
	return t
}

// Own returns a registry of vanilla's that no other test sees, so it may be changed. It takes
// long to build. Runs: anywhere.
func Own(tb testing.TB) *registry.Registry {
	tb.Helper()
	reg, err := build()
	if err != nil {
		tb.Fatal(err)
	}
	return reg
}

// FailingStore is a world store whose disk can be made to refuse chunks.
type FailingStore struct {
	*mcdb.DB
	// Fails is how many chunk stores are still refused, below 0 for all of them.
	Fails atomic.Int32
	// Refused counts those refused.
	Refused atomic.Int32
	// During, when set, runs once inside the next refused store.
	During atomic.Pointer[func()]
}

// StoreColumn refuses the column or passes it on. Runs: anywhere.
func (s *FailingStore) StoreColumn(pos mcdb.ChunkPos, dim mcdb.Dimension, col *chunk.Column) error {
	if n := s.Fails.Load(); n != 0 {
		if n > 0 {
			s.Fails.Add(-1)
		}
		if fn := s.During.Swap(nil); fn != nil {
			(*fn)()
		}
		s.Refused.Add(1)
		return errors.New("disk full")
	}
	return s.DB.StoreColumn(pos, dim, col)
}
