package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestSnifferDigs lets a sniffer catch a scent, walk to a patch of dirt and dig.
func TestSnifferDigs(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:dirt", nil)
	p.s.setUpMobs()
	var o *Mob
	var ok bool
	dirt, _ := p.s.reg.Blocks.Block("minecraft:dirt")
	onRegion(d, func(r *world.Region) {
		// A flat dirt floor: the world's own is one strip of the block asked for.
		for x := range 16 {
			for z := range 16 {
				r.SetBlock(cube.Pos{x, y, z}, 0, p.s.reg.Blocks.Air())
				r.SetBlock(cube.Pos{x, y - 1, z}, 0, dirt)
			}
		}
	})
	onRegion(d, func(*world.Region) {
		o, ok = p.s.SpawnMobEvent(d, "minecraft:sniffer", mgl32.Vec3{8.5, float32(y), 8.5}, 0, "minecraft:spawn_adult")
	})
	if !ok {
		t.Fatal("no sniffer")
	}
	// The sniffer's own scent timer gives it the dig goal; it then walks to a spot and digs.
	waitRegion(t, d, func(*world.Region) bool { return o.m.Flag(behavior.FlagDigging) })
}
