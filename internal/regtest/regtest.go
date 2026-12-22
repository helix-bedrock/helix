// Package regtest gives tests vanilla's registry without building it again for each of them.
package regtest

import (
	"fmt"
	"sync"
	"testing"

	"github.com/helix-bedrock/helix/server/registry"
)

// shared is the registry Vanilla hands out, built by the first test that asks.
var shared = sync.OnceValues(build)

// build makes and freezes vanilla's registry.
func build() (*registry.Registry, error) {
	s := registry.NewSetup(nil, "minecraft")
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
