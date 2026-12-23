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
	// In is the player's private state, and HostIn the host's.
	In     *player.Inside
	HostIn *player.HostInside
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
	return &World{
		Dim: st.Dimension, Blocks: st.Registry.Blocks, Player: p, Host: p.Host(),
		In: player.InsideOf(inside.Open(), p), HostIn: player.InsideHost(inside.Open(), p.Host()),
	}
}

// Guest makes another player of the world's host, without a client and not in the world.
func (w *World) Guest(tb testing.TB) (*player.Player, *player.Inside) {
	tb.Helper()
	p, err := player.InsidePlayer(inside.Open(), player.Start{Registry: regtest.Vanilla(tb)})
	if err != nil {
		tb.Fatal(err)
	}
	w.HostIn.Adopt(p)
	return p, player.InsideOf(inside.Open(), p)
}

// Mob is the private state of m.
func Mob(m *player.Mob) *player.MobInside { return player.InsideMob(inside.Open(), m) }

// StartGlobal starts the goroutine that owns the host's player list, which holds the world's player,
// and stops it when the test ends. A panic in it fails the test.
func (w *World) StartGlobal(tb testing.TB) {
	tb.Helper()
	tb.Cleanup(w.HostIn.StartGlobal(func(v any, _ []byte) { tb.Errorf("global owner panicked: %v", v) }))
	w.HostIn.SetOnline(w.Player)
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

// WaitTicks waits until the region of chunk 0,0 has ticked n more times (regiontest.WaitTicks).
func (w *World) WaitTicks(tb testing.TB, n uint64) {
	tb.Helper()
	regiontest.WaitTicks(tb, w.Dim, mcdb.ChunkPos{}, n)
}
