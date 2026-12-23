package player_test

import (
	"sync/atomic"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// rider is a player on a vehicle, with its private state.
type rider struct {
	*player.Player
	in *player.Inside
}

// TestRideFar checks that everyone on a vehicle arrives with it when its driver's client puts it far away in one
// input, into another region: they and the vehicle cross apart, and a rider's own tick comes at another time.
func TestRideFar(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{entityname.Boat, entityname.Horse} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			testRideFar(t, typ)
		})
	}
}

func testRideFar(t *testing.T, typ string) {
	w, y := playertest.OpenPool(t)
	w.HostIn.FreeMoves()
	at := mgl32.Vec3{12, float32(y) + 1, 12}
	v := farVehicle(t, w, typ, at)
	e := playertest.Ride(v).Entity
	far := mcdb.ChunkPos{200, 0}
	defer w.Dim.KeepLoaded(world.Chunks(far), true).Release()
	regiontest.Wait(t, w.Dim, far, func(r *world.Region) bool { _, ok := r.ChunkTicked(far); return ok })
	to := mgl32.Vec3{200*16 + 8, float32(y) + 1, 8}
	// Everyone on it sends an input each tick, also those who come after it: only the driver's moves it.
	var gone atomic.Bool
	input := func(p *player.Inside) {
		if gone.Load() {
			p.Drive(e, to)
		}
	}
	join := func() rider {
		p, in := w.Join(t, at, input)
		return rider{p, in}
	}
	riders := []rider{join()}
	if typ == entityname.Boat {
		riders = append(riders, join())
	}
	w.Run(func(*world.Region) {
		for _, p := range riders {
			if !playertest.Ride(v).Seats.Add(p.Player) {
				t.Error("no seat")
			}
			p.in.SetVehicle(v)
		}
	})
	gone.Store(true)
	// Each crosses in its own time, so ticks count only once all are there; one let off never comes.
	ticks := 0
	regiontest.Wait(t, w.Dim, far, func(r *world.Region) bool {
		if e.Region() != r {
			return false
		}
		for _, p := range riders {
			if playertest.Ride(v).Seats.Has(p.Player) && p.Entity().Region() != r {
				return false
			}
		}
		ticks++
		return ticks > 10
	})
	regiontest.Run(w.Dim, far, func(r *world.Region) {
		if n := len(playertest.Ride(v).Seats.Riders()); n != len(riders) {
			t.Errorf("%d of %d still ride", n, len(riders))
		}
		for i, p := range riders {
			if p.Entity().Region() != r || p.in.Vehicle() != v {
				t.Errorf("rider %d is in region %p of %p, riding %v", i, p.Entity().Region(), r, p.in.Vehicle() != nil)
			}
		}
	})
}
