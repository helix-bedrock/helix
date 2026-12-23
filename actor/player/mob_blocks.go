package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// --- mob.BlockEnv ---

// ItemBlock is the block a mob's carried item places, as a player's placing finds it: the
// item's own saved state, its Data the state ID.
func (s *Host) ItemBlock(it behavior.Item) (behavior.PlacedBlock, bool) {
	id, ok := s.itemBlock(realStack(it))
	if !ok {
		return behavior.PlacedBlock{}, false
	}
	return behavior.PlacedBlock{Name: s.reg.Blocks.Name(id), Data: id}, true
}

// BlockItem is one of the block as an item, ItemStack(block, 1): the block's state kept on
// the stack, as BDS's take_block makes it, so the block put down again is the one taken.
func (s *Host) BlockItem(b behavior.Block) behavior.Item {
	blocks := s.reg.Blocks
	id, ok := b.Data.(uint32)
	if !ok {
		if id, ok = blocks.Block(b.Name); !ok {
			return behavior.Item{Name: b.Name, Count: 1}
		}
	}
	st := ItemStack{Name: blocks.Name(id), Count: 1, Block: map[string]any{nbtkey.BlockName: blocks.Name(id), nbtkey.States: blocks.States(id), nbtkey.Version: blocks.Version(id)}}
	return behavior.Item{Name: st.Name, Count: 1, Data: st}
}

// MayPlace is a block's mayPlace at pos for a mob putting it down on the block below: what
// holds attached blocks, the plants' soil and survival, and no entity that blocks building
// in the way. A player's reach and its own box are not asked.
func (s *Host) MayPlace(r *world.Region, p behavior.Pos, block string) bool {
	id, ok := s.reg.Blocks.Block(block)
	if !ok || r == nil {
		return false
	}
	pos := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	if s.reg.Blocks.Name(id) == blockname.SnowLayer && s.falling != nil && !s.falling.SnowSurvives(r, pos) {
		// TopSnowBlock's mayPlace is its survive check (the snow golem's trail).
		return false
	}
	if !s.attach.MayPlace(r, pos, id, cube.FaceUp) {
		return false
	}
	if s.farm != nil && !s.farm.MayPlace(r, pos, id) {
		return false
	}
	return !s.obstructed(r, pos, id)
}
