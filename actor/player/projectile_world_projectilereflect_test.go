package player

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
)

// TestBreezeReflectsArrows flies an arrow into a breeze: it turns back at half its speed and
// the breeze is not hurt; a wind charge is not reflected.
func TestBreezeReflectsArrows(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	arrow, ok := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
	if !ok {
		t.Fatal("no arrow")
	}
	var fail string
	var o *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, "minecraft:breeze", mgl32.Vec3{8.5, float32(y + 1), 8.5}, 0, "")
	})
	if o == nil {
		t.Fatal("no breeze")
	}
	// Its components are read on its first tick.
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool { ticks++; return ticks > 5 })
	onRegion(d, func(*world.Region) {
		a := p.s.newProjectile(arrow, mgl32.Vec3{8.5, float32(y + 2), 4.5}, mgl32.Vec3{0, 0, 1}, 2, nil)
		switch v := a.vel; {
		case !a.reflectedBy(o):
			fail = "the breeze let an arrow hit"
		case a.vel[2] >= 0 || a.vel.Len() < 0.45*v.Len() || a.vel.Len() > 0.55*v.Len():
			fail = fmt.Sprintf("arrow flying %v reflected to %v", v, a.vel)
		case a.reflector != o:
			fail = "the arrow forgot who reflected it"
		}
		if _, _, _, _, ok := o.m.ReflectProjectile("minecraft:wind_charge_projectile"); ok && fail == "" {
			fail = "the breeze reflects wind charges"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
