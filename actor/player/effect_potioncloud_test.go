package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestCloudKeepsOwner loads clouds saved by BDS, by an older Helix and by one that loaded a BDS
// cloud without finding its owner: each keeps its owner and is saved under BDS's key alone.
func TestCloudKeepsOwner(t *testing.T) {
	t.Parallel()
	const owner = int64(-4294967295)
	for name, keys := range map[string]map[string]any{
		"BDS": {"OwnerID": owner}, "old Helix": {"OwnerId": owner}, "both": {"OwnerID": owner, "OwnerId": int64(0)},
	} {
		p, d := machineWorld(t)
		runIn(t, d, func(r *world.Region) {
			data := map[string]any{nbtkey.Identifier: entityname.AreaEffectCloud, nbtkey.Pos: []float32{1, 10, 1}}
			for k, v := range keys {
				data[k] = v
			}
			if !p.s.loadCloud(r, mcdb.ChunkPos{}, chunk.Entity{ID: 5, Data: data}) {
				t.Fatal("the cloud did not load")
			}
			c, ok := p.s.entityByID(r, 5).(*AreaEffectCloud)
			if !ok {
				t.Fatal("no cloud in the world")
			}
			saved, _ := c.saveEntity(c.entity)
			if _, old := saved.Data["OwnerId"]; saved.Data["OwnerID"] != owner || old {
				t.Errorf("%s: saved owner %v, old key kept: %v", name, saved.Data["OwnerID"], old)
			}
		})
	}
}
