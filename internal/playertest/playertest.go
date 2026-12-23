// Package playertest builds worlds with a player in them for the tests under test/. The player and
// its host come from the same door as those of the tests inside actor/player.
//
// API: internal (tests only).
package playertest

import (
	"testing"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// World is a flat world of vanilla's with one player without a client in it.
type World struct {
	// Dim is the world, and Blocks are its blocks.
	Dim    *world.Dimension
	Blocks *registry.Blocks
	// Player is who stands in it at 4, 0, 5, and Host its host.
	Player *player.Player
	Host   *player.Host
	// In is the player's private state.
	In *player.Inside
}

// Open opens a world with the player st asks for; its registry, drops and dimension are filled in.
func Open(tb testing.TB, st player.Start) *World {
	tb.Helper()
	st.Registry, st.Drops = regtest.Vanilla(tb), regtest.BlockLoot(tb)
	st.Dimension = regiontest.OpenFlat(tb, st.Registry, nil)
	p, err := player.InsidePlayer(inside.Open(), st)
	if err != nil {
		tb.Fatal(err)
	}
	regiontest.Join(tb, st.Dimension, p.Entity())
	return &World{Dim: st.Dimension, Blocks: st.Registry.Blocks, Player: p, Host: p.Host(), In: player.InsideOf(inside.Open(), p)}
}

// Freeze stops the world's ticks but for those Wait runs, so a test does its next step at the same
// tick however late the machine gives it its turn.
func (w *World) Freeze() { w.Dim.Scheduler().Freeze() }

// Run runs fn on the region of chunk 0,0 and waits for it (regiontest.Run).
func (w *World) Run(fn func(r *world.Region)) { regiontest.Run(w.Dim, mcdb.ChunkPos{}, fn) }

// Wait runs cond on the region of chunk 0,0 in each of its ticks until it holds (regiontest.Wait).
func (w *World) Wait(tb testing.TB, cond func(r *world.Region) bool) {
	tb.Helper()
	regiontest.Wait(tb, w.Dim, mcdb.ChunkPos{}, cond)
}

// Set places the block of that name with these states (regiontest.SetNamed). Runs: r's region.
func (w *World) Set(tb testing.TB, r *world.Region, pos cube.Pos, name string, states map[string]any) {
	tb.Helper()
	regiontest.SetNamed(tb, w.Blocks, r, pos, name, states)
}
