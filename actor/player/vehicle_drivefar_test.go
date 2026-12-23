package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// driveTo is one input of p with its vehicle v predicted at pos.
func driveTo(p *Player, v *world.Entity, pos mgl32.Vec3) {
	handlePlayerAuthInput(p, &packet.PlayerAuthInput{
		Position: pos, Tick: p.lastInputTick + 1, ClientPredictedVehicle: protocol.Option(v.UniqueID()),
	})
}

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

func testDriveFar(t *testing.T, typ string, loaded bool) {
	p, d, y := poolWorld(t)
	p.gameMode, p.flush = GameModeSurvival, func() {}
	at := mgl32.Vec3{12, float32(y) + 1, 12}
	var v seatOwner
	if typ == entityname.Boat {
		b := p.s.SpawnBoat(d, 0, true, at, 0)
		waitRegion(t, d, func(r *world.Region) bool { return b.entity.Region() == r })
		v = b
	} else {
		p.s.setUpMobs()
		var o *Mob
		onRegion(d, func(*world.Region) { o, _ = p.s.SpawnMobEvent(d, typ, at, 0, "minecraft:ageable_grow_up") })
		waitRegion(t, d, func(r *world.Region) bool { return o.entity != nil && o.entity.Region() == r })
		runIn(t, d, func(*world.Region) { o.m.Fire("minecraft:on_tame") })
		waitRegion(t, d, func(*world.Region) bool { return len(o.m.Inventory()) > 1 })
		runIn(t, d, func(*world.Region) { o.m.SetInventorySlot(0, mobItem(ItemStack{Name: "minecraft:saddle", Count: 1})) })
		waitRegion(t, d, func(*world.Region) bool { return o.m.Flag(flagSaddled) })
		v = o
	}
	far := mcdb.ChunkPos{200, 0}
	if loaded {
		defer d.KeepLoaded(world.Chunks(far), true).Release()
		regiontest.Wait(t, d, far, func(r *world.Region) bool { _, ok := r.ChunkTicked(far); return ok })
	}
	to := mgl32.Vec3{200*16 + 8, float32(y) + 1, 8}
	e := v.rideEntity()
	runIn(t, d, func(*world.Region) {
		p.s.handlers.movement = applyMovement
		v.riders().Add(p)
		p.vehicle = v
		if o, ok := v.(*Mob); ok && !o.clientDriven(p) {
			t.Error("the horse is not steered")
		}
		if p.vehicle != v {
			t.Fatal("not riding")
		}
		driveTo(p, e, to)
	})
	home := mcdb.ChunkPos{}
	if loaded {
		home = far
	}
	ticks := 0
	regiontest.Wait(t, d, home, func(r *world.Region) bool { ticks++; return ticks > 10 })
	regiontest.Run(d, home, func(r *world.Region) {
		if e.Region() != r || e.Chunk() == far != loaded {
			t.Errorf("vehicle at %v", e.Position())
		}
		if loaded && typ == entityname.Horse {
			// The rider moves with where the horse was at its input, so it stays behind and is let off.
			if len(v.riders().Riders()) != 0 || seatsHeld(v.(*Mob)) {
				t.Error("the horse keeps a seat for a rider who is not there")
			}
			return
		}
		if p.entity.Region() != r || p.vehicle != v || len(v.riders().Riders()) != 1 || v.riders().Riders()[0] != ride.Rider(p) {
			t.Error("rider and vehicle are not together")
		}
		if d := p.entity.Position().Sub(e.Position()).Len(); d > 4 {
			t.Errorf("rider %v blocks from its vehicle", d)
		}
	})
}
