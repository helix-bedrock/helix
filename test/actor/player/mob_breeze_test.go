package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestBreezeShoots puts a breeze near an iron golem: it shoots wind charges at it, which it
// only does while its navigation is idle (is_navigating).
func TestBreezeShoots(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	var o, g *player.Mob
	w.Run(func(*world.Region) {
		o, _ = w.Host.SpawnMobEvent(w.Dim, entityname.Breeze, mgl32.Vec3{8.5, float32(y + 1), 8.5}, 0, "")
		g, _ = w.Host.SpawnMobEvent(w.Dim, entityname.IronGolem, mgl32.Vec3{8.5, float32(y + 1), 14.5}, 0, "")
	})
	if o == nil || g == nil {
		t.Fatal("no breeze or golem")
	}
	var ticks int
	var shot bool
	var list []*world.Entity
	w.Wait(t, func(r *world.Region) bool {
		ticks++
		list = r.AppendEntities(list[:0])
		for _, e := range list {
			if _, ok := e.Owner().(*player.Projectile); ok {
				shot = true
			}
		}
		return shot || ticks > 300
	})
	if !shot {
		t.Fatal("the breeze never shot")
	}
}
