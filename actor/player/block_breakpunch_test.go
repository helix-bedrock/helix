package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestPunchPutsOutFire checks that punching a block puts out the fire on it only for who may break
// the block: not in adventure mode, not over a deny block, not without the ability to mine.
func TestPunchPutsOutFire(t *testing.T) {
	p, d := apiWorld(t, func(*Setup) {})
	at := cube.Pos{2, 1, 2}
	fire := at.Side(cube.FaceUp)
	for _, c := range []struct {
		// name says who punches, under is the block below the one punched, and out whether the fire goes.
		name  string
		mode  int32
		mines bool
		under string
		out   bool
	}{
		{"survival", GameModeSurvival, true, blockname.Stone, true},
		{"adventure", GameModeAdventure, true, blockname.Stone, false},
		{"adventure over an allow block", GameModeAdventure, true, blockname.Allow, true},
		{"over a deny block", GameModeSurvival, true, blockname.Deny, false},
		{"without the right to mine", GameModeSurvival, false, blockname.Stone, false},
	} {
		runIn(t, d, func(r *world.Region) {
			setNamed(t, p, r, at.Side(cube.FaceDown), c.under, nil)
			setNamed(t, p, r, at, blockname.Netherrack, nil)
			setNamed(t, p, r, fire, blockname.Fire, nil)
			p.gameMode = c.mode
			p.abilities.SetFlag(AbilityLayerBase, AbilityMine, c.mines)
			p.startBreak(r, at, int32(cube.FaceUp))
			p.stopBreak()
			b, _ := r.Block(fire, 0)
			if out := b == p.s.reg.Blocks.Air(); out != c.out {
				t.Errorf("%s: fire out %v, want %v", c.name, out, c.out)
			}
		})
	}
}
