package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestOperatorOnlyBlocksBreak checks the break side of the block data's operator-only
// flags: a creative player who is no operator breaks stone but neither a command or
// structure block nor a world builder's block, and an operator breaks the operator blocks.
func TestOperatorOnlyBlocksBreak(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	names := []string{blockname.Stone, blockname.CommandBlock, blockname.ChainCommandBlock, blockname.RepeatingCommandBlock, blockname.StructureBlock, blockname.Allow, blockname.Deny, blockname.BorderBlock, blockname.Chalkboard}
	onRegion(d, func(r *world.Region) {
		op := p.abilities
		member := DefaultAbilities()
		member.SetGameMode(GameModeCreative, GameModeCreative)
		for i, name := range names {
			pos := cube.Pos{2 + i, -50, 4}
			setNamed(t, p, r, pos, name, nil)
			p.abilities = op
			b, _ := r.Block(pos, 0)
			if !attach.WorldBuilder.Of(p.s.reg.Blocks, b) && !vanillaBlockPermission(p, pos, 0, true) {
				t.Errorf("an operator may not break %s", name)
			}
			p.abilities = member
			if got, want := vanillaBlockPermission(p, pos, 0, true), name == blockname.Stone; got != want {
				t.Errorf("a creative player without operator rights breaks %s: %v, want %v", name, got, want)
			}
		}
		p.abilities = op
	})
}
