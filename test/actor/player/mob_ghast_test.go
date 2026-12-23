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

// TestGhastShoots: a ghast with a target charges and shoots a fireball that hurts it.
func TestGhastShoots(t *testing.T) { ghastFireball(t, false) }

// TestGhastFireballDeflected: a fireball hit back at its ghast hurts the ghast.
func TestGhastFireballDeflected(t *testing.T) { ghastFireball(t, true) }

func ghastFireball(t *testing.T, deflect bool) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	*w.In.Flush = func() {} // no client to flush to
	w.HostIn.SetUpMobs()
	var o, g *player.Mob
	w.Run(func(*world.Region) {
		o, _ = w.Host.SpawnMobEvent(w.Dim, entityname.Ghast, mgl32.Vec3{8.5, float32(y + 8), 2.5}, 0, "")
		g, _ = w.Host.SpawnMobEvent(w.Dim, entityname.IronGolem, mgl32.Vec3{8.5, float32(y + 1), 14.5}, 0, "")
		if o != nil && g != nil {
			playertest.Mob(o).Brain.SetTarget(playertest.Mob(g).Brain.ID())
		}
	})
	if o == nil || g == nil {
		t.Fatal("no ghast or golem")
	}
	var ticks int
	var shot bool
	var full, ownFull float32
	var list []*world.Entity
	w.Wait(t, func(r *world.Region) bool {
		ticks++
		list = r.AppendEntities(list[:0])
		for _, e := range list {
			if pr, ok := e.Owner().(*player.Projectile); ok && pr.Spec().ID == entityname.Fireball {
				shot = true
			}
		}
		full, ownFull = g.Health(), o.Health()
		if !shot && ticks > 800 {
			t.Fatalf("the ghast never shot (target %v)", playertest.Mob(o).Brain.Target())
		}
		return shot
	})
	if deflect {
		full = ownFull
		var pr *player.Projectile
		w.Run(func(r *world.Region) {
			list = r.AppendEntities(list[:0])
			for _, e := range list {
				if q, ok := e.Owner().(*player.Projectile); ok && q.Spec().ID == entityname.Fireball {
					pr = q
					playertest.Projectile(q).Deflect(o.Entity().Position().Add(mgl32.Vec3{0, 2, 0}).Sub(e.Position()), w.Player)
				}
			}
		})
		if pr == nil {
			t.Fatal("no fireball to deflect")
		}
		g = o
	}
	var flying bool
	ticks = 0
	w.Wait(t, func(r *world.Region) bool {
		ticks++
		flying = false
		list = r.AppendEntities(list[:0])
		for _, e := range list {
			if pr, ok := e.Owner().(*player.Projectile); ok && pr.Spec().ID == entityname.Fireball {
				flying = true
			}
		}
		hurt := g.Health() < full || g.Dead()
		if !hurt && ticks > 200 {
			t.Fatalf("the fireball never hurt the golem (still flying %v) ghast %v hp %v dead %v", flying, o.Entity().Position(), o.Health(), o.Dead())
		}
		return hurt
	})
}
