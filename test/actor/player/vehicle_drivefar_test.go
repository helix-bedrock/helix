package player_test

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestDriveFar checks where a boat and a horse go when their rider's client puts them far away in one input: they
// stay in place when that chunk is not loaded, else they arrive there once with their rider in the seat.
func TestDriveFar(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{entityname.Boat, entityname.Horse} {
		for _, loaded := range []bool{false, true} {
			t.Run(typ+map[bool]string{true: " loaded", false: " not loaded"}[loaded], func(t *testing.T) {
				t.Parallel()
				testDriveFar(t, typ, loaded)
			})
		}
	}
}

// farVehicle spawns a boat with two seats, or a tamed and saddled horse, at at.
func farVehicle(t *testing.T, w *playertest.World, typ string, at mgl32.Vec3) any {
	t.Helper()
	if typ == entityname.Boat {
		b := w.Host.SpawnBoat(w.Dim, 0, false, at, 0)
		w.Wait(t, func(r *world.Region) bool { return b.Entity().Region() == r })
		return b
	}
	w.HostIn.SetUpMobs()
	var o *player.Mob
	w.Run(func(*world.Region) { o, _ = w.Host.SpawnMobEvent(w.Dim, typ, at, 0, "minecraft:ageable_grow_up") })
	w.Wait(t, func(r *world.Region) bool { return o.Entity() != nil && o.Entity().Region() == r })
	w.Run(func(*world.Region) {
		playertest.Mob(o).Brain.SetPersistent()
		playertest.Mob(o).Brain.Fire("minecraft:on_tame")
	})
	w.Wait(t, func(*world.Region) bool { return len(playertest.Mob(o).Brain.Inventory()) > 1 })
	w.Run(func(*world.Region) {
		playertest.Mob(o).SetInventorySlot(0, player.ItemStack{Name: itemname.Saddle, Count: 1})
	})
	w.Wait(t, func(*world.Region) bool { return playertest.Mob(o).Brain.Flag(state.FlagSaddled) })
	return o
}

func testDriveFar(t *testing.T, typ string, loaded bool) {
	w, y := playertest.OpenPool(t)
	*w.In.GameMode, *w.In.Flush = player.GameModeSurvival, func() {}
	v := farVehicle(t, w, typ, mgl32.Vec3{12, float32(y) + 1, 12})
	far := mcdb.ChunkPos{200, 0}
	if loaded {
		defer w.Dim.KeepLoaded(world.Chunks(far), true).Release()
		regiontest.Wait(t, w.Dim, far, func(r *world.Region) bool { _, ok := r.ChunkTicked(far); return ok })
	}
	to := mgl32.Vec3{200*16 + 8, float32(y) + 1, 8}
	e := playertest.Ride(v).Entity
	w.Run(func(*world.Region) {
		w.HostIn.FreeMoves()
		playertest.Ride(v).Seats.Add(w.Player)
		w.In.SetVehicle(v)
		if o, ok := v.(*player.Mob); ok && !playertest.Mob(o).ClientDriven(w.Player) {
			t.Error("the horse is not steered")
		}
		if w.In.Vehicle() != v {
			t.Fatal("not riding")
		}
		w.In.Drive(e, to)
	})
	home := mcdb.ChunkPos{}
	if loaded {
		home = far
	}
	// The vehicle and its rider cross to the other region apart, each in its own time, and the vehicle looks after its
	// riders in its next tick there: ticks counted from here on would pass before that on a slow machine.
	regiontest.Wait(t, w.Dim, home, func(r *world.Region) bool {
		if e.Region() != r {
			return false
		}
		return w.Player.Entity().Region() == r
	})
	ticks := 0
	regiontest.Wait(t, w.Dim, home, func(*world.Region) bool { ticks++; return ticks > 10 })
	regiontest.Run(w.Dim, home, func(r *world.Region) {
		if e.Region() != r || e.Chunk() == far != loaded {
			t.Errorf("vehicle at %v", e.Position())
		}
		if w.Player.Entity().Region() != r || w.In.Vehicle() != v || len(playertest.Ride(v).Seats.Riders()) != 1 || playertest.Ride(v).Seats.Riders()[0] != ride.Rider(w.Player) {
			t.Errorf("rider and vehicle are not together: %d ride, seats kept for %v", len(playertest.Ride(v).Seats.Riders()), playertest.Ride(v).Away())
		}
		if d := w.Player.Entity().Position().Sub(e.Position()).Len(); d > 4 {
			t.Errorf("rider %v blocks from its vehicle", d)
		}
	})
}

// TestSeatBetweenRegions checks what a boat does with the seat of a rider in no region: one crossing to another
// region stays seated, and one who left the game has the seat kept.
func TestSeatBetweenRegions(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenPool(t)
	b := w.Host.SpawnBoat(w.Dim, 0, true, mgl32.Vec3{12, float32(y) + 1, 12}, 0)
	w.Wait(t, func(r *world.Region) bool { return b.Entity().Region() == r })
	w.Run(func(*world.Region) {
		playertest.Ride(b).Seats.Add(w.Player)
		w.In.SetVehicle(b)
		w.In.Cross(b.Entity().Position())
		playertest.Ride(b).Settle()
		if !playertest.Ride(b).Seats.Has(w.Player) || w.In.Vehicle() != any(b) || len(playertest.Ride(b).Away()) != 0 {
			t.Errorf("a rider between regions lost the seat, kept for %v", playertest.Ride(b).Away())
		}
		w.In.Leaving()
		playertest.Ride(b).Settle()
		if playertest.Ride(b).Seats.Has(w.Player) || w.In.Vehicle() != nil || !slices.Equal(playertest.Ride(b).Away(), []int64{*w.In.UniqueID}) {
			t.Errorf("a rider who left: %d ride, seats kept for %v", len(playertest.Ride(b).Seats.Riders()), playertest.Ride(b).Away())
		}
	})
}
