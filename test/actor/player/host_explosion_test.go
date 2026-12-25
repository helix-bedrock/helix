package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// blastWorld is a flat world with TNT's game rules on.
func blastWorld(t *testing.T) *playertest.World {
	t.Helper()
	w := playertest.Open(t, player.Start{})
	letBlast(t, w)
	return w
}

// letBlast turns TNT's game rules on and keeps the land around the player.
func letBlast(t *testing.T, w *playertest.World) {
	t.Helper()
	w.HostIn.Rules().TNTExplodes = true
	t.Cleanup(w.Dim.KeepLoaded(world.Radius(0, 0, 3), true).Release)
}

// tntPower is how strong TNT is.
var tntPower = circuit.DefaultConfig().TNT.Power

// TestTNTBreaksBlocksAndLightsTNT explodes a TNT's worth over stone, beside obsidian and more TNT.
func TestTNTBreaksBlocksAndLightsTNT(t *testing.T) {
	t.Parallel()
	w := blastWorld(t)
	blocks := w.Blocks
	air := blocks.Air()
	block := func(name string) uint32 {
		id, ok := blocks.Block(name)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		return id
	}
	var y int
	w.Run(func(r *world.Region) {
		y = regiontest.Surface(r, air, 8, 8)
		for x := 4; x <= 12; x++ {
			for z := 4; z <= 12; z++ {
				r.SetBlock(cube.Pos{x, y, z}, 0, block(blockname.Stone))
			}
		}
		r.SetBlock(cube.Pos{8, y + 1, 10}, 0, block(blockname.Tnt))
		r.SetBlock(cube.Pos{8, y + 1, 6}, 0, block(blockname.Obsidian))
		x := player.NewExplosion(mgl32.Vec3{8.5, float32(y) + 1, 8.5}, tntPower)
		if !w.Host.Explode(r, x) {
			t.Error("explosion did nothing")
		}
	})
	var lit bool
	w.Run(func(r *world.Region) {
		if b, _ := r.Block(cube.Pos{8, y, 8}, 0); b != air {
			t.Errorf("stone under the blast is %s", blocks.Name(b))
		}
		if b, _ := r.Block(cube.Pos{8, y + 1, 6}, 0); blocks.Name(b) != blockname.Obsidian {
			t.Errorf("obsidian became %s", blocks.Name(b))
		}
		if b, _ := r.Block(cube.Pos{8, y + 1, 10}, 0); b != air {
			t.Errorf("TNT in the blast is %s", blocks.Name(b))
		}
		for _, e := range r.AppendEntitiesIn(nil, 0, 0, 16, 16) {
			if _, ok := e.Owner().(*player.PrimedTNT); ok {
				lit = true
			}
		}
	})
	if !lit {
		t.Error("TNT in the blast was not lit")
	}
}

// TestPrimedTNTExplodesOnFuse lights TNT with a short fuse: it explodes and is gone.
func TestPrimedTNTExplodesOnFuse(t *testing.T) {
	t.Parallel()
	w := blastWorld(t)
	air := w.Blocks.Air()
	var y int
	var tnt *player.PrimedTNT
	w.Run(func(r *world.Region) {
		y = regiontest.Surface(r, air, 8, 8)
		tnt = w.Host.SpawnTNT(w.Dim, mgl32.Vec3{8.5, float32(y), 8.5}, 3, nil)
	})
	w.Wait(t, func(r *world.Region) bool {
		b, _ := r.Block(cube.Pos{8, y - 1, 8}, 0)
		return tnt.Entity().Removed() && b == air
	})
}

// TestBlastDestroysItemsButNotNetherStars explodes TNT between dirt and a nether star.
func TestBlastDestroysItemsButNotNetherStars(t *testing.T) {
	t.Parallel()
	w := blastWorld(t)
	air := w.Blocks.Air()
	var star, dirt *player.ItemActor
	w.Run(func(r *world.Region) {
		y := float32(regiontest.Surface(r, air, 8, 8))
		star = w.Host.SpawnItem(w.Dim, player.ItemStack{Name: itemname.NetherStar, Count: 1}, mgl32.Vec3{9, y + 0.2, 8.5}, mgl32.Vec3{})
		dirt = w.Host.SpawnItem(w.Dim, player.ItemStack{Name: blockname.Dirt, Count: 1}, mgl32.Vec3{8, y + 0.2, 8.5}, mgl32.Vec3{})
	})
	w.Run(func(r *world.Region) {
		x := player.NewExplosion(star.Entity().Position().Sub(mgl32.Vec3{0.5, 0, 0}), tntPower)
		x.BreaksBlocks = false
		w.Host.Explode(r, x)
	})
	w.Run(func(*world.Region) {
		if star.Entity().Removed() {
			t.Error("the nether star was destroyed")
		}
		if !dirt.Entity().Removed() {
			t.Error("the dirt survived")
		}
	})
}

