package player_test

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestPearlTakesRiderOff checks that a player whose ender pearl lands gets off what it rides and goes to the pearl,
// as on BDS 1.26.70 (boat, minecart and horse, in the Overworld and the Nether), and that a pearl which lands in
// another dimension than its thrower's leaves the thrower in the seat.
func TestPearlTakesRiderOff(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{entityname.Boat, entityname.Horse} {
		for _, near := range []bool{true, false} {
			t.Run(typ+map[bool]string{true: "", false: " in another dimension"}[near], func(t *testing.T) {
				t.Parallel()
				w, y := playertest.OpenPool(t)
				at := mgl32.Vec3{12, float32(y) + 1, 12}
				v := farVehicle(t, w, typ, at)
				rider, in := w.Join(t, at, nil)
				pearl := playertest.Projectile(w.HostIn.NewProjectile(player.ProjectileSpec{}, at, mgl32.Vec3{0, 1, 0}, 0, rider))
				to := mgl32.Vec3{2, float32(y) + 1, 2}
				w.Run(func(r *world.Region) {
					if !playertest.Ride(v).Seats.Add(rider) {
						t.Error("no seat")
					}
					in.SetVehicle(v)
					if near {
						pearl.TeleportOwner(r, to)
					}
				})
				if !near {
					other := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
					regiontest.Run(other, mcdb.ChunkPos{}, func(r *world.Region) { pearl.TeleportOwner(r, to) })
					w.Run(func(*world.Region) { in.RunQueued() })
				}
				w.Run(func(*world.Region) {
					rides := in.Vehicle() == v && playertest.Ride(v).Seats.Has(rider)
					if off := in.Vehicle() == nil && !playertest.Ride(v).Seats.Has(rider) && !in.Riding(); near && !off || !near && !rides {
						t.Errorf("rides %v, off %v", rides, off)
					}
					if there := rider.Position().Sub(to).Len() < 0.01; there != near {
						t.Errorf("at %v, pearl at %v", rider.Position(), to)
					}
				})
			})
		}
	}
}

// TestLeaveApart checks every way off a vehicle in the tick in which the vehicle has left for another region and
// its rider has not: the rider is off, the seat is free, and who was moved elsewhere stays there.
func TestLeaveApart(t *testing.T) {
	t.Parallel()
	back := mgl32.Vec3{2, 64, 2}
	for _, c := range []struct {
		name string
		// off takes p off v, from p's region.
		off func(t *testing.T, w *playertest.World, p *player.Inside, v any)
		// stays says off moves p back to where it came from.
		stays bool
	}{
		{"asks", func(_ *testing.T, _ *playertest.World, p *player.Inside, _ any) { p.GetOff() }, false},
		{"thrown off", func(_ *testing.T, _ *playertest.World, p *player.Inside, _ any) { p.LeaveVehicle() }, false},
		{"pearl", func(_ *testing.T, _ *playertest.World, p *player.Inside, _ any) { p.PearlLanded(back) }, true},
		{"vehicle lets go", func(t *testing.T, w *playertest.World, _ *player.Inside, v any) {
			// The vehicle's region runs meanwhile, this one waits for it.
			done := make(chan struct{})
			w.Dim.RunAt(apartFar, func(*world.Region) {
				defer close(done)
				playertest.Ride(v).LetOffAll()
			})
			select {
			case <-done:
			case <-time.After(testwait.Limit):
				t.Error("the vehicle's region never ran")
			}
		}, false},
	} {
		for _, typ := range []string{entityname.Boat, entityname.Horse} {
			t.Run(c.name+" "+typ, func(t *testing.T) {
				t.Parallel()
				testLeaveApart(t, typ, c.stays, func(w *playertest.World, p *player.Inside, v any) { c.off(t, w, p, v) })
			})
		}
	}
}

// apartFar is the chunk the vehicle of testLeaveApart goes to, in a region of its own.
var apartFar = mcdb.ChunkPos{200, 0}

// testLeaveApart puts the vehicle in its new region and its rider in the old one, on its way after it, and takes the
// rider off there. stays says off moves it, so that it does not follow.
func testLeaveApart(t *testing.T, typ string, stays bool, off func(w *playertest.World, p *player.Inside, v any)) {
	w, y := playertest.OpenPool(t)
	defer w.Dim.KeepLoaded(world.Chunks(apartFar), true).Release()
	regiontest.Wait(t, w.Dim, apartFar, func(r *world.Region) bool { _, ok := r.ChunkTicked(apartFar); return ok })
	at := mgl32.Vec3{12, float32(y) + 1, 12}
	v := farVehicle(t, w, typ, at)
	e := playertest.Ride(v).Entity
	rider, in := w.Join(t, at, func(in *player.Inside) { in.RunQueued() })
	to := mgl32.Vec3{float32(apartFar[0])*16 + 8, float32(y) + 1, 8}
	w.Run(func(*world.Region) {
		if o, isMob := v.(*player.Mob); isMob {
			playertest.Mob(o).Brain.SetPos(behavior.Vec3{X: to[0], Y: to[1], Z: to[2]})
		}
		if !playertest.Ride(v).Move(world.Movement{Pos: to, Rot: e.Rotation(), Tick: e.Tick()}) {
			t.Error("the vehicle did not move")
		}
	})
	regiontest.Wait(t, w.Dim, apartFar, func(r *world.Region) bool { return e.Region() == r })
	w.Run(func(*world.Region) { in.TakeAlong() })
	regiontest.Run(w.Dim, apartFar, func(*world.Region) {
		if !playertest.Ride(v).Seats.Add(rider) {
			t.Error("no seat")
		}
	})
	w.Run(func(*world.Region) {
		in.SetVehicle(v)
		if !in.Apart() {
			t.Error("the rider is with the vehicle")
		}
		off(w, in, v)
		if !stays {
			in.MoveTo(to)
			in.TakeAlong()
		}
	})
	home := apartFar
	if stays {
		home = mcdb.ChunkPos{}
	}
	regiontest.Wait(t, w.Dim, home, func(r *world.Region) bool { return rider.Entity().Region() == r && in.Vehicle() == nil })
	regiontest.Wait(t, w.Dim, apartFar, func(*world.Region) bool { return !playertest.Ride(v).Seats.Has(rider) })
	regiontest.Run(w.Dim, home, func(r *world.Region) {
		if rider.Entity().Region() != r || in.Vehicle() != nil || in.Riding() {
			t.Errorf("rider at %v, riding %v", rider.Entity().Position(), in.Vehicle() != nil || in.Riding())
		}
	})
	regiontest.Run(w.Dim, apartFar, func(*world.Region) {
		if away := playertest.Ride(v).Away(); len(away) != 0 {
			t.Errorf("seats kept for %v", away)
		}
	})
}
