package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/world"
)

// TestCreativeFullBagExchange checks what a creative player with no free slot gets from a mob: a
// caught fish takes the place of the water bucket, and milk falls to the ground beside the
// empty buckets, which stay.
func TestCreativeFullBagExchange(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.gameMode = GameModeCreative
	freeze(d)
	near := p.entity.Position().Add(mgl32.Vec3{1, 0, 0})
	var cod, cow *Mob
	onRegion(d, func(*world.Region) {
		cod, _ = p.s.SpawnMob(d, entityname.Cod, near, 0)
		cow, _ = p.s.SpawnMobEvent(d, entityname.Cow, near, 0, "minecraft:ageable_grow_up")
	})
	if cod == nil || cow == nil {
		t.Fatal("no cod or no cow")
	}
	waitTicks(t, d, 3)
	bucket, _ := p.s.reg.Items.ByName(itemname.Bucket)
	runIn(t, d, func(r *world.Region) {
		for i := range p.inventory.main {
			p.inventory.main[i] = ItemStack{Name: blockname.Cobblestone, Count: 64}
		}
		held := &p.inventory.main[p.inventory.held]
		*held = ItemStack{Name: itemname.WaterBucket, Count: 1}
		if !p.bucketMob(r, cod) || held.Name != itemname.CodBucket {
			t.Errorf("caught a cod: holds %+v", *held)
		}
		*held = ItemStack{Name: itemname.Bucket, Count: 3}
		tx := &protocol.UseItemOnEntityTransactionData{HotBarSlot: int32(p.inventory.held)} //nolint:gosec // a hotbar slot
		tx.HeldItem.Stack.NetworkID = int32(bucket.ID)
		p.interactMob(cow, tx)
		if held.Name != itemname.Bucket || held.Count != 3 {
			t.Errorf("milked: holds %+v, want the three buckets", *held)
		}
	})
	waitRegion(t, d, func(r *world.Region) bool {
		for _, e := range r.AppendEntities(nil) {
			if i, ok := e.Owner().(*ItemActor); ok && i.Stack().Name == itemname.MilkBucket {
				return true
			}
		}
		return false
	})
}