// TestRayBlockedByBlock puts a stone between two places.
func TestRayBlockedByBlock(t *testing.T) {
	t.Parallel()
	w := blastWorld(t)
	blocks := w.Blocks
	stone, _ := blocks.Block(blockname.Stone)
	w.Run(func(r *world.Region) {
		y := regiontest.Surface(r, blocks.Air(), 8, 8) + 2
		from, to := mgl32.Vec3{6.5, float32(y) + 0.5, 8.5}, mgl32.Vec3{10.5, float32(y) + 0.5, 8.5}
		if w.HostIn.RayBlocked(r, from, to) {
			t.Error("air blocked a ray")
		}
		r.SetBlock(cube.Pos{8, y, 8}, 0, stone)
		if !w.HostIn.RayBlocked(r, from, to) {
			t.Error("stone did not block a ray")
		}
		lo, hi := mgl32.Vec3{5.7, float32(y), 8.2}, mgl32.Vec3{6.3, float32(y) + 1.8, 8.8}
		if e := w.HostIn.Exposure(r, to, lo, hi); e >= 1 {
			t.Errorf("exposure behind stone is %v", e)
		}
	})
}

// TestExplosionHitAndCause checks a hit listener can spare entities, Keep spares blocks,
// and lit TNT knows the block it came from.
func TestExplosionHitAndCause(t *testing.T) {
	t.Parallel()
	keep := cube.Pos{8, 0, 8}
	var lit *player.Explosion
	w := playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		if err := player.OnExplosionHit(s, func(e *player.ExplosionHitEvent) {
			if e.Player == nil {
				e.Cancel()
			}
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
		if err := player.OnExplosion(s, func(e *player.ExplosionEvent) {
			e.Keep(keep)
			lit = e.Explosion
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	}})
	letBlast(t, w)
	blocks := w.Blocks
	air := blocks.Air()
	stone, _ := blocks.Block(blockname.Stone)
	tntID, _ := blocks.Block(blockname.Tnt)
	var dirt *player.ItemActor
	w.Run(func(r *world.Region) {
		y := regiontest.Surface(r, air, 8, 8)
		keep[1] = y
		r.SetBlock(keep, 0, stone)
		dirt = w.Host.SpawnItem(w.Dim, player.ItemStack{Name: blockname.Dirt, Count: 1}, mgl32.Vec3{8, float32(y) + 1.2, 8.5}, mgl32.Vec3{})
		w.Host.Explode(r, player.NewExplosion(mgl32.Vec3{8.5, float32(y) + 1, 8.5}, tntPower))
	})
	w.Run(func(r *world.Region) {
		if b, _ := r.Block(keep, 0); b != stone {
			t.Errorf("kept block is %s", blocks.Name(b))
		}
		at := cube.Pos{3, keep[1] + 1, 3}
		r.SetBlock(at, 0, tntID)
		w.Host.PrimeBlock(r, at, nil)
		if dirt.Entity().Removed() {
			t.Error("the hit listener did not spare the item")
		}
		lit = nil
	})
	// The lit TNT goes off on its fuse.
	w.Wait(t, func(*world.Region) bool { return lit != nil })
	if x := lit; x.Kind != player.ExplosionTNT || !x.FromBlock || x.BlockPos != (cube.Pos{3, keep[1] + 1, 3}) {
		t.Errorf("lit TNT's explosion %+v", x)
	}
}

// TestTNTGoesOffWhereItsMoveBegan lets lit TNT fall beside older and younger TNT. As measured on BDS
// 1.26.70, it goes off where the tick's move began, not where it ended, and what it pushes, older or
// younger, first moves by it a tick later.
func TestTNTGoesOffWhereItsMoveBegan(t *testing.T) {
	t.Parallel()
	const (
		fuse, longFuse = 40, 200
		beside         = 3
		// slack is for the rounding of float32.
		slack = 1e-3
	)
	var blast *player.Explosion
	w := playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		if err := player.OnExplosion(s, func(e *player.ExplosionEvent) { blast = e.Explosion }, player.Normal); err != nil {
			t.Fatal(err)
		}
	}})
	letBlast(t, w)
	w.Freeze()
	at := mgl32.Vec3{8.5, 200, 8.5}
	older := w.Host.SpawnTNT(w.Dim, at.Add(mgl32.Vec3{beside, 0, 0}), longFuse, nil)
	tnt := w.Host.SpawnTNT(w.Dim, at, fuse, nil)
	younger := w.Host.SpawnTNT(w.Dim, at.Sub(mgl32.Vec3{beside, 0, 0}), longFuse, nil)
	near := []*player.PrimedTNT{older, younger}
	var last mgl32.Vec3
	// x and step are where the two are and how far they moved, sideways.
	var x, step [2]float32
	look := func(blown int) {
		for i, n := range near {
			now := n.Entity().Position()[0]
			was := step[i]
			step[i], x[i] = now-x[i], now
			switch pushed := mgl32.Abs(step[i]-was) > 0.1; {
			case blown == 0 && pushed:
				t.Errorf("TNT %d moved %v by the blast in the tick of the blast", i, step[i])
			case blown == 1 && !pushed:
				t.Errorf("TNT %d moved %v in the tick after the blast, %v before", i, step[i], was)
			}
		}
	}
	w.Run(func(*world.Region) {
		last = tnt.Entity().Position()
		for i, n := range near {
			x[i] = n.Entity().Position()[0]
		}
	})
	for range fuse + 5 {
		w.WaitTicks(t, 1)
		done := false
		w.Run(func(*world.Region) {
			if done = blast != nil; done {
				look(0)
				return
			}
			look(-1)
			last = tnt.Entity().Position()
		})
		if done {
			break
		}
	}
	if blast == nil {
		t.Fatal("it did not go off")
	}
	if blast.SourceAt == nil || blast.SourceAt.Sub(last).Len() > slack || mgl32.Abs(blast.Pos[1]-last[1]) > player.TNTHalfSize {
		t.Errorf("it went off at %v (middle %v), its last move began at %v", blast.Pos, blast.SourceAt, last)
	}
	w.WaitTicks(t, 1)
	w.Run(func(*world.Region) { look(1) })
}

