package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestBucketKeepsTheMobsSave: a named cod caught in a water bucket keeps its whole save there
// but what a bucket leaves out (its motion, air, target and the like), and poured out again it
// is a new cod with the name, a new unique ID and persistent.
func TestBucketKeepsTheMobsSave(t *testing.T) {
	p, d, at, awards := awardWorld(t)
	fish := awardMob(t, p, d, entityname.Cod, at)
	var held ItemStack
	var oldID int64
	awards(func(r *world.Region) {
		fish.m.SetNameTag("Bob")
		oldID = fish.entity.UniqueID()
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.WaterBucket, Count: 1}
		if !p.bucketMob(r, fish) {
			t.Fatal("cod not caught")
		}
		held = p.inventory.Held()
	})
	if held.Tag[nbtkey.CustomName] != "Bob" || held.Tag[nbtkey.Identifier] != entityname.Cod {
		t.Fatalf("bucket data %v: no CustomName Bob or no identifier", held.Tag)
	}
	for _, k := range bucketDropped {
		if _, ok := held.Tag[k]; ok {
			t.Errorf("bucket data keeps %s", k)
		}
	}
	b, _ := mobBucketOf(entityname.Cod)
	var poured *Mob
	awards(func(r *world.Region) {
		p.s.spawnBucketMob(r, b, held, world.BlockAt(at))
		for _, e := range r.AppendEntities(nil) {
			if o, ok := e.Owner().(*Mob); ok && o.Type() == entityname.Cod && !o.gone {
				poured = o
			}
		}
	})
	if poured == nil {
		t.Fatal("no cod poured out")
	}
	if poured.m.NameTag() != "Bob" || !poured.m.Persistent() || poured.entity.UniqueID() == oldID {
		t.Errorf("poured cod: name %q, persistent %v, ID %d (was %d)", poured.m.NameTag(), poured.m.Persistent(), poured.entity.UniqueID(), oldID)
	}
}
