package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestMinecartPullsMob puts a pig against a minecart: the cart takes it on board, carries
// it in its seat, and lets it go when the cart breaks.
func TestMinecartPullsMob(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	at := mgl32.Vec3{8.5, float32(y) + 1.5, 8.5}
	m := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, at)
	var o *player.Mob
	var ok bool
	w.Run(func(*world.Region) {
		o, ok = w.Host.SpawnMobEvent(w.Dim, entityname.Pig, mgl32.Vec3{9.2, float32(y + 1), 8.5}, 0, "")
	})
	if !ok {
		t.Fatal("no pig")
	}
	w.Wait(t, func(*world.Region) bool { return playertest.Mob(o).Brain.Vehicle() != behavior.NoID })
	var fail string
	w.Run(func(r *world.Region) {
		switch {
		case playertest.Mob(o).Brain.Vehicle() != behavior.ID(m.Entity().UniqueID()):
			fail = "the pig rides something else"
		case !playertest.Ride(m).Seats.Has(playertest.Mob(o).Brain):
			fail = "the cart has no seat for the pig"
		}
		pos, cart := playertest.Mob(o).Brain.Pos(), m.Entity().Position()
		if dx, dz := pos.X-cart[0], pos.Z-cart[2]; dx*dx+dz*dz > 0.25 {
			fail = "the pig is not in its seat"
		}
		m.Break(r, false)
	})
	if fail != "" {
		t.Fatal(fail)
	}
	w.Run(func(*world.Region) {
		if playertest.Mob(o).Brain.Vehicle() != behavior.NoID {
			fail = "the pig still rides after the cart broke"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
	// A cart whose save names the pig as its rider takes it back without touching it.
	far := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{3.5, float32(y) + 1.5, 3.5})
	w.Run(func(*world.Region) { playertest.Minecart(far).AwaitRiders(int64(playertest.Mob(o).Brain.ID())) })
	w.Wait(t, func(*world.Region) bool {
		return playertest.Mob(o).Brain.Vehicle() == behavior.ID(far.Entity().UniqueID())
	})
}
