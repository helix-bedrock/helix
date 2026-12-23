package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/regiontest"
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
				p, d, y := poolWorld(t)
				at := mgl32.Vec3{12, float32(y) + 1, 12}
				v := farVehicle(t, p, d, typ, at)
				rider := zonedRider(t, p.s, d, at, func(*Player) {})
				pearl := &Projectile{s: p.s, owner: rider}
				to := mgl32.Vec3{2, float32(y) + 1, 2}
				runIn(t, d, func(r *world.Region) {
					if !v.riders().Add(rider) {
						t.Error("no seat")
					}
					rider.vehicle = v
					if near {
						pearl.teleportOwner(r, to)
					}
				})
				if !near {
					other := regiontest.OpenFlat(t, p.s.reg, nil)
					runIn(t, other, func(r *world.Region) { pearl.teleportOwner(r, to) })
					runIn(t, d, func(*world.Region) { rider.runQueued() })
				}
				runIn(t, d, func(*world.Region) {
					rides := rider.vehicle == v && v.riders().Has(rider)
					if off := rider.vehicle == nil && !v.riders().Has(rider) && !rider.riding; near && !off || !near && !rides {
						t.Errorf("rides %v, off %v", rides, off)
					}
					if there := rider.feet().Sub(to).Len() < 0.01; there != near {
						t.Errorf("at %v, pearl at %v", rider.feet(), to)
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
		off func(t *testing.T, p *Player, v seatOwner)
		// stays says off moves p back to where it came from.
		stays bool
	}{
		{"asks", func(_ *testing.T, p *Player, _ seatOwner) { p.getOff() }, false},
		{"thrown off", func(_ *testing.T, p *Player, _ seatOwner) { p.leaveVehicle() }, false},
		{"pearl", func(_ *testing.T, p *Player, _ seatOwner) { p.pearlTeleport(back) }, true},
		{"vehicle lets go", func(t *testing.T, p *Player, v seatOwner) {
			// The vehicle's region runs meanwhile, this one waits for it.
			done := make(chan struct{})
			p.dim.RunAt(apartFar, func(*world.Region) {
				defer close(done)
				letOffAll(v)
			})
			select {
			case <-done:
			case <-time.After(time.Minute):
				t.Error("the vehicle's region never ran")
			}
		}, false},
	} {
		for _, typ := range []string{entityname.Boat, entityname.Horse} {
			t.Run(c.name+" "+typ, func(t *testing.T) {
				t.Parallel()
				testLeaveApart(t, typ, c.stays, func(p *Player, v seatOwner) { c.off(t, p, v) })
			})
		}
	}
}

// apartFar is the chunk the vehicle of testLeaveApart goes to, in a region of its own.
var apartFar = mcdb.ChunkPos{200, 0}

// testLeaveApart puts the vehicle in its new region and its rider in the old one, on its way after it, and takes the
// rider off there. stays says off moves it, so that it does not follow.
func testLeaveApart(t *testing.T, typ string, stays bool, off func(p *Player, v seatOwner)) {
	owner, d, y := poolWorld(t)
	defer d.KeepLoaded(world.Chunks(apartFar), true).Release()
	regiontest.Wait(t, d, apartFar, func(r *world.Region) bool { _, ok := r.ChunkTicked(apartFar); return ok })
	at := mgl32.Vec3{12, float32(y) + 1, 12}
	v := farVehicle(t, owner, d, typ, at)
	e := v.rideEntity()
	rider := zonedRider(t, owner.s, d, at, (*Player).runQueued)
	to := mgl32.Vec3{float32(apartFar[0])*16 + 8, float32(y) + 1, 8}
	runIn(t, d, func(*world.Region) {
		if o, isMob := v.(*Mob); isMob {
			o.m.SetPos(vec(to))
		}
		if !moveVehicle(v, world.Movement{Pos: to, Rot: e.Rotation(), Tick: e.Tick()}) {
			t.Error("the vehicle did not move")
		}
	})
	regiontest.Wait(t, d, apartFar, func(r *world.Region) bool { return e.Region() == r })
	runIn(t, d, func(*world.Region) { rider.takeAlong() })
	regiontest.Run(d, apartFar, func(*world.Region) {
		if !v.riders().Add(rider) {
			t.Error("no seat")
		}
	})
	runIn(t, d, func(*world.Region) {
		rider.vehicle = v
		if !rider.apartFromVehicle() {
			t.Error("the rider is with the vehicle")
		}
		off(rider, v)
		if !stays {
			applyMovement(rider, moveTo(to, rider.entity.Rotation(), rider.entity.Tick()))
			rider.takeAlong()
		}
	})
	home := apartFar
	if stays {
		home = mcdb.ChunkPos{}
	}
	regiontest.Wait(t, d, home, func(r *world.Region) bool { return rider.entity.Region() == r && rider.vehicle == nil })
	regiontest.Wait(t, d, apartFar, func(*world.Region) bool { return !v.riders().Has(rider) })
	regiontest.Run(d, home, func(r *world.Region) {
		if rider.entity.Region() != r || rider.vehicle != nil || rider.riding {
			t.Errorf("rider at %v, riding %v", rider.entity.Position(), rider.vehicle != nil || rider.riding)
		}
	})
	regiontest.Run(d, apartFar, func(*world.Region) {
		if k, ok := v.(seatKeeper); ok && len(*k.away()) != 0 {
			t.Errorf("seats kept for %v", *k.away())
		}
	})
}
