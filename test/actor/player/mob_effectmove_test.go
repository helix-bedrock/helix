package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestEffectsMoveMobs: a mob with Levitation leaves the ground, one with Slow Falling comes down
// slowly and unhurt, and Jump Boost takes a block a level off a fall, all as measured on BDS 1.26.70.
func TestEffectsMoveMobs(t *testing.T) {
	t.Parallel()
	const ticks, long = 40, 400
	const drop, risen = 10, 3
	w := playertest.OpenFloor(t)
	w.Freeze()
	ground := mgl32.Vec3{8.5, playertest.FloorY + 1, 8.5}
	high := ground.Add(mgl32.Vec3{4, drop, 0})
	var up, down *player.Mob
	w.Run(func(*world.Region) {
		up, _ = w.Host.SpawnMob(w.Dim, entityname.Cow, ground, 0)
		down, _ = w.Host.SpawnMob(w.Dim, entityname.Cow, high, 0)
	})
	if up == nil || down == nil {
		t.Fatal("no cow")
	}
	give := func(m *player.Mob, e effect.Instance) { m.GiveEffect(nil, playertest.Mob(m).Brain.ID(), e) }
	w.Run(func(*world.Region) {
		give(up, effect.Instance{ID: effect.Levitation, Amplifier: 1, Duration: long})
		give(down, effect.Instance{ID: effect.SlowFalling, Duration: long})
	})
	w.WaitTicks(t, ticks)
	w.Run(func(*world.Region) {
		if got := up.Position()[1] - ground[1]; got < risen {
			t.Errorf("%d ticks of Levitation lift the cow %.2f blocks, want %d or more", ticks, got, risen)
		}
		if got := high[1] - down.Position()[1]; got <= 0 || got >= drop {
			t.Errorf("the cow with Slow Falling falls %.2f blocks in %d ticks, want it still in the air", got, ticks)
		}
	})
	w.WaitTicks(t, long/2)
	w.Run(func(*world.Region) {
		if down.Position()[1] != ground[1] || down.Health() != down.MaxHealth() {
			t.Errorf("the cow with Slow Falling is at %.2f with health %v of %v", down.Position()[1], down.Health(), down.MaxHealth())
		}
	})
}

// TestJumpBoostSoftensMobFalls: a cow that falls 8 blocks loses 5 health, 3 with Jump Boost II and none
// with Jump Boost V.
func TestJumpBoostSoftensMobFalls(t *testing.T) {
	t.Parallel()
	const drop, ticks, long = 8, 60, 400
	w := playertest.OpenFloor(t)
	w.Freeze()
	for i, c := range []struct {
		levels int32
		hurt   float32
	}{{0, 5}, {2, 3}, {5, 0}} {
		var cow *player.Mob
		w.Run(func(*world.Region) {
			cow, _ = w.Host.SpawnMob(w.Dim, entityname.Cow, mgl32.Vec3{2.5 + 5*float32(i), playertest.FloorY + 1 + drop, 8.5}, 0)
			if cow != nil && c.levels > 0 {
				cow.GiveEffect(nil, playertest.Mob(cow).Brain.ID(), effect.Instance{ID: effect.JumpBoost, Amplifier: c.levels - 1, Duration: long})
			}
		})
		if cow == nil {
			t.Fatal("no cow")
		}
		w.WaitTicks(t, ticks)
		w.Run(func(*world.Region) {
			if got := cow.MaxHealth() - cow.Health(); got != c.hurt {
				t.Errorf("Jump Boost %d: a fall of %d blocks hurts for %v, want %v", c.levels, drop, got, c.hurt)
			}
		})
	}
}
