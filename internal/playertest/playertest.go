// Package playertest builds worlds with a player in them for the tests under test/. The player and
// its host come from the same door as those of the tests inside actor/player.
//
// API: internal (tests only).
package playertest

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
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

// Open opens a world with the player st asks for; its drops, its dimension and, if it has none, its registry are filled in.
func Open(tb testing.TB, st player.Start) *World {
	tb.Helper()
	if st.Drops = regtest.BlockLoot(tb); st.Registry == nil {
		st.Registry = regtest.Vanilla(tb)
	}
	st.Dimension = regiontest.OpenFlat(tb, st.Registry, func(c *world.Config) {
		if st.Ticker != nil {
			c.Ticker = st.Ticker
		}
	})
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

// OpenHost makes a host in no world, with the listeners register adds.
func OpenHost(tb testing.TB, register func(s *player.Setup)) (*player.Host, *player.HostInside) {
	tb.Helper()
	w := OpenAlone(tb, register)
	return w.Host, w.HostIn
}

// OpenAlone makes a player and its host in no world, with the listeners register adds; Dim is nil.
func OpenAlone(tb testing.TB, register func(s *player.Setup)) *World {
	tb.Helper()
	reg := regtest.Vanilla(tb)
	p, err := player.InsidePlayer(inside.Open(), player.Start{Registry: reg, Register: register})
	if err != nil {
		tb.Fatal(err)
	}
	return &World{
		Blocks: reg.Blocks, Player: p, Host: p.Host(),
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

// OpenLine opens a world with blocks that hold on, furnaces and TNT that explodes, and a line of the block with
// these states along z at x 10, out of the player's reach (regiontest.LayLine). It returns the line's height.
func OpenLine(tb testing.TB, name string, states map[string]any) (w *World, y int) {
	tb.Helper()
	w = Open(tb, player.Start{Machines: true})
	w.HostIn.Rules().TNTExplodes = true
	return w, regiontest.LayLine(tb, w.Dim, w.Blocks, name, states)
}

// OpenPool opens a world as OpenLine does, with a pool of still water in place of the line
// (regiontest.DigPool). It returns the height of the pool's floor.
func OpenPool(tb testing.TB) (w *World, y int) {
	tb.Helper()
	w = Open(tb, player.Start{Machines: true})
	return w, regiontest.DigPool(tb, w.Dim, w.Blocks)
}

// FloorY is the height of OpenFloor's floor.
const FloorY = -2

// OpenFloor opens a world with mobs and fire, where the player is found as one by its entity and stands over a floor of stone at
// FloorY.
func OpenFloor(tb testing.TB) *World {
	tb.Helper()
	return OpenFloorWith(tb, nil)
}

// OpenFloorWith is OpenFloor with the listeners register adds, nil for none.
func OpenFloorWith(tb testing.TB, register func(s *player.Setup)) *World {
	tb.Helper()
	w := Open(tb, player.Start{Owned: true, Fire: true, Register: register})
	w.HostIn.SetUpMobs()
	*w.In.Flush = func() {}
	w.Run(func(r *world.Region) { regiontest.StoneFloor(tb, r, w.Blocks, FloorY) })
	return w
}

// Settled spawns a mob beside the player that never despawns, and waits until its components apply.
func (w *World) Settled(tb testing.TB, typ string) *player.Mob {
	tb.Helper()
	var m *player.Mob
	w.Run(func(*world.Region) {
		m, _ = w.Host.SpawnMobEvent(w.Dim, typ, w.Player.Entity().Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
	})
	if m == nil {
		tb.Fatalf("no %s", typ)
	}
	w.WaitTicks(tb, 3)
	w.Run(func(*world.Region) { Mob(m).Brain.SetPersistent() })
	return m
}

// Join puts another player in the world at pos, in the region of chunk 0,0, with chunk zones as one with a client. Its
// tick runs input, nil for nothing.
func (w *World) Join(tb testing.TB, pos mgl32.Vec3, input func(in *player.Inside)) (*player.Player, *player.Inside) {
	tb.Helper()
	p, in := w.Guest(tb)
	tb.Cleanup(w.HostIn.Enter(p, w.Dim, pos, func() {
		if input != nil {
			input(in)
		}
	}))
	w.Wait(tb, func(r *world.Region) bool { return p.Entity().Region() == r })
	return p, in
}

// EnchantID is the ID of the host's enchantment of that name, an enchantname constant.
func (w *World) EnchantID(tb testing.TB, name string) int16 {
	tb.Helper()
	all := w.Host.Enchantments()
	i := slices.IndexFunc(all, func(e player.Enchantment) bool { return e.Name == identifier.Full(name) })
	if i < 0 {
		tb.Fatalf("no enchantment %s", name)
	}
	return all[i].ID
}

// StackID is the network ID a client names st by.
func StackID(st player.ItemStack) int32 { return player.InsideStackID(inside.Open(), st) }

// Item is the private state of i.
func Item(i *player.ItemActor) *player.ItemInside { return player.InsideItem(inside.Open(), i) }

// Drop drops an item that may be picked up at once and tells nobody a throw time.
func (w *World) Drop(st player.ItemStack, pos, vel mgl32.Vec3) *player.ItemActor {
	i := w.Host.SpawnItem(w.Dim, st, pos, vel)
	w.Run(func(*world.Region) { i.SetPickupDelay(0) })
	return i
}

// UseHeld is a press of the client's use button in the air with the held item, or with again the use it keeps
// sending while the button stays down. Runs: the player's region.
func (w *World) UseHeld(tb testing.TB, again bool) {
	tb.Helper()
	d := &protocol.UseItemTransactionData{ActionType: protocol.UseItemActionClickAir, TriggerType: protocol.TriggerTypePlayerInput}
	if again {
		d.TriggerType = protocol.TriggerTypeSimulationTick
	}
	held, ok := w.HostIn.ItemID(w.Player.Held())
	if !ok {
		tb.Fatalf("no item %q", w.Player.Held().Name)
	}
	d.HotBarSlot, d.HeldItem.Stack.NetworkID = int32(w.Player.HeldSlot()), held
	w.In.Transact(d)
}

// Draw uses the held item for so many ticks and lets go, as a bow or a trident is shot. Runs: the player's region.
func (w *World) Draw(tb testing.TB, ticks int) {
	tb.Helper()
	w.UseHeld(tb, false)
	for range ticks {
		w.In.TickUsing()
	}
	w.In.Transact(&protocol.ReleaseItemTransactionData{})
}

// CommandBlock is the private state of cb.
func CommandBlock(cb *player.CommandBlock) *player.CommandBlockInside {
	return player.InsideCommandBlock(inside.Open(), cb)
}

// Handlers ends s and returns the handlers it ended up with.
func Handlers(s *player.Setup) *player.HandlersInside { return player.InsideHandlers(inside.Open(), s) }

// Loose is the private state of lit TNT, a falling block, a dropped item, an experience orb or a leash knot.
func Loose(v any) *player.LooseInside { return player.InsideLoose(inside.Open(), v) }

// Jukebox is the private state of the jukebox at pos, nil for any other block. Runs: r's region.
func Jukebox(r *world.Region, pos cube.Pos) *player.JukeboxInside {
	return player.InsideJukebox(inside.Open(), r, pos)
}

// Ride is the private state of the boat, minecart or mob v.
func Ride(v any) *player.RideInside { return player.InsideRide(inside.Open(), v) }

// Minecart is the private state of m.
func Minecart(m *player.Minecart) *player.MinecartInside {
	return player.InsideMinecart(inside.Open(), m)
}

// Boat is the private state of b.
func Boat(b *player.Boat) *player.BoatInside { return player.InsideBoat(inside.Open(), b) }

// LoadBoat loads a boat saved at feet, with extra beside its place and type (HostInside.LoadBoat).
func (w *World) LoadBoat(tb testing.TB, feet mgl32.Vec3, extra map[string]any) *player.Boat {
	tb.Helper()
	var b *player.Boat
	w.Run(func(r *world.Region) { b = w.HostIn.LoadBoat(r, feet, extra) })
	if b == nil {
		tb.Fatal("boat not loaded")
	}
	return b
}

// Projectile is the private state of t.
func Projectile(t *player.Projectile) *player.ProjectileInside {
	return player.InsideProjectile(inside.Open(), t)
}

// Host is the private state of h.
func Host(h *player.Host) *player.HostInside { return player.InsideHost(inside.Open(), h) }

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
