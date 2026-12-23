package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
)

// TestGhastShoots: a ghast with a target charges and shoots a fireball that hurts it.
func TestGhastShoots(t *testing.T) { ghastFireball(t, false) }

// TestGhastFireballDeflected: a fireball hit back at its ghast hurts the ghast.
func TestGhastFireballDeflected(t *testing.T) { ghastFireball(t, true) }

func ghastFireball(t *testing.T, deflect bool) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.flush = func() {} // no client to flush to
	p.s.setUpMobs()
	var o, g *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, "minecraft:ghast", mgl32.Vec3{8.5, float32(y + 8), 2.5}, 0, "")
		g, _ = p.s.SpawnMobEvent(d, "minecraft:iron_golem", mgl32.Vec3{8.5, float32(y + 1), 14.5}, 0, "")
		if o != nil && g != nil {
			o.m.SetTarget(g.m.ID())
		}
	})
	if o == nil || g == nil {
		t.Fatal("no ghast or golem")
	}
	var ticks int
	var shot bool
	var full, ownFull float32
	var list []*world.Entity
	waitRegion(t, d, func(r *world.Region) bool {
		ticks++
		list = r.AppendEntities(list[:0])
		for _, e := range list {
			if pr, ok := e.Owner().(*Projectile); ok && pr.spec.ID == "minecraft:fireball" {
				shot = true
			}
		}
		full, ownFull = g.Health(), o.Health()
		if !shot && ticks > 800 {
			t.Fatalf("the ghast never shot (target %v)", o.m.Target())
		}
		return shot
	})
	if deflect {
		full = ownFull
		var pr *Projectile
		onRegion(d, func(r *world.Region) {
			list = r.AppendEntities(list[:0])
			for _, e := range list {
				if q, ok := e.Owner().(*Projectile); ok && q.spec.ID == "minecraft:fireball" {
					pr = q
					q.deflect(o.entity.Position().Add(mgl32.Vec3{0, 2, 0}).Sub(e.Position()), p)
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
	waitRegion(t, d, func(r *world.Region) bool {
		ticks++
		flying = false
		list = r.AppendEntities(list[:0])
		for _, e := range list {
			if pr, ok := e.Owner().(*Projectile); ok && pr.spec.ID == "minecraft:fireball" {
				flying = true
			}
		}
		hurt := g.Health() < full || g.Dead()
		if !hurt && ticks > 200 {
			t.Fatalf("the fireball never hurt the golem (still flying %v) ghast %v hp %v dead %v", flying, o.entity.Position(), o.Health(), o.Dead())
		}
		return hurt
	})
}
