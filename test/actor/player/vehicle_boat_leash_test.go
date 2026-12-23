package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestBoatLeash ties a boat to a player with a lead, saves it with the holder, pulls it
// towards the player past the hard distance, and unties it with an empty use.
func TestBoatLeash(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Owned: true})
	pp := w.Player.Entity().Position()
	b := w.LoadBoat(t, mgl32.Vec3{pp[0] + 1, pp[1], pp[2]}, nil)
	me := behavior.ID(w.Player.Entity().UniqueID())
	*w.In.Flush = func() {}
	w.Run(func(*world.Region) {
		w.Player.Inventory().SetItem(w.Player.HeldSlot(), player.ItemStack{Name: itemname.Lead, Count: 1})
		playertest.Boat(b).Use(w.Player)
		if playertest.Boat(b).LeashHolder() != me || w.In.Riding() {
			t.Fatalf("holder %v (want %v), riding %v", playertest.Boat(b).LeashHolder(), me, w.In.Riding())
		}
		if saved := playertest.Boat(b).SavedLeasher(); saved != int64(me) {
			t.Errorf("saved leasher %v", saved)
		}
		// Past the hard distance the lead pulls it towards the holder.
		b.Entity().Apply(world.Movement{Pos: pp.Add(mgl32.Vec3{6, 0, 0}), Rot: b.Entity().Rotation(), Tick: b.Entity().Tick()})
		playertest.Boat(b).Motion.Vel = mgl32.Vec3{}
	})
	w.Run(func(r *world.Region) {
		playertest.Boat(b).LeashTick(r)
		if playertest.Boat(b).Motion.Vel[0] >= 0 {
			t.Errorf("not pulled towards the holder: vel %v", playertest.Boat(b).Motion.Vel)
		}
		// The holder's use with an empty hand takes the lead off.
		w.Player.Inventory().SetItem(w.Player.HeldSlot(), player.ItemStack{})
		playertest.Boat(b).Use(w.Player)
		if playertest.Boat(b).LeashHolder() != behavior.NoID {
			t.Errorf("still tied to %v", playertest.Boat(b).LeashHolder())
		}
	})
}

// TestBoatLeashBreaks breaks a boat's lead past the max distance.
func TestBoatLeashBreaks(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{Owned: true})
	pp := w.Player.Entity().Position()
	b := w.LoadBoat(t, mgl32.Vec3{pp[0] + 1, pp[1], pp[2]}, nil)
	w.Run(func(r *world.Region) {
		playertest.Boat(b).SetLeashHolder(behavior.ID(w.Player.Entity().UniqueID()))
		b.Entity().Apply(world.Movement{Pos: pp.Add(mgl32.Vec3{player.BoatLeashMax + 1, 0, 0}), Rot: b.Entity().Rotation(), Tick: b.Entity().Tick()})
		playertest.Boat(b).LeashTick(r)
		if playertest.Boat(b).LeashHolder() != behavior.NoID {
			t.Errorf("lead held past the max distance")
		}
	})
}
