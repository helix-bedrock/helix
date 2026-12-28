package player

import (
	"fmt"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob/wither"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestWitherLife walks a wither through its life: it cannot be hurt while it charges up
// and fills its health, turns armoured at half health, and its death takes its time
// before it leaves.
func TestWitherLife(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	o, ok := p.s.SpawnMob(d, entityname.Wither, mgl32.Vec3{8.5, float32(y + 6), 8.5}, 0)
	if !ok {
		t.Fatal("no wither")
	}
	var w *witherBoss
	charging, health := false, float32(0)
	waitRegion(t, d, func(*world.Region) bool {
		if w = o.wither; w != nil {
			health = o.m.HealthValue()
			charging = w.Spawn > 0 && health < o.m.MaxHealth()/2
		}
		return w != nil
	})
	if !charging {
		t.Fatalf("a new wither is not charging up: health %v", health)
	}
	waitRegion(t, d, func(*world.Region) bool { return w.Spawn < wither.SpawnTicks-10 })
	var fail string
	onRegion(d, func(*world.Region) {
		if _, landed := o.hurtBy(50, behavior.NoID, DamageMagic); landed {
			fail = "a charging wither was hurt"
			return
		}
		// Skip the rest of the charge-up.
		w.Spawn = 0
		o.m.SetHealth(o.m.MaxHealth())
		_, landed := o.hurtBy(o.m.MaxHealth()/2+1, behavior.NoID, DamageMagic)
		switch {
		case !landed:
			fail = "the wither took no damage"
		case w.Aerial || !w.Landing || !o.m.Flag(behavior.FlagPowered):
			fail = fmt.Sprintf("the wither did not turn armoured at half health: health %v of %v", o.m.HealthValue(), o.m.MaxHealth())
		case arrowHurt(o, nameArrow) || arrowHurt(o, entityname.LlamaSpit) || arrowHurt(o, ""):
			fail = "a projectile hurt the armoured wither"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
	onRegion(d, func(*world.Region) {
		o.hurtWith(o.m.MaxHealth(), behavior.NoID, DamageMagic, true)
		if w.Dying != wither.DeathTicks || o.gone {
			fail = "the wither's death did not start"
			return
		}
		w.Dying = 5
	})
	if fail != "" {
		t.Fatal(fail)
	}
	waitRegion(t, d, func(*world.Region) bool { return o.gone })
}

// arrowHurt hurts the mob as projectile by does ("" for a projectile hurt with no projectile, as
// /damage gives) and reports whether the hit landed.
func arrowHurt(o *Mob, by string) bool {
	o.struckBy = by
	defer func() { o.struckBy = "" }()
	_, landed := o.hurtBy(10, behavior.NoID, causeProjectile)
	return landed
}

// TestWitherFirstViewerAfterLoad checks the phase and countdown in the first
// metadata a viewer receives, before the restored wither has ticked.
func TestWitherFirstViewerAfterLoad(t *testing.T) {
	t.Parallel()
	p, _, _ := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	for _, frames := range []int32{0, 73} {
		aerial := nbtnum.Bool(frames > 0)
		saved := chunk.Entity{ID: 99, Data: map[string]any{
			nbtkey.Pos: []float32{8, 72, 8}, wither.TagAerial: aerial, wither.TagSpawn: frames,
		}}
		boss, _, _, ok := p.s.restoreMob(saved, entityname.Wither)
		if !ok {
			t.Fatal("could not restore wither")
		}
		data := boss.metadata()
		flags := data[protocol.EntityDataKeyFlags].(int64)
		if powered := flags&(1<<behavior.FlagPowered) != 0; powered != (aerial == 0) {
			t.Errorf("frames %d: first viewer sees powered=%v", frames, powered)
		}
		// Spawning frames is 200 during the charge-up and 0 after, as BDS shows it.
		want := int32(0)
		if frames > 0 {
			want = wither.SpawnTicks
		}
		if data[protocol.EntityDataKeySpawningFrames] != want || data[protocol.EntityDataKeyInvulnerableTicks] != frames {
			t.Errorf("frames %d: first viewer sees incorrect countdowns", frames)
		}
	}
}

// TestWitherKillLeavesRose kills three cows: one by the wither's own hit, standing on grass, leaves a
// wither rose growing where it stood; one by a wither skull's blast, standing on stone, leaves the rose
// as an item; one by the wither effect leaves none.
func TestWitherKillLeavesRose(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.GrassBlock, nil)
	p.s.setUpMobs()
	p.s.farm = farm.NewTicker(p.s.reg, nil, nil)
	p.s.ruleSet.Load().MobGriefing = true
	const x = 10
	hit, blast, effect := cube.Pos{x, y + 1, 1}, cube.Pos{x, y + 1, 7}, cube.Pos{x, y + 1, 13}
	onRegion(d, func(r *world.Region) {
		regiontest.SetNamed(t, p.s.reg.Blocks, r, blast.Side(cube.FaceDown), blockname.Stone, nil)
	})
	feet := func(at cube.Pos) mgl32.Vec3 {
		return mgl32.Vec3{float32(at[0]) + 0.5, float32(at[1]), float32(at[2]) + 0.5}
	}
	o, ok := p.s.SpawnMob(d, entityname.Wither, mgl32.Vec3{x + 0.5, float32(y + 8), 8.5}, 0)
	if !ok {
		t.Fatal("no wither")
	}
	var cows [3]*Mob
	for i, at := range []cube.Pos{hit, blast, effect} {
		if cows[i], ok = p.s.SpawnMob(d, entityname.Cow, feet(at), 0); !ok {
			t.Fatal("no cow")
		}
	}
	waitRegion(t, d, func(*world.Region) bool {
		return o.entity.Region() != nil && cows[0].entity.Region() != nil && cows[1].entity.Region() != nil && cows[2].entity.Region() != nil
	})
	onRegion(d, func(r *world.Region) {
		o.hitMob(r, cows[0], cows[0].m.MaxHealth()*2, false)
		x := NewExplosion(feet(blast), 2)
		x.BreaksBlocks, x.Cause, x.Shooter, x.byProjectile, x.projectile = false, DamageEntityExplosion, o, true, entityname.WitherSkull
		p.s.Explode(r, x)
		cows[2].hurtBy(cows[2].m.MaxHealth()*2, behavior.NoID, DamageWither)
	})
	onRegion(d, func(r *world.Region) {
		for i, c := range cows {
			if !c.m.Dead() {
				t.Fatalf("cow %d lives", i)
			}
		}
		name := func(at cube.Pos) string {
			b, _ := r.Block(at, 0)
			return p.s.reg.Blocks.Name(b)
		}
		if got := name(hit); got != blockname.WitherRose {
			t.Errorf("the wither's kill on grass left %s, not a wither rose", got)
		}
		if got := name(blast); got != blockname.Air || name(effect) != blockname.Air {
			t.Errorf("a rose grew on stone (%s) or after the wither effect (%s)", got, name(effect))
		}
		items := map[int]int{}
		for _, e := range r.AppendEntitiesIn(nil, 0, 0, 15, 15) {
			if it, ok := e.Owner().(*ItemActor); ok && it.stack.Name == blockname.WitherRose {
				items[int(e.Position()[2])] += int(it.stack.Count)
			}
		}
		if items[blast[2]] != 1 || items[hit[2]] != 0 || items[effect[2]] != 0 {
			t.Errorf("wither rose items by z: %v, want one at z %d", items, blast[2])
		}
	})
}

// TestWitherChargeUpPushesPlayers checks that a melee hit on a wither that charges up throws a
// player back, as BDS does, while a mob that hits it is not pushed, and neither hit hurts it.
func TestWitherChargeUpPushesPlayers(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	at := mgl32.Vec3{4.5, float32(y + 1), 5.5}
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: p.uniqueID, RuntimeID: p.runtimeID, Pos: at, Owner: p})
	d.Add(p.entity)
	p.gameMode, p.flush = GameModeSurvival, func() {}
	waitPlayer(t, d, p)
	o, ok := p.s.SpawnMob(d, entityname.Wither, mgl32.Vec3{at[0] + 2, float32(y + 1), at[2]}, 0)
	if !ok {
		t.Fatal("no wither")
	}
	c, ok := p.s.SpawnMob(d, entityname.Cow, mgl32.Vec3{at[0] + 4, float32(y + 1), at[2]}, 0)
	if !ok {
		t.Fatal("no cow")
	}
	waitRegion(t, d, func(*world.Region) bool { return o.wither != nil && o.wither.Spawn > 0 && c.entity.Region() != nil })
	onRegion(d, func(*world.Region) {
		p.move.velocity = mgl32.Vec3{}
		c.m.Body().Vel = physics.Vec3{}
		health := o.m.HealthValue()
		o.hurtBy(5, behavior.ID(p.entity.UniqueID()), DamageEntityAttack)
		o.hurtBy(5, behavior.ID(c.entity.UniqueID()), DamageEntityAttack)
		if o.m.HealthValue() < health {
			t.Errorf("a charging wither took damage: %v of %v", o.m.HealthValue(), health)
		}
		if v := p.Velocity(); v[0] >= 0 || v[1] <= 0 {
			t.Errorf("the player who hit the charging wither was not thrown back and up: %v", v)
		}
		if v := c.m.Body().Vel; v.X != 0 || v.Z != 0 {
			t.Errorf("a cow that hit the charging wither was pushed: %v", v)
		}
	})
}

// TestWitherSkullHitGivesWither checks that a wither skull that hits a mob gives it wither II
// for its difficulty's length, though the skull itself does no damage: 200 ticks on normal,
// none on easy, as measured on BDS 1.26.70.
func TestWitherSkullHitGivesWither(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.setUpMobs()
	spec, ok := p.s.ProjectileSpec(entityname.WitherSkull)
	if !ok {
		t.Fatal("no wither skull")
	}
	cow, ok := p.s.SpawnMob(d, entityname.Cow, mgl32.Vec3{4.5, float32(y + 1), 4.5}, 0)
	if !ok {
		t.Fatal("no cow")
	}
	waitRegion(t, d, func(*world.Region) bool { return cow.entity.Region() != nil })
	for _, c := range []struct {
		difficulty int32
		ticks      int32
	}{{DifficultyNormal, 200}, {DifficultyEasy, 0}, {DifficultyHard, 800}} {
		onRegion(d, func(r *world.Region) {
			cow.m.Effects().Remove(EffectWither)
			p.s.difficulty.Store(c.difficulty)
			s := p.s.newProjectile(spec, cow.entity.Position(), mgl32.Vec3{1, 0, 0}, spec.Power, p)
			s.entity = cow.entity
			s.hitMob(cow, cow.entity.Position())
			var got int32
			for _, e := range *cow.m.Effects() {
				if e.ID == EffectWither && e.Amplifier == 1 {
					got = e.Duration
				}
			}
			if got != c.ticks {
				t.Errorf("difficulty %d: wither II for %d ticks, want %d", c.difficulty, got, c.ticks)
			}
		})
	}
}

// TestWitherOwnArmour checks the wither's own armour points as measured on BDS 1.26.70: a hit
// of 5 leaves 4.7, one of 320 leaves 309.76, magic passes it whole.
func TestWitherOwnArmour(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.setUpMobs()
	o, ok := p.s.SpawnMob(d, entityname.Wither, mgl32.Vec3{4.5, float32(y + 1), 4.5}, 0)
	if !ok {
		t.Fatal("no wither")
	}
	waitRegion(t, d, func(*world.Region) bool { return o.entity.Region() != nil })
	onRegion(d, func(*world.Region) {
		for _, c := range []struct {
			hit, want float32
			cause     DamageCause
		}{{5, 4.7, DamageEntityAttack}, {320, 309.76, DamageEntityAttack}, {5, 5, DamageMagic}} {
			if got, _ := o.AfterArmor(o.m, c.hit, int(c.cause), behavior.NoID); math.Abs(float64(got-c.want)) > 1e-3 {
				t.Errorf("hit %v of cause %d leaves %v, want %v", c.hit, c.cause, got, c.want)
			}
		}
	})
}

// TestWitherHealsWhileStunned checks that a lonely wither stunned by its landing still heals
// one every 20 ticks, as measured on BDS 1.26.70.
func TestWitherHealsWhileStunned(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	p.s.setUpMobs()
	o, ok := p.s.SpawnMob(d, entityname.Wither, mgl32.Vec3{4.5, float32(y + 1), 4.5}, 0)
	if !ok {
		t.Fatal("no wither")
	}
	waitRegion(t, d, func(*world.Region) bool { return o.entity.Region() != nil && o.wither != nil })
	onRegion(d, func(r *world.Region) {
		w := o.wither
		w.Spawn = 0
		o.m.SetHealth(100)
		w.Lands()
		for range 20 {
			w.Age++
			o.witherStep(r)
		}
		if h := o.m.HealthValue(); h != 101 {
			t.Errorf("health %v after 20 stunned ticks, want 101", h)
		}
	})
}
