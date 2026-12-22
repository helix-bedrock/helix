package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestFallingBlockInCobweb drops sand into a cobweb: the web holds it up for a long time
// instead of letting it straight through.
func TestFallingBlockInCobweb(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	blocks := p.s.reg.Blocks
	web, ok1 := blocks.Block(blockname.Web)
	sand, ok2 := blocks.Block("minecraft:sand")
	if !ok1 || !ok2 {
		t.Skip("no blocks")
	}
	at := cube.Pos{8, y + 4, 8}
	onRegion(d, func(r *world.Region) { r.SetBlock(at, 0, web) })
	f := p.s.SpawnFallingBlock(d, mgl32.Vec3{8.5, float32(y) + 6.5, 8.5}, sand)
	if f == nil {
		t.Skip("no falling block")
	}
	n := 0
	var height float32
	var gone bool
	waitRegion(t, d, func(*world.Region) bool {
		n++
		gone = f.gone
		if e := f.Entity(); e != nil && !gone {
			height = e.Position()[1]
		}
		return n > 100
	})
	if gone || height < float32(at[1]) {
		t.Fatalf("after 100 ticks the sand is at %v (gone %v), the web is at %d", height, gone, at[1])
	}
}
