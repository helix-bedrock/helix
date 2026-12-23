package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestRedstoneOreLightsWhenTouched checks that a player standing on redstone ore lights it, that a
// sneaking one does not, and that a click lights it and is left to the held item.
func TestRedstoneOreLightsWhenTouched(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.ores = blockuse.OresOf(p.s.reg.Blocks)
	dark, _ := p.s.reg.Blocks.Block(blockname.RedstoneOre)
	lit, _ := p.s.reg.Blocks.Block(blockname.LitRedstoneOre)
	at := cube.Pos{8, y, 8}
	var sneaked, stood, clicked uint32
	var used bool
	onRegion(d, func(r *world.Region) {
		touch := func(fn func()) uint32 {
			r.SetBlock(at, 0, dark)
			fn()
			b, _ := r.Block(at, 0)
			return b
		}
		feet := mgl32.Vec3{8.5, float32(y + 1), 8.5}
		sneaked = touch(func() { p.s.standOnOre(r, feet, true) })
		stood = touch(func() { p.s.standOnOre(r, feet, false) })
		clicked = touch(func() { used = p.useRedstoneOre(r, &BlockUse{Pos: at}) })
	})
	if sneaked != dark {
		t.Error("a sneaking player lit the ore")
	}
	if stood != lit {
		t.Error("standing on the ore did not light it")
	}
	if clicked != lit || used {
		t.Errorf("the click lit the ore: %v, and took the click: %v", clicked == lit, used)
	}
}
