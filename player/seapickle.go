package player

import (
	"maps"

	"github.com/helix-bedrock/helix/server/registry"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Sea pickles stack as BDS 1.26.60's sea pickle item does: a pickle placed on
// a pickle of fewer than 4 adds one to its cluster_count and keeps the rest of its state. Whether
// a new one is dead is the farm's placing rule, by the water it is placed in.

const (
	pickleMaxClusterSize = 3
)

// seaPickleBuiltOver reports whether placing block on the pickle b adds to it.
func seaPickleBuiltOver(blocks *registry.Blocks, b, block uint32) bool {
	if blocks.Name(b) != blockname.SeaPickle || blocks.Name(block) != blockname.SeaPickle {
		return false
	}
	n, _ := blocks.States(b)[statename.ClusterCount].(int32)
	return n < pickleMaxClusterSize
}

// seaPickleState is the pickle placed: one more on the pickle already there, else the item's.
func seaPickleState(pl *Placement) (uint32, bool) {
	blocks := pl.Player.s.reg.Blocks
	if r := pl.Player.entity.Region(); r != nil {
		if b, ok := r.Block(pl.Pos, 0); ok && blocks.Name(b) == blockname.SeaPickle {
			states := maps.Clone(blocks.States(b))
			n, _ := states[statename.ClusterCount].(int32)
			states[statename.ClusterCount] = n + 1
			return blocks.StateID(blockname.SeaPickle, states)
		}
	}
	return pl.Block, true
}
