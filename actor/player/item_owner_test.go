package player

import (
	"maps"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// TestItemKeepsThrower checks a dropped item is still its thrower's after a save, that an item from nobody has no owner
// then, and that clients are told, whose achievements ask for it.
func TestItemKeepsThrower(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	freeze(d)
	var it *ItemActor
	onRegion(d, func(*world.Region) {
		it = p.s.spawnItem(d, ItemStack{Name: itemname.Diamond, Count: 1}, mgl32.Vec3{8, 90, 8}, mgl32.Vec3{}, dropPickupDelay, dropThrowTime)
	})
	onRegion(d, func(r *world.Region) {
		saved, ok := it.saveEntity(it.entity)
		if !ok || saved.Data[ownerIDTag] != int64(it.thrower) {
			t.Fatalf("saved owner %v, want nobody (%d)", saved.Data[ownerIDTag], it.thrower)
		}
		without := maps.Clone(saved.Data)
		delete(without, ownerIDTag)
		owned := maps.Clone(saved.Data)
		owned[ownerIDTag] = int64(-77)
		for name, c := range map[string]struct {
			data map[string]any
			want any
		}{"nobody": {saved.Data, nil}, "no field": {without, nil}, "player": {owned, int64(-77)}} {
			back, ok := p.s.restoreItem(r, mcdb.ChunkPos{}, chunk.Entity{ID: p.s.newUniqueID(), Data: c.data})
			if !ok {
				t.Fatalf("%s: not loaded", name)
			}
			var got any
			for _, pk := range back.spawnPackets(back.entity) {
				if add, is := pk.(*packet.AddItemActor); is {
					got = add.EntityMetadata[protocol.EntityDataKeyOwner]
				}
			}
			again, _ := back.saveEntity(back.entity)
			if got != c.want || again.Data[ownerIDTag] != int64(back.thrower) {
				t.Errorf("%s: shown owner %v, want %v; saved again %v", name, got, c.want, again.Data[ownerIDTag])
			}
		}
	})
}
