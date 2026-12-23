package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestStructureRiders checks the copies a structure makes of a boat a player sits in and of a cart with a pig: the
// copied boat has a free seat, and the copied pig rides the copied cart while the first pig stays in its own.
func TestStructureRiders(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	p.gameMode, p.flush = GameModeSurvival, func() {}
	p.s.setUpMobs()
	at := mgl32.Vec3{10.5, float32(y), 10.5}
	b := p.s.SpawnBoat(d, 0, true, at, 0)
	cart := p.s.SpawnMinecart(d, entityname.Minecart, at.Add(mgl32.Vec3{0, 0, 3}))
	var pig *Mob
	onRegion(d, func(*world.Region) { pig, _ = p.s.SpawnMobEvent(d, entityname.Pig, at.Add(mgl32.Vec3{0, 0, 3}), 0, "") })
	waitRegion(t, d, func(r *world.Region) bool {
		return b.entity.Region() == r && len(cart.seats.Riders()) == 1 && cart.cart.OnGround
	})
	var saved *mcdb.StructureTemplate
	runIn(t, d, func(r *world.Region) {
		mount(b, p)
		if p.vehicle != seatOwner(b) {
			t.Fatal("not in the boat")
		}
		p.s.captureStructure(r, cube.Pos{9, y - 2, 9}, [3]int32{4, 5, 6}, captureOptions{entities: true}, func(t *mcdb.StructureTemplate) { saved = t })
		if saved == nil {
			t.Fatal("capture did not finish at once")
		}
		raw, err := saved.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if saved, err = mcdb.DecodeStructureTemplate(raw); err != nil {
			t.Fatal(err)
		}
		p.s.LoadStructureAt(r, saved, cube.Pos{9, y + 6, 1}, StructureLoad{IncludeEntities: true, Integrity: 100})
	})
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool { ticks++; return ticks > 20 })
	runIn(t, d, func(r *world.Region) {
		boats, carts := 0, 0
		for _, e := range r.AppendEntities(nil) {
			switch o := e.Owner().(type) {
			case *Boat:
				if boats++; o != b && seatsHeld(o) {
					t.Errorf("the copied boat keeps a seat for %v", o.awayIDs)
				}
				if o != b && len(o.awayIDs) != 0 {
					t.Errorf("the copied boat waits for %v", o.awayIDs)
				}
			case *Minecart:
				carts++
				riders := o.seats.Riders()
				if len(riders) != 1 {
					t.Errorf("%d riders in a cart", len(riders))
				} else if own := riders[0].RideID() == pig.entity.UniqueID(); own != (o == cart) {
					t.Errorf("the first pig rides the copied cart")
				}
			}
		}
		if boats != 2 || carts != 2 {
			t.Errorf("%d boats and %d carts", boats, carts)
		}
	})
}