// TestBlastTakesOrbs sets TNT off beside an experience orb, which it destroys as on BDS.
func TestBlastTakesOrbs(t *testing.T) {
	t.Parallel()
	w := blastWorld(t)
	at := mgl32.Vec3{8.5, 200, 8.5}
	orbs := func(r *world.Region) (n int) {
		for _, e := range r.AppendEntitiesIn(nil, 4, 4, 12, 12) {
			if _, ok := e.Owner().(*player.XPOrb); ok {
				n++
			}
		}
		return n
	}
	tnt := w.Host.SpawnTNT(w.Dim, at, 80, nil)
	w.Run(func(r *world.Region) { w.Host.SpawnExperience(r, at.Add(mgl32.Vec3{2, 0, 0}), 1) })
	w.Run(func(r *world.Region) {
		if n := orbs(r); n != 1 {
			t.Fatalf("%d orbs before the blast, want 1", n)
		}
		x := player.NewExplosion(at, tntPower)
		x.Source, x.Cause = tnt.Entity(), player.DamageEntityExplosion
		w.Host.Explode(r, x)
	})
	w.Run(func(r *world.Region) {
		if n := orbs(r); n != 0 {
			t.Errorf("%d orbs left after the blast", n)
		}
	})
}

// TestBlastKnocksMobsBack sets TNT off beside a polar bear and a horse. Measured on BDS 1.26.70: the
// blast's push goes through their eyes, on top of the knockback of a hit (0.4 away and 0.4 up).
func TestBlastKnocksMobsBack(t *testing.T) {
	t.Parallel()
	const slack = 0.002
	// growUp makes the mob an adult, which its spawn otherwise leaves to chance.
	const growUp = "minecraft:ageable_grow_up"
	// blastUp is where TNT goes off above the floor it stands on.
	const blastUp = 0.06125
	for _, c := range []struct {
		mob            string
		dist, away, up float32
	}{{entityname.PolarBear, 3.8279, 0.9775, 0.5808}, {entityname.Horse, 5.1091, 0.8305, 0.5162}} {
		w := playertest.OpenFloor(t)
		letBlast(t, w)
		w.Freeze()
		feet := mgl32.Vec3{8.5, 200, 8.5}
		var mob *player.Mob
		w.Run(func(r *world.Region) {
			mob, _ = w.Host.SpawnMobEvent(r, c.mob, feet.Add(mgl32.Vec3{c.dist, 0, 0}), 0, growUp)
		})
		w.Run(func(r *world.Region) {
			// In the tick of the blast, before the TNT hops, and from where the mob is by now.
			feet = mob.Entity().Position().Sub(mgl32.Vec3{c.dist, 0, 0})
			tnt := w.Host.SpawnTNT(r, feet, 80, nil)
			x := player.NewExplosion(feet.Add(mgl32.Vec3{0, blastUp, 0}), tntPower)
			x.Source, x.Cause = tnt.Entity(), player.DamageEntityExplosion
			w.Host.Explode(r, x)
			v := playertest.Mob(mob).Brain.Velocity()
			if mgl32.Abs(v.X-c.away) > slack || mgl32.Abs(v.Y-c.up) > slack {
				t.Errorf("%s: the blast gives it a speed of %.4f away and %.4f up, want %.4f and %.4f", c.mob, v.X, v.Y, c.away, c.up)
			}
		})
	}
}

