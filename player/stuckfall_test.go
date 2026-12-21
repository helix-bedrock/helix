package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Suspicious sand breaks where it lands and leaves nothing, as on BDS 1.26.70.
func TestSuspiciousSandCrumbles(t *testing.T) {
	p, d := machineWorld(t)
	table, err := fall.New(p.s.reg.Blocks, func(uint32, cube.Face) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	p.s.SetFalling(table)
	at := cube.Pos{3, 100, 8}
	var f *FallingBlock
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at.Side(cube.FaceDown), blockname.Stone, nil)
		b, _ := p.s.reg.Blocks.Block(blockname.SuspiciousSand)
		f = p.s.SpawnFallingBlock(d, blockCenter(at.Side(cube.FaceUp)), b)
	})
	waitRegion(t, d, func(*world.Region) bool { return f.landed || f.gone })
	onRegion(d, func(r *world.Region) {
		if b, _ := r.Block(at, 0); b != p.s.reg.Blocks.Air() || !f.landed {
			t.Errorf("landed on %s, landed %v, want air", p.s.reg.Blocks.Name(b), f.landed)
		}
	})
}
