package world_test

import (
	"maps"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestKeptBlocks writes over each block only an operator may break in a world that keeps them:
// a plain write of another block leaves it, a change of its own state goes through, and a
// forced write (a command's) replaces it. A world that keeps none lets every write through.
func TestKeptBlocks(t *testing.T) {
	reg := regtest.Vanilla(t)
	blocks := reg.Blocks
	for _, kept := range []uint64{uint64(attach.OperatorOnly), 0} {
		d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Kept = kept })
		hold := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), true)
		pos := cube.Pos{8, 0, 8}
		regiontest.Wait(t, d, mcdb.ChunkPos{}, func(r *world.Region) bool {
			_, ok := r.Block(pos, 0)
			return ok
		})
		stone, _ := blocks.Block(blockname.Stone)
		for _, name := range []string{blockname.CommandBlock, blockname.RepeatingCommandBlock, blockname.ChainCommandBlock,
			blockname.StructureBlock, blockname.Allow, blockname.Deny, blockname.BorderBlock} {
			id, _ := blocks.Block(name)
			regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
				if !r.Overwrite(pos, 0, id) {
					t.Fatalf("%s: forced write refused", name)
				}
				if got := r.SetBlock(pos, 0, stone); got != (kept == 0) {
					t.Errorf("kept %x, %s: stone written over it: %v", kept, name, got)
				}
				if kept == 0 {
					return
				}
				if b, _ := r.Block(pos, 0); b != id {
					t.Errorf("%s: %s after a refused write", name, blocks.Name(b))
				}
				if !r.Keeps(id) || r.Keeps(stone) {
					t.Errorf("%s: Keeps %v, stone %v", name, r.Keeps(id), r.Keeps(stone))
				}
				if !r.Overwrite(pos, 0, stone) {
					t.Errorf("%s: forced stone refused", name)
				}
			})
		}
		// A command block's own state, as redstone or its editor change it, still changes.
		regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
			cb, _ := blocks.Block(blockname.CommandBlock)
			r.Overwrite(pos, 0, cb)
			states := maps.Clone(blocks.States(cb))
			states[statename.ConditionalBit] = nbtnum.Bool(true)
			next, ok := blocks.StateID(blockname.CommandBlock, states)
			if !ok || !r.SetBlock(pos, 0, next) {
				t.Errorf("kept %x: own state refused", kept)
			}
			// Forced covers every write fn makes.
			r.Forced(func() {
				if !r.SetBlock(pos, 0, stone) {
					t.Errorf("kept %x: write in Forced refused", kept)
				}
			})
		})
		hold.Release()
	}
}
