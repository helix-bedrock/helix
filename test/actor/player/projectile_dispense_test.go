package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// The dispenser of a shotScene, facing east, and the block in front of it.
var (
	shotFrom  = cube.Pos{3, playertest.FloorY + 1, 8}
	shotFront = shotFrom.Side(cube.FaceEast)
)

// shotScene is a chargeScene with a dispenser that holds a stack of item.
func shotScene(t *testing.T, item string) *playertest.World {
	t.Helper()
	w := chargeScene(t, nil)
	w.Run(func(r *world.Region) {
		w.Set(t, r, shotFrom, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(cube.FaceEast)})
		w.Host.ChestAt(r, shotFrom).Inventory(r).SetItem(0, player.ItemStack{Name: item, Count: 64})
	})
	return w
}

// shoot fires the dispenser once and gives the projectile it shot, nil for none.
func shoot(t *testing.T, w *playertest.World) *player.Projectile {
	t.Helper()
	var shot *player.Projectile
	w.Freeze() // a wind charge shot down bursts within a few ticks: a slow machine must not look too late
	seen := map[*player.Projectile]bool{}
	flying := func(r *world.Region, fn func(o *player.Projectile)) {
		for _, e := range r.AppendEntities(nil) {
			if o, ok := e.Owner().(*player.Projectile); ok {
				fn(o)
			}
		}
	}
	w.Run(func(r *world.Region) {
		flying(r, func(o *player.Projectile) { seen[o] = true })
		b, _ := r.Block(shotFrom, 0)
		w.Host.Dispense(r, shotFrom, b)
	})
	n := 0
	w.Wait(t, func(r *world.Region) bool {
		flying(r, func(o *player.Projectile) {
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
	for _, item := range []string{itemname.Arrow, itemname.Snowball, itemname.Trident} {
		w := shotScene(t, item)
		shot := shoot(t, w)
		if shot == nil {
			t.Fatalf("%s not shot", item)
		}
		w.Run(func(*world.Region) {
			if want := (mgl32.Vec3{4.2, playertest.FloorY + 1.3, 8.5}); playertest.Projectile(shot).Start().Sub(want).Len() > 1e-4 {
				t.Errorf("%s starts at %v, want %v", item, playertest.Projectile(shot).Start(), want)
			}
		})
	}
}

// TestDispensedProjectileStartVertical is where BDS 1.26.70 starts a projectile shot up or down:
// 0.7 above or below the dispenser's middle, less 0.2, so 1.0 above its bottom or 0.4 below it.
func TestDispensedProjectileStartVertical(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		face cube.Face
		y    float32
	}{{cube.FaceUp, 1}, {cube.FaceDown, -0.4}} {
		for _, item := range []string{itemname.Snowball, itemname.WindCharge} {
			w := shotScene(t, item)
			w.Run(func(r *world.Region) {
				w.Set(t, r, shotFrom, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(c.face)})
				w.Host.ChestAt(r, shotFrom).Inventory(r).SetItem(0, player.ItemStack{Name: item, Count: 64})
			})
			shot := shoot(t, w)
			if shot == nil {
				t.Fatalf("%s not shot", item)
			}
			w.Run(func(*world.Region) {
				if want := (mgl32.Vec3{3.5, playertest.FloorY + 1 + c.y, 8.5}); playertest.Projectile(shot).Start().Sub(want).Len() > 1e-4 {
					t.Errorf("%s facing %v starts at %v, want %v", item, c.face, playertest.Projectile(shot).Start(), want)
				}
			})
		}
	}
}

// TestDispensedProjectileClick is which projectiles a dispenser of BDS 1.26.70 clicks for, at its
// mouth, besides the launch sound.
func TestDispensedProjectileClick(t *testing.T) {
	t.Parallel()
	for item, want := range map[string]int{itemname.Arrow: 1, itemname.Trident: 1, itemname.WindCharge: 1, itemname.Snowball: 0} {
		w := shotScene(t, item)
		log := &regiontest.PacketLog{}
		watcher := w.Dim.AddViewer(log.Add, func() {})
		t.Cleanup(watcher.Close)
		watcher.Move(mcdb.ChunkPos{}, 2)
		regiontest.WaitZone(t, watcher)
		if shoot(t, w) == nil {
			t.Fatalf("%s not shot", item)
		}
		clicks := 0
		for _, s := range regiontest.Sent[*packet.LevelSoundEvent](log) {
			if s.SoundType == packet.SoundEventBlockClick {
				clicks++
				if at := (mgl32.Vec3{4.2, playertest.FloorY + 1.3, 8.5}); s.Position.Sub(at).Len() > 1e-4 {
					t.Errorf("%s clicks at %v, want %v", item, s.Position, at)
				}
			}
		}
		if clicks != want {
			t.Errorf("%s: %d clicks, want %d", item, clicks, want)
		}
	}
}

// TestDispensedBurningArrowLightsTNT shoots an arrow at TNT: burning it lights it, cold it does
// not, as measured on BDS 1.26.70.
func TestDispensedBurningArrowLightsTNT(t *testing.T) {
	t.Parallel()
	for _, burning := range []bool{true, false} {
		w := chargeScene(t, func(s *player.Setup) {
			if err := player.OnProjectileLaunch(s, func(e *player.ProjectileLaunchEvent) {
				if burning {
					*playertest.Projectile(e.Projectile).FireTicks = 100
				}
			}, player.Normal); err != nil {
				t.Fatal(err)
			}
		})
		// Every aim hits a wall of TNT this near.
		var wall []cube.Pos
		for y := range 3 {
			for z := -1; z <= 1; z++ {
				wall = append(wall, shotFront.Add(cube.Pos{1, y, z}))
			}
		}
		w.Run(func(r *world.Region) {
			w.Set(t, r, shotFrom, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(cube.FaceEast)})
			w.Host.ChestAt(r, shotFrom).Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Arrow, Count: 1})
			for _, at := range wall {
				w.Set(t, r, at, blockname.Tnt, nil)
			}
		})
		if shoot(t, w) == nil {
			t.Fatal("no arrow shot")
		}
		lit, n := false, 0
		w.Wait(t, func(r *world.Region) bool {
			for _, at := range wall {
				b, _ := r.Block(at, 0)
				lit = lit || w.Blocks.Name(b) != blockname.Tnt
			}
			n++
			return lit || n > 40
		})
		if lit != burning {
			t.Errorf("burning %v: lit %v", burning, lit)
		}
	}
}