// TestCartBlastOnlyPushes sets a TNT cart off 5 blocks from a cow. Measured on BDS 1.26.70: the cow gets
// the blast's push alone, without the knockback of a hit.
func TestCartBlastOnlyPushes(t *testing.T) {
	t.Parallel()
	const (
		cartPower, slack = 3, 0.002
		dist, away, up   = 5, 0.2333, 0.0546
	)
	w := playertest.OpenFloor(t)
	letBlast(t, w)
	w.Freeze()
	var cow *player.Mob
	w.Run(func(r *world.Region) {
		cow, _ = w.Host.SpawnMobEvent(r, entityname.Cow, mgl32.Vec3{8.5 + dist, 200, 8.5}, 0, "minecraft:ageable_grow_up")
	})
	w.Run(func(r *world.Region) {
		feet := cow.Entity().Position().Sub(mgl32.Vec3{dist, 0, 0})
		middle := feet.Add(mgl32.Vec3{0, vehicle.CartOffset, 0})
		cart := w.Host.SpawnMinecart(r, entityname.TntMinecart, middle)
		x := player.NewExplosion(feet, cartPower)
		x.Source, x.SourceAt, x.Cause, x.Kind = cart.Entity(), &middle, player.DamageEntityExplosion, player.ExplosionTNTMinecart
		w.Host.Explode(r, x)
		if v := playertest.Mob(cow).Brain.Velocity(); mgl32.Abs(v.X-away) > slack || mgl32.Abs(v.Y-up) > slack {
			t.Errorf("the blast gives the cow a speed of %.4f away and %.4f up, want %.4f and %.4f", v.X, v.Y, away, up)
		}
	})
}

// TestCreeperBlastStrength lets a creeper go off beside lit TNT. Measured on BDS 1.26.70: how strong the
// push is depends on the way from the creeper's eyes, where it goes on the way from its feet.
func TestCreeperBlastStrength(t *testing.T) {
	t.Parallel()
	const (
		creeperPower, slack = 3, 0.001
		dist, away          = 3.0566, 0.4987
	)
	w := playertest.OpenFloor(t)
	letBlast(t, w)
	w.Freeze()
	feet := mgl32.Vec3{8.5, 200, 8.5}
	var creeper *player.Mob
	w.Run(func(r *world.Region) { creeper, _ = w.Host.SpawnMob(r, entityname.Creeper, feet, 0) })
	w.Run(func(r *world.Region) {
		feet = creeper.Entity().Position()
		tnt := w.Host.SpawnTNT(r, feet.Add(mgl32.Vec3{dist, 0, 0}), 80, nil)
		v := playertest.Loose(tnt).Velocity
		*v = mgl32.Vec3{}
		x := player.NewExplosion(feet, creeperPower)
		x.Source, x.Cause = creeper.Entity(), player.DamageEntityExplosion
		w.Host.Explode(r, x)
		if mgl32.Abs(v[0]-away) > slack {
			t.Errorf("the blast pushes the TNT away at %.4f, want %.4f", v[0], away)
		}
	})
}
