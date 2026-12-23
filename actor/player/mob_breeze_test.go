package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
)

// TestBreezeShoots puts a breeze near an iron golem: it shoots wind charges at it, which it
// only does while its navigation is idle (is_navigating).
func TestBreezeShoots(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	var o, g *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, "minecraft:breeze", mgl32.Vec3{8.5, float32(y + 1), 8.5}, 0, "")
		g, _ = p.s.SpawnMobEvent(d, "minecraft:iron_golem", mgl32.Vec3{8.5, float32(y + 1), 14.5}, 0, "")
	})
	if o == nil || g == nil {
		t.Fatal("no breeze or golem")
	}
	var ticks int
	var shot bool
	var list []*world.Entity
	waitRegion(t, d, func(r *world.Region) bool {
		ticks++
		list = r.AppendEntities(list[:0])
		for _, e := range list {
			if _, ok := e.Owner().(*Projectile); ok {
				shot = true
			}
		}
		return shot || ticks > 300
	})
	if !shot {
		t.Fatal("the breeze never shot")
	}
}
