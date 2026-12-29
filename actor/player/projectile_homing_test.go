package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// TestBulletAimsAtPose checks that a shulker's bullet, the one projectile whose definition says it
// homes, aims at the box the player it hunts has in its pose.
func TestBulletAimsAtPose(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	freeze(d)
	p.s.setUpMobs()
	spec, ok := p.s.projectileSpec(entityname.ShulkerBullet, "")
	if arrow, _ := p.s.projectileSpec(nameArrow, ""); !ok || !spec.Homing || arrow.Homing {
		t.Fatalf("bullet homes: %v, arrow homes: %v", spec.Homing, arrow.Homing)
	}
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: 2, RuntimeID: p.s.runtimeIDs.Add(1), Pos: positionAt(mgl32.Vec3{4, float32(y + 1), 5}), Owner: p})
	d.Add(p.entity)
	var o *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, entityname.Shulker, mgl32.Vec3{8.5, float32(y + 1), 8.5}, 0, "")
	})
	if o == nil {
		t.Fatal("no shulker")
	}
	onRegion(d, func(r *world.Region) {
		o.m.SetTarget(behavior.ID(p.entity.UniqueID()))
		bullet := p.s.newProjectile(spec, mgl32.Vec3{8.5, float32(y + 2), 8.5}, mgl32.Vec3{0, 1, 0}, spec.Power, nil)
		bullet.shooter = o
		if bullet.flags()&(1<<protocol.EntityDataFlagHasCollision) != 0 {
			t.Error("a bullet shows the collision its definition turns off")
		}
		for _, c := range []struct {
			flags  uint8
			height float32
		}{{0, 1.8}, {1 << MoveSneaking, 1.49}, {1 << MoveSwimming, 0.6}} {
			p.move.flags = c.flags
			g, ok := bullet.homeTarget(r)
			if !ok || g.pos != p.entity.Position() || g.w != 0.6 || g.h != c.height {
				t.Errorf("flags %b: aims at %+v (%v), want %v 0.6 by %v", c.flags, g, ok, p.entity.Position(), c.height)
			}
		}
	})
}
