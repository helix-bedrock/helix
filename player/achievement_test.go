package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/world"
)

// TestAchievementPacket checks which packet carries an achievement and whom it names.
func TestAchievementPacket(t *testing.T) {
	ev, ok := achievementPacket(-7, protocol.AchievementSniperDuel).(*packet.Event)
	if !ok || ev.EntityRuntimeID != -7 || !ev.UsePlayerID {
		t.Fatalf("sniper duel sent as %+v", ev)
	}
	if a, ok := ev.Event.(*protocol.AchievementAwardedEvent); !ok || a.AchievementID != protocol.AchievementSniperDuel {
		t.Fatalf("sniper duel holds %+v", ev.Event)
	}
	if a, ok := achievementPacket(-7, protocol.AchievementWhoNeedsRockets).(*packet.AwardAchievement); !ok || a.AchievementID != protocol.AchievementWhoNeedsRockets {
		t.Fatalf("who needs rockets sent as %+v", a)
	}
}

// TestAchievementSetting checks what joining clients are told: achievements disabled and cheats on
// by default, the reverse with the setting on, and disabled again in a creative world.
func TestAchievementSetting(t *testing.T) {
	p, d, _ := cartWorld(t, "minecraft:stone", nil)
	for _, c := range []struct {
		// on is the setting, mode the world's default game mode, want if achievements count.
		on   bool
		mode int32
		want bool
	}{{false, GameModeSurvival, false}, {true, GameModeSurvival, true}, {true, GameModeCreative, false}} {
		onRegion(d, func(*world.Region) {
			p.s.level.Achievements, p.s.level.GameMode = c.on, c.mode
			p.s.noCheats.Store(c.on && c.mode != GameModeCreative)
			pk := p.startGame(mgl32.Vec3{}, protocol.BlockPos{}, world.Rotation{})
			if pk.AchievementsDisabled == c.want || pk.CommandsEnabled == c.want {
				t.Errorf("setting %v, mode %d: disabled %v, commands %v", c.on, c.mode, pk.AchievementsDisabled, pk.CommandsEnabled)
			}
		})
	}
}

// TestMobAchievements checks the two kill conditions: a ghast's own fireball from a player always
// kills it, and an arrow from 50 blocks counts where one from closer does not.
func TestMobAchievements(t *testing.T) {
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	p.flush = func() {} // no client to flush to
	at := mgl32.Vec3{8.5, float32(y + 1), 8.5}
	// stand puts the player's eyes up blocks above the mobs' feet.
	stand := func(up float32) {
		p.entity = d.NewEntity(world.EntityConfig{UniqueID: 2, RuntimeID: p.s.runtimeIDs.Add(1), Pos: at.Add(mgl32.Vec3{0, up, 0}), Owner: p})
	}
	stand(eyeHeight)
	var ghast, near *Mob
	onRegion(d, func(*world.Region) {
		ghast, _ = p.s.SpawnMobEvent(d, entityname.Ghast, at, 0, "")
		near, _ = p.s.SpawnMobEvent(d, entityname.Skeleton, at, 0, "")
	})
	if ghast == nil || near == nil {
		t.Skip("no ghast or skeleton")
	}
	// Their components are read on their first tick.
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool { ticks++; return ticks > 5 })
	onRegion(d, func(*world.Region) {
		if ghast.fireballReturned(p) {
			t.Error("a plain hit counts as a returned fireball")
		}
		ghast.struckBy = entityname.Fireball
		if ghast.fireballReturned(nil) || !ghast.fireballReturned(p) {
			t.Error("a returned fireball needs, and only needs, a player behind it")
		}
		ghast.hurt(1, p, causeProjectile)
		if !ghast.Dead() || ghast.fireballReturned(p) {
			t.Errorf("the returned fireball left the ghast at %v health", ghast.Health())
		}
		near.struckBy = nameArrow
		near.hurt(1000, p, causeProjectile)
		if !near.Dead() {
			t.Error("the skeleton lived")
			return
		}
		at = near.entity.Position()
		stand(49.9)
		if near.sniped(p, causeProjectile) {
			t.Error("49.9 blocks counts")
		}
		stand(50)
		if !near.sniped(p, causeProjectile) || near.sniped(p, DamageEntityAttack) {
			t.Error("50 blocks counts for an arrow only")
		}
	})
}

// TestStriderRide checks when a strider's ride through lava counts: more than 50 blocks from where
// it began in the overworld, without leaving the lava or losing the rider, and once per strider.
func TestStriderRide(t *testing.T) {
	const rider = behavior.ID(5)
	at := func(x float32) mgl32.Vec3 { return mgl32.Vec3{x, 30, 0} }
	var s striderRide
	for i, c := range []struct {
		// x is where the strider is, rider who rides it through lava, NoID outside lava.
		x     float32
		rider behavior.ID
		// overworld is if a ride can begin, want if the rider gets the achievement.
		overworld, want bool
	}{
		{0, rider, false, false}, {60, rider, false, false}, {100, rider, true, false}, {150, rider, true, false},
		{151, behavior.NoID, true, false}, {152, rider, true, false}, {202, rider, true, false}, {202.5, rider, true, true},
		{0, rider, true, false}, {100, rider, true, false},
	} {
		if got := s.step(at(c.x), c.rider, c.overworld); got != c.want {
			t.Errorf("step %d: %v", i, got)
		}
	}
}

// TestIceBalled checks that only an ice ball a survival player threw counts, and only on a
// frostbite.
func TestIceBalled(t *testing.T) {
	p, d, _ := cartWorld(t, "minecraft:stone", nil)
	at := mgl32.Vec3{4.5, 65, 4.5}
	var o *Mob
	onRegion(d, func(*world.Region) { o, _ = p.s.SpawnMobEvent(d, entityname.Frostbite, at, 0, "") })
	if o == nil {
		t.Skip("no frostbite")
	}
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool { ticks++; return ticks > 5 })
	onRegion(d, func(*world.Region) {
		p.flush = func() {}
		p.gameMode = GameModeSurvival
		o.struckBy = nameIceBall
		if o.iceBalled(p) {
			t.Error("a living frostbite counts")
		}
		o.hurt(1000, p, causeProjectile)
		if !o.iceBalled(p) || o.iceBalled(nil) {
			t.Error("a frostbite killed by an ice ball counts for its thrower")
		}
		p.gameMode = GameModeCreative
		if o.iceBalled(p) {
			t.Error("a creative player counts")
		}
	})
}