// TestDispenserShootsFireCharge fires a fire charge: a small fireball straight ahead, one
// charge used, and the charge kept when a listener refuses the shot.
func TestDispenserShootsFireCharge(t *testing.T) {
	t.Parallel()
	w := shotScene(t, itemname.FireCharge)
	shot := shoot(t, w)
	if shot == nil {
		t.Fatal("nothing shot")
	}
	w.Run(func(r *world.Region) {
		if shot.Spec().ID != entityname.SmallFireball || shot.Velocity()[0] < 0.8 || shot.Velocity()[0] < 2*(mgl32.Vec2{shot.Velocity()[1], shot.Velocity()[2]}).Len() {
			t.Errorf("shot %s at %v", shot.Spec().ID, shot.Velocity())
		}
		if n := w.Host.ChestAt(r, shotFrom).Inventory(r).Item(0).Count; n != 63 {
			t.Errorf("%d charges left, want 63", n)
		}
	})
}

// TestDispensedFireChargeSetsFire shoots at a wall two blocks away until fire burns.
func TestDispensedFireChargeSetsFire(t *testing.T) {
	t.Parallel()
	w := shotScene(t, itemname.FireCharge)
	// Without the wall only a shot that strays down to the floor lands in the scene.
	w.Run(func(r *world.Region) {
		for y := range 3 {
			for z := -2; z <= 2; z++ {
				w.Set(t, r, shotFront.Add(cube.Pos{2, y, z}), blockname.Stone, nil)
			}
		}
	})
	shootUntil(t, w, func(r *world.Region) bool {
		for x := shotFront[0]; x < 16; x++ {
			for z := range 16 {
				b, _ := r.Block(cube.Pos{x, shotFront[1], z}, 0)
				if w.Blocks.Name(b) == blockname.Fire {
					return true
				}
			}
		}
		return false
	})
}

