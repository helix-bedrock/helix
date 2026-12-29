package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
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
	// On the ground: one begun in it falls through, out of reach of a pig that comes a moment later.
	cart := p.s.SpawnMinecart(d, entityname.Minecart, at.Add(mgl32.Vec3{0, vehicle.CartOffset, 3}))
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
		p.s.captureStructure(r, cube.Pos{9, y - 2, 9}, [3]int32{4, 5, 6}, structure.Save{Entities: true}, func(t *mcdb.StructureTemplate) { saved = t })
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

// TestStructureTakesOverhangingEntities checks that a save takes an entity by its box and not by its position: a boat and a
// cart hang over the edge of the saved box from beside it, and one boat a whole
// block away stays out.
func TestStructureTakesOverhangingEntities(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	freeze(d)
	p.s.setUpMobs()
	// The saved box is x 0 to 3; the next chunk begins at x -1.
	air := float32(y) + 20
	p.s.SpawnBoat(d, 0, false, mgl32.Vec3{-0.5, air, 10.5}, 0)
	p.s.SpawnBoat(d, 0, false, mgl32.Vec3{-2, air, 10.5}, 0)
	p.s.SpawnMinecart(d, entityname.Minecart, mgl32.Vec3{4.3, air, 10.5})
	var saved *mcdb.StructureTemplate
	runIn(t, d, func(r *world.Region) {
		p.s.captureStructure(r, cube.Pos{0, y + 18, 8}, [3]int32{4, 5, 6}, structure.Save{Entities: true}, func(t *mcdb.StructureTemplate) { saved = t })
	})
	if saved == nil {
		t.Fatal("capture did not finish at once")
	}
	found := map[any]int{}
	for _, e := range saved.Entities {
		found[e[nbtkey.Identifier]]++
	}
	if len(saved.Entities) != 2 || found[entityname.Boat] != 1 || found[entityname.Minecart] != 1 {
		t.Errorf("saved %v", found)
	}
}

// TestStructureOwner checks who owns the copy of a tamed wolf: the player who placed the structure, nobody when no player
// did, and that a wild wolf's copy stays wild.
func TestStructureOwner(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	const first, placer, nobody = int64(11), int64(22), int64(behavior.NoID)
	for _, c := range []struct{ saved, owner, want int64 }{
		{first, placer, placer}, {first, 0, nobody}, {nobody, placer, nobody},
	} {
		wolf := map[string]any{nbtkey.UniqueID: int64(5), mobKeyOwner: c.saved}
		data, _ := newStructureIDs(p.s, []map[string]any{wolf}, c.owner).entity(wolf)
		if data[mobKeyOwner] != c.want {
			t.Errorf("a wolf of %d placed by %d belongs to %v", c.saved, c.owner, data[mobKeyOwner])
		}
	}
}
