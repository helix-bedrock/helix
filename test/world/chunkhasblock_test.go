package world_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestChunkHasBlock finds a block placed in a chunk, and no longer once it is removed,
// though the sub chunk's palette may still list it.
func TestChunkHasBlock(t *testing.T) {
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	portal, _ := reg.Blocks.Block(blockname.EndPortal)
	pos := mcdb.ChunkPos{-1, 0}
	at := cube.Pos{-3, 60, 5}
	regiontest.Run(d, pos, func(r *world.Region) {
		if has, loaded := r.ChunkHasBlock(pos, portal); has || !loaded {
			t.Errorf("fresh chunk: has %v loaded %v, want false true", has, loaded)
		}
		r.SetBlock(at, 0, portal)
		if has, _ := r.ChunkHasBlock(pos, portal); !has {
			t.Error("placed end portal not found")
		}
		if has, _ := r.ChunkHasBlock(mcdb.ChunkPos{0, 0}, portal); has {
			t.Error("end portal found in the next chunk")
		}
		r.SetBlock(at, 0, reg.Blocks.Air())
		if has, _ := r.ChunkHasBlock(pos, portal); has {
			t.Error("removed end portal still found")
		}
	})
	if has, loaded := chunkHasBlockOff(d, mcdb.ChunkPos{900, 900}, portal); has || loaded {
		t.Errorf("unloaded chunk: has %v loaded %v, want false false", has, loaded)
	}
}

// chunkHasBlockOff asks ChunkHasBlock about pos on the region of chunk 0, 0.
func chunkHasBlockOff(d *world.Dimension, pos mcdb.ChunkPos, block uint32) (has, loaded bool) {
	done := make(chan struct{})
	d.RunAt(mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		has, loaded = r.ChunkHasBlock(pos, block)
		close(done)
	})
	<-done
	return has, loaded
}
