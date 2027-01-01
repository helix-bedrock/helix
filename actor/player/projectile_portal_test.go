package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// endPortalFlight spawns a projectile near an end portal and runs its flight until it is gone,
// saying whether it was still there after its first move and whether it came out at the
// world spawn (teleported) instead of breaking.
func endPortalFlight(t *testing.T, id string, pos, vel mgl32.Vec3) (movedAlive, teleported bool) {
	t.Helper()
	p, d := meleeScene(t)
	p.s.end, p.s.overworld = d, d
	blocks, err := portal.NewBlocks(p.s.reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	p.s.portals = &portal.Portals{Blocks: blocks}
	p.s.level.Spawn = [3]int32{10, -1, 10}
	at := cube.Pos{4, -1, 4}
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, at, blockname.EndPortal, nil) })
	freeze(d)
	spec, ok := p.s.projectileSpec(id, "")
	if !ok {
		t.Fatalf("no projectile %s", id)
	}
	var o *Projectile
	onRegion(d, func(*world.Region) {
		o = p.s.newProjectile(spec, pos, mgl32.Vec3{1}, 1, nil)
		o.vel = vel
		o.add(d)
	})
	firstSeen := false
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool {
		ticks++
		if o.gone {
			if !firstSeen {
				firstSeen = true
				movedAlive = false
			}
			return true
		}
		if !firstSeen && o.entity.Position() != pos {
			firstSeen = true
			movedAlive = true
		}
		return ticks > 30
	})
	if !o.gone {
		return movedAlive, false
	}
	for i := 0; i < 5 && !teleported; i++ {
		onRegion(d, func(r *world.Region) {
			for _, e := range r.AppendEntitiesIn(nil, 9, 9, 12, 12) {
				if q, ok := e.Owner().(*Projectile); ok && q != o && q.spec.ID == id {
					teleported = true
				}
			}
		})
		if !teleported {
			waitTicks(t, d, 1)
		}
	}
	return movedAlive, teleported
}

// TestProjectileEndPortalOrder checks the order of the end portal touch and the hit on the
// portal's collision shape, measured on BDS 1.26.70 (helix#81): a projectile is checked for a
// portal before it moves, as BDS's entity inside step runs before its move. One whose box is
// already in the portal's touch box goes at once, before its move can hit the shape; one that
// moves into the touch box in a tick stays there until the next tick and then goes; one whose
// move meets the 0.25-tall portal shape breaks on it before the next check, unless its box is
// at least at the top of the shape and no more than 0.05 above it.
func TestProjectileEndPortalOrder(t *testing.T) {
	t.Parallel()
	// The portal is at y -1; its collision shape goes up to -0.75 and its touch reaches to
	// -0.70 (0.05 above the shape).
	for _, c := range []struct {
		name string
		id   string
		pos  mgl32.Vec3
		vel  mgl32.Vec3
		// movedAlive is true for a shot that is still flying after the tick that moved it in.
		wantMovedAlive bool
		wantTeleport   bool
	}{
		{"inside cell moves before collide", nameSnowball, mgl32.Vec3{4.5, -0.80, 4.5}, mgl32.Vec3{3, 0, 0}, false, true},
		{"enters cell above shape", nameSnowball, mgl32.Vec3{3.5, -0.745, 4.5}, mgl32.Vec3{0.5, 0, 0}, true, true},
		{"hits shape side below reach", nameSnowball, mgl32.Vec3{3.5, -0.80, 4.5}, mgl32.Vec3{0.5, 0, 0}, false, false},
		{"hits shape side at its top", nameSnowball, mgl32.Vec3{3.5, -0.75, 4.5}, mgl32.Vec3{0.5, 0, 0}, false, false},
		{"falls into reach above shape", nameSnowball, mgl32.Vec3{4.5, -0.65, 4.5}, mgl32.Vec3{0, 0, 0}, true, true},
		{"splash potion inside cell", nameSplashPotion, mgl32.Vec3{4.5, -0.80, 4.5}, mgl32.Vec3{0.5, 0, 0}, false, true},
		{"ender pearl enters above shape", nameEnderPearl, mgl32.Vec3{3.5, -0.745, 4.5}, mgl32.Vec3{0.5, 0, 0}, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			movedAlive, teleported := endPortalFlight(t, c.id, c.pos, c.vel)
			if teleported != c.wantTeleport || movedAlive != c.wantMovedAlive {
				t.Errorf("moved alive %v, teleported %v, want %v, %v", movedAlive, teleported, c.wantMovedAlive, c.wantTeleport)
			}
		})
	}
}
