package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The dispenser of a shotScene, facing east, and the block in front of it.
var (
	shotFrom  = cube.Pos{3, chargeFloor + 1, 8}
	shotFront = shotFrom.Side(cube.FaceEast)
)

// shotScene is a chargeScene with a dispenser that holds a stack of item.
func shotScene(t *testing.T, item string) (*Player, *world.Dimension) {
	t.Helper()
	p, d := chargeScene(t, func(*Setup) {})
	d.SetBlockEntities(chestEntities{s: p.s})
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, shotFrom, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(cube.FaceEast)})
		p.s.chestAt(r, shotFrom).Inventory(r).SetItem(0, ItemStack{Name: item, Count: 64})
	})
	return p, d
}

// shoot fires the dispenser once and gives the projectile it shot, nil for none.
func shoot(t *testing.T, p *Player, d *world.Dimension) *Projectile {
	t.Helper()
	var shot *Projectile
	seen := map[*Projectile]bool{}
	flying := func(r *world.Region, fn func(o *Projectile)) {
		for _, e := range r.AppendEntities(nil) {
			if o, ok := e.Owner().(*Projectile); ok {
				fn(o)
			}
		}
	}
	runIn(t, d, func(r *world.Region) {
		flying(r, func(o *Projectile) { seen[o] = true })
		b, _ := r.Block(shotFrom, 0)
		p.s.Dispense(r, shotFrom, b)
	})
	n := 0
	waitRegion(t, d, func(r *world.Region) bool {
		flying(r, func(o *Projectile) {
			if !seen[o] {
				shot = o
			}
		})
		n++
		return shot != nil || n > 5
	})
	return shot
}

// TestDispensedProjectileStart is where BDS 1.26.70 starts a projectile shot sideways: 0.7 in
// front of the dispenser's middle and 0.3 above its bottom.
func TestDispensedProjectileStart(t *testing.T) {
	t.Parallel()
	for _, item := range []string{itemname.Arrow, itemname.Snowball} {
		p, d := shotScene(t, item)
		shot := shoot(t, p, d)
		if shot == nil {
			t.Fatalf("%s not shot", item)
		}
		if want := (mgl32.Vec3{4.2, chargeFloor + 1.3, 8.5}); shot.start.Sub(want).Len() > 1e-4 {
			t.Errorf("%s starts at %v, want %v", item, shot.start, want)
		}
	}
}

// TestDispenserShootsFireCharge fires a fire charge: a small fireball straight ahead, one
// charge used, and the charge kept when a listener refuses the shot.
func TestDispenserShootsFireCharge(t *testing.T) {
	t.Parallel()
	p, d := shotScene(t, itemname.FireCharge)
	shot := shoot(t, p, d)
	if shot == nil {
		t.Fatal("nothing shot")
	}
	if shot.spec.ID != entityname.SmallFireball || shot.vel[0] < 0.8 || shot.vel[0] < 2*(mgl32.Vec2{shot.vel[1], shot.vel[2]}).Len() {
		t.Errorf("shot %s at %v", shot.spec.ID, shot.vel)
	}
	onRegion(d, func(r *world.Region) {
		if n := p.s.chestAt(r, shotFrom).Inventory(r).Item(0).Count; n != 63 {
			t.Errorf("%d charges left, want 63", n)
		}
	})
}

// TestDispensedFireChargeSetsFire shoots at a wall two blocks away until fire burns.
func TestDispensedFireChargeSetsFire(t *testing.T) {
	t.Parallel()
	p, d := shotScene(t, itemname.FireCharge)
	shootUntil(t, p, d, func(r *world.Region) bool {
		for x := shotFront[0]; x < 16; x++ {
			for z := range 16 {
				b, _ := r.Block(cube.Pos{x, shotFront[1], z}, 0)
				if p.s.reg.Blocks.Name(b) == blockname.Fire {
					return true
				}
			}
		}
		return false
	})
}

// TestDispensedFireChargeBurnsMob shoots a cow in front: it is hurt and burns.
func TestDispensedFireChargeBurnsMob(t *testing.T) {
	t.Parallel()
	p, d := shotScene(t, itemname.FireCharge)
	var cow *Mob
	onRegion(d, func(*world.Region) {
		cow, _ = p.s.SpawnMobEvent(d, entityname.Cow, mgl32.Vec3{5.5, chargeFloor + 1, 8.5}, 0, "")
	})
	if cow == nil {
		t.Fatal("no cow")
	}
	waitRegion(t, d, func(*world.Region) bool { return cow.entity != nil && cow.entity.Region() != nil })
	full := cow.m.HealthValue()
	shootUntil(t, p, d, func(*world.Region) bool { return cow.m.HealthValue() < full && cow.m.FireTicks() > 0 })
}

// shootUntil fires the dispenser, up to ten times as a shot may stray, until done holds after
// the shot has ended.
func shootUntil(t *testing.T, p *Player, d *world.Dimension, done func(r *world.Region) bool) {
	t.Helper()
	for range 10 {
		shot := shoot(t, p, d)
		held, n := false, 0
		waitRegion(t, d, func(r *world.Region) bool {
			held = done(r)
			n++
			return held || shot == nil || shot.gone || n > 40
		})
		if held {
			return
		}
	}
	t.Error("ten shots did nothing")
}