// TestDispensedFireChargeBurnsMob shoots a penned cow in front: it is hurt and burns.
func TestDispensedFireChargeBurnsMob(t *testing.T) {
	t.Parallel()
	w := shotScene(t, itemname.FireCharge)
	var cow *player.Mob
	w.Run(func(r *world.Region) {
		// A pen open to the dispenser only, or the cow may walk off before a shot hits it.
		for _, side := range []cube.Pos{{5, 0, 7}, {5, 0, 9}, {6, 0, 8}, {4, 0, 7}, {4, 0, 9}} {
			for up := 1; up <= 2; up++ {
				w.Set(t, r, cube.Pos{side[0], playertest.FloorY + up, side[2]}, blockname.Glass, nil)
			}
		}
		cow, _ = w.Host.SpawnMobEvent(w.Dim, entityname.Cow, mgl32.Vec3{5.5, playertest.FloorY + 1, 8.5}, 0, "")
	})
	if cow == nil {
		t.Fatal("no cow")
	}
	w.Wait(t, func(*world.Region) bool { return cow.Entity() != nil && cow.Entity().Region() != nil })
	var full float32
	w.Run(func(*world.Region) { full = playertest.Mob(cow).Brain.HealthValue() })
	shootUntil(t, w, func(*world.Region) bool {
		return playertest.Mob(cow).Brain.HealthValue() < full && playertest.Mob(cow).Brain.FireTicks() > 0
	})
}

// shootUntil fires the dispenser, up to ten times as a shot may stray, until done holds after
// the shot has ended.
func shootUntil(t *testing.T, w *playertest.World, done func(r *world.Region) bool) {
	t.Helper()
	for range 10 {
		shot := shoot(t, w)
		held, n := false, 0
		w.Wait(t, func(r *world.Region) bool {
			held = done(r)
			n++
			return held || shot == nil || playertest.Projectile(shot).Gone() || n > 40
		})
		if held {
			return
		}
	}
	t.Error("ten shots did nothing")
}

// TestDispensedFireChargeLights shoots at the blocks a burning projectile lights. Against the
// dispenser a campfire, a candle and a candle cake light as the fireball starts inside them,
// and TNT does not, as the fireball does not burn yet; TNT further away does.
func TestDispensedFireChargeLights(t *testing.T) {
	t.Parallel()
	out, unlit := map[string]any{statename.Extinguished: uint8(1)}, map[string]any{statename.Lit: uint8(0), statename.Candles: int32(3)}
	for _, c := range []struct {
		name   string
		block  string
		states map[string]any
		at     cube.Pos
		lights bool
	}{
		{"campfire", blockname.Campfire, out, shotFront, true},
		{"soul campfire", blockname.SoulCampfire, out, shotFront, true},
		{"candles", blockname.Candle, unlit, shotFront, true},
		{"candle cake", blockname.CandleCake, map[string]any{statename.Lit: uint8(0)}, shotFront, true},
		{"tnt", blockname.Tnt, nil, shotFront, false},
		{"far tnt", blockname.Tnt, nil, shotFront.Add(cube.Pos{2, 0, 0}), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := shotScene(t, itemname.FireCharge)
			w.Freeze()
			var before uint32
			w.Run(func(r *world.Region) {
				w.Set(t, r, c.at, c.block, c.states)
				before, _ = r.Block(c.at, 0)
			})
			changed := func(r *world.Region) bool {
				b, _ := r.Block(c.at, 0)
				return b != before
			}
			if c.lights {
				shootUntil(t, w, changed)
				return
			}
			shot := shoot(t, w)
			w.Wait(t, func(*world.Region) bool { return shot == nil || playertest.Projectile(shot).Gone() })
			w.Run(func(r *world.Region) {
				if shot == nil || changed(r) {
					t.Errorf("shot %v, block changed %v", shot != nil, changed(r))
				}
			})
		})
	}
}

// TestFireChargeLeavesFarCampfire shoots a campfire from a block away: the fireball stops at
// its side, so fire is set there and the campfire stays out.
func TestFireChargeLeavesFarCampfire(t *testing.T) {
	t.Parallel()
	w := shotScene(t, itemname.FireCharge)
	at := shotFront.Add(cube.Pos{1, 0, 0})
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Campfire, map[string]any{statename.Extinguished: uint8(1)})
	})
	shot := &player.Projectile{}
	w.Run(func(r *world.Region) {
		spec, _ := w.HostIn.ProjectileSpec(entityname.SmallFireball, "")
		spec.UncertaintyBase = 0
		shot = w.Host.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{4.2, playertest.FloorY + 1.3, 8.5}, mgl32.Vec3{1, 0, 0}, spec.Power, nil)
	})
	w.Wait(t, func(*world.Region) bool { return playertest.Projectile(shot).Gone() })
	w.Run(func(r *world.Region) {
		b, _ := r.Block(at, 0)
		if v, _ := w.Blocks.States(b)[statename.Extinguished].(uint8); v != 1 {
			t.Error("the campfire was lit")
		}
		if b, _ = r.Block(shotFront, 0); w.Blocks.Name(b) != blockname.Fire {
			t.Errorf("%s beside the campfire", w.Blocks.Name(b))
		}
	})
}
