package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// TestRocketSaved is as measured on BDS 1.26.70: a rocket in flight is saved with its age and
// lifetime and read back flying on, exploding once its age passes its lifetime, the age counted
// across the save. One saved with an age past its lifetime explodes on its first tick.
func TestRocketSaved(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	onRegion(d, func(r *world.Region) {
		for _, c := range []struct {
			age, ticks int32
		}{{3, 0}, {summonedRocketLife + 5, 1}} {
			f := &FireworkRocket{s: p.s, dir: mgl32.Vec3{0, projectile.RocketRise, 0}, lifetime: summonedRocketLife}
			f.launch(r.Dimension(), mgl32.Vec3{8.5, 95, 8.5})
			f.age = c.age
			saved, ok := f.saveEntity(f.entity)
			if !ok {
				t.Fatal("not saved")
			}
			id := p.s.newUniqueID()
			if !p.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: id, Data: saved.Data}) {
				t.Fatal("not loaded")
			}
			back, _ := p.s.entityByID(r, behavior.ID(id)).(*FireworkRocket)
			if back == nil {
				t.Fatal("the loaded rocket is not there")
			}
			want := c.ticks
			if want == 0 {
				want = summonedRocketLife - c.age + 1
			}
			n := int32(0)
			for ; !back.gone && n < 2*summonedRocketLife; n++ {
				back.tick(back.entity)
			}
			if n != want || back.lifetime != summonedRocketLife {
				t.Errorf("age %d: exploded after %d ticks with lifetime %d, want %d and %d", c.age, n, back.lifetime, want, summonedRocketLife)
			}
		}
	})
}
