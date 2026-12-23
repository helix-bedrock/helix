package player

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/chunk"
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
			charging = w.spawn > 0 && health < o.m.MaxHealth()/2
		}
		return w != nil
	})
	if !charging {
		t.Fatalf("a new wither is not charging up: health %v", health)
	}
	waitRegion(t, d, func(*world.Region) bool { return w.spawn < witherSpawnTicks-10 })
	var fail string
	onRegion(d, func(*world.Region) {
		if o.hurtBy(50, behavior.NoID, DamageMagic) != 0 {
			fail = "a charging wither was hurt"
			return
		}
		// Skip the rest of the charge-up.
		w.spawn = 0
		o.m.SetHealth(o.m.MaxHealth())
		switch {
		case o.hurtBy(o.m.MaxHealth()/2+1, behavior.NoID, DamageMagic) <= 0:
			fail = "the wither took no damage"
		case w.aerial || !w.landing || !o.m.Flag(behavior.FlagPowered):
			fail = fmt.Sprintf("the wither did not turn armoured at half health: health %v of %v", o.m.HealthValue(), o.m.MaxHealth())
		case arrowHurt(o) != 0:
			fail = "an arrow hurt the armoured wither"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
	onRegion(d, func(*world.Region) {
		o.hurtWith(o.m.MaxHealth(), behavior.NoID, DamageMagic, true)
		if w.dying != witherDeathTicks || o.gone {
			fail = "the wither's death did not start"
			return
		}
		w.dying = 5
	})
	if fail != "" {
		t.Fatal(fail)
	}
	waitRegion(t, d, func(*world.Region) bool { return o.gone })
}

// arrowHurt hurts the mob as an arrow does and reports the damage it took.
func arrowHurt(o *Mob) float32 {
	o.struckBy = nameArrow
	defer func() { o.struckBy = "" }()
	return o.hurtBy(10, behavior.NoID, causeProjectile)
}

// TestWitherTargetsLivestock checks that a visible cow is eligible for the middle head
// through the vanilla definition and the running region's goal selector.
func TestWitherTargetsLivestock(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	p.s.difficulty.Store(2)
	pos := mgl32.Vec3{10.5, float32(y + 1), 6.5}
	cow, ok := p.s.SpawnMob(d, entityname.Cow, pos, 0)
	if !ok {
		t.Fatal("could not spawn cow")
	}
	pos[2] += 4
	boss, ok := p.s.SpawnMob(d, entityname.Wither, pos, 0)
	if !ok {
		t.Fatal("could not spawn wither")
	}
	waitRegion(t, d, func(r *world.Region) bool {
		return boss.m.Target() == cow.m.ID()
	})
}

// TestWitherSinksWithoutTarget checks that a wither with nothing to attack keeps its
// gravity and sinks to the ground, as a live BDS 1.26.70 wither does: it falls at
// (v-0.08)*0.588 per tick, a steady 0.1142 blocks per tick, and lands.
func TestWitherSinksWithoutTarget(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	o, ok := p.s.SpawnMob(d, entityname.Wither, mgl32.Vec3{8.5, float32(y + 30), 8.5}, 0)
	if !ok {
		t.Fatal("no wither")
	}
	waitRegion(t, d, func(*world.Region) bool { return o.wither != nil })
	onRegion(d, func(*world.Region) { o.wither.spawn = 0 })
	var fail string
	waitRegion(t, d, func(*world.Region) bool {
		b := o.m.Body()
		switch {
		case o.m.Target() != behavior.NoID:
			fail = "the wither found a target"
		case !o.m.Flag(nav.ActorHasGravity):
			fail = "the wither lost its gravity"
		case b.Vel.Y < -0.1145:
			fail = fmt.Sprintf("the wither fell faster than BDS: %v blocks per tick", b.Vel.Y)
		}
		return fail != "" || b.Vel.Y < -0.114
	})
	if fail != "" {
		t.Fatal(fail)
	}
	waitRegion(t, d, func(*world.Region) bool { return o.m.Body().OnGround })
}

// TestWitherFirstViewerAfterLoad checks the phase and countdown in the first
// metadata a viewer receives, before the restored wither has ticked.
func TestWitherFirstViewerAfterLoad(t *testing.T) {
	t.Parallel()
	p, _, _ := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	for _, frames := range []int32{0, 73} {
		aerial := boolByte(frames > 0)
		saved := chunk.Entity{ID: 99, Data: map[string]any{
			nbtkey.Pos: []float32{8, 72, 8}, witherTagAerial: aerial, witherTagSpawn: frames,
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
			want = witherSpawnTicks
		}
		if data[protocol.EntityDataKeySpawningFrames] != want || data[protocol.EntityDataKeyInvulnerableTicks] != frames {
			t.Errorf("frames %d: first viewer sees incorrect countdowns", frames)
		}
	}
}

// TestWitherVolleys checks skull selection and the maneuver after successive armoured volleys.
func TestWitherVolleys(t *testing.T) {
	w := witherBoss{}
	for shot := 1; shot <= 8; shot++ {
		if blue := w.nextVolleyShot(); blue != (shot%4 == 0) {
			t.Fatalf("shot %d: blue=%v", shot, blue)
		}
		if shot == 4 && (w.reach != 40 || w.cooldown != 0) {
			t.Fatal("first volley did not schedule a maneuver")
		}
	}
	if w.reach != 0 || w.cooldown != 60 {
		t.Fatal("second volley did not pause firing")
	}
}
