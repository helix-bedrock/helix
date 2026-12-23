package player

import (
	"encoding/json"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/actor/mob"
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
	t.Parallel()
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
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	p.flush = func() {} // no client to flush to
	at := mgl32.Vec3{8.5, float32(y + 1), 8.5}
	// stand puts the player's eyes up blocks above the mobs' feet.
	stand := func(up float32) {
		p.entity = d.NewEntity(world.EntityConfig{UniqueID: 1000, RuntimeID: p.s.runtimeIDs.Add(1), Pos: at.Add(mgl32.Vec3{0, up, 0}), Owner: p})
		p.publishState() // the entity joins no region
	}
	stand(posHeight)
	var ghast, near *Mob
	onRegion(d, func(*world.Region) {
		ghast, _ = p.s.SpawnMobEvent(d, entityname.Ghast, at, 0, "")
		near, _ = p.s.SpawnMobEvent(d, entityname.Skeleton, at, 0, "")
	})
	if ghast == nil || near == nil {
		t.Fatal("no ghast or skeleton")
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
		if near.sniped(near.entity.Region(), p, causeProjectile) {
			t.Error("49.9 blocks counts")
		}
		stand(50)
		if !near.sniped(near.entity.Region(), p, causeProjectile) || near.sniped(near.entity.Region(), p, DamageEntityAttack) {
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
	t.Parallel()
	p, d, _ := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	at := mgl32.Vec3{4.5, 65, 4.5}
	var o *Mob
	onRegion(d, func(*world.Region) { o, _ = p.s.SpawnMobEvent(d, entityname.Frostbite, at, 0, "") })
	if o == nil {
		t.Fatal("no frostbite")
	}
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool { ticks++; return ticks > 5 })
	onRegion(d, func(*world.Region) {
		p.flush = func() {}
		p.gameMode = GameModeSurvival
		o.struckBy = nameIceBall
		if o.iceBalled(o.entity.Region(), p) {
			t.Error("a living frostbite counts")
		}
		o.hurt(1000, p, causeProjectile)
		if !o.iceBalled(o.entity.Region(), p) || o.iceBalled(o.entity.Region(), nil) {
			t.Error("a frostbite killed by an ice ball counts for its thrower")
		}
		p.gameMode = GameModeCreative
		if o.iceBalled(o.entity.Region(), p) {
			t.Error("a creative player counts")
		}
	})
}

// flushes counts how often what fn does sends to the player's client: once per award, as a test's
// player has no client to read what was sent.
func flushes(p *Player, fn func()) (n int) {
	old := p.flush
	p.flush = func() { n++ }
	fn()
	p.flush = old
	return n
}

// TestFroglights checks that all three froglights count once the last is added, again for each one
// more, and neither for losing one nor in creative.
func TestFroglights(t *testing.T) {
	t.Parallel()
	p, d, _ := cartWorld(t, "minecraft:stone", nil)
	onRegion(d, func(*world.Region) {
		p.entity = d.NewEntity(world.EntityConfig{UniqueID: 1000, RuntimeID: p.s.runtimeIDs.Add(1), Owner: p})
		p.gameMode = GameModeSurvival
		for i, c := range []struct {
			// slot gets count of the froglight, want awards follow in mode.
			slot, light, count int
			mode               int32
			want               int
		}{
			{0, 0, 1, GameModeSurvival, 0}, {1, 1, 1, GameModeSurvival, 0}, {2, 2, 1, GameModeSurvival, 1},
			{2, 2, 1, GameModeSurvival, 0}, {1, 1, 3, GameModeSurvival, 1}, {1, 1, 2, GameModeSurvival, 0},
			{3, 0, 1, GameModeCreative, 0}, {0, 0, 0, GameModeSurvival, 0},
		} {
			p.gameMode = c.mode
			p.inventory.main[c.slot] = ItemStack{Name: froglightNames[c.light], Count: uint8(c.count)} //nolint:gosec // small
			if c.count == 0 {
				p.inventory.main[c.slot] = ItemStack{}
			}
			if got := flushes(p, p.awardFroglights); got != c.want {
				t.Errorf("step %d: %d awards, want %d", i, got, c.want)
			}
		}
	})
}

// TestDiscountedTrade checks that only a price under the base price counts.
func TestDiscountedTrade(t *testing.T) {
	for count, want := range map[uint8]bool{9: true, 10: false, 11: false} {
		off := tradeOffer{baseA: 10, buyA: ItemStack{Name: "minecraft:emerald", Count: count}}
		if off.discounted() != want {
			t.Errorf("paying %d of 10: %v", count, !want)
		}
	}
}

// TestMobUseAchievements checks the achievements of using an item on a mob: a dolphin counts the
// first time it is fed, and a sulfur cube takes TNT from a survival player.
func TestMobUseAchievements(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	p.flush = func() {}
	at := mgl32.Vec3{8.5, float32(y + 1), 8.5}
	var dolphin, cube *Mob
	onRegion(d, func(*world.Region) {
		p.entity = d.NewEntity(world.EntityConfig{UniqueID: 1000, RuntimeID: p.s.runtimeIDs.Add(1), Pos: at.Add(mgl32.Vec3{0, posHeight, 0}), Owner: p})
		dolphin, _ = p.s.SpawnMobEvent(d, entityname.Dolphin, at, 0, "ageable_grow_up")
		cube, _ = p.s.SpawnMobEvent(d, entityname.SulfurCube, at, 0, "minecraft:spawn_medium")
	})
	if dolphin == nil || cube == nil {
		t.Fatal("no dolphin or sulfur cube")
	}
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool { ticks++; return ticks > 5 })
	onRegion(d, func(*world.Region) {
		p.gameMode = GameModeSurvival
		p.inventory.main[p.inventory.held] = ItemStack{Name: "minecraft:cod", Count: 5}
		// Each feeding sends once by itself.
		if n := flushes(p, func() { p.bribeMob(dolphin) }); n != 2 {
			t.Errorf("feeding the dolphin sent %d times", n)
		}
		if n := flushes(p, func() { p.bribeMob(dolphin) }); n > 1 {
			t.Errorf("feeding it again sent %d times", n)
		}
		p.inventory.main[p.inventory.held] = ItemStack{Name: "minecraft:tnt", Count: 2}
		raw, ok := cube.m.Interact(actorOf(p.entity))
		if !ok {
			t.Error("the sulfur cube refuses TNT")
			return
		}
		var it interaction
		if err := json.Unmarshal(raw, &it); err != nil {
			t.Error(err)
			return
		}
		if n := flushes(p, func() { p.equipInteractSlot(cube, it) }); n != 1 || cube.items.stacks[mob.EquipMainhand].Name != "minecraft:tnt" {
			t.Errorf("giving the cube TNT sent %d times, it holds %q", n, cube.items.stacks[mob.EquipMainhand].Name)
		}
		p.gameMode = GameModeCreative
		if n := flushes(p, func() { p.awardTNTCube(cube, ItemStack{Name: "minecraft:tnt", Count: 1}) }); n != 0 {
			t.Error("creative counts")
		}
	})
}

// TestAxolotlHelp checks that killing the mob an axolotl is after gives the player regeneration and
// the achievement, and any other kill neither.
func TestAxolotlHelp(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	p.flush = func() {}
	at := mgl32.Vec3{8.5, float32(y + 1), 8.5}
	var axolotl, prey *Mob
	onRegion(d, func(r *world.Region) {
		p.entity = d.NewEntity(world.EntityConfig{UniqueID: 1000, RuntimeID: p.s.runtimeIDs.Add(1), Pos: at.Add(mgl32.Vec3{0, posHeight, 0}), Owner: p})
		d.Add(p.entity)
		axolotl, _ = p.s.SpawnMobEvent(d, entityname.Axolotl, at, 0, "")
		prey, _ = p.s.SpawnMobEvent(d, entityname.Cod, at, 0, "")
	})
	if axolotl == nil || prey == nil {
		t.Fatal("no axolotl or cod")
	}
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool { ticks++; return ticks > 5 })
	onRegion(d, func(r *world.Region) {
		me := behavior.ID(p.entity.UniqueID())
		if p.s.ownerPlayer(r, me) == nil {
			t.Error("the player is not found")
			return
		}
		if n := flushes(p, func() { prey.helpKiller(r, me) }); n != 0 {
			t.Errorf("%d awards without an axolotl after it", n)
		}
		axolotl.m.SetTarget(prey.m.ID())
	})
	waitRegion(t, d, func(r *world.Region) bool {
		done := false
		axolotl.m.SetTarget(prey.m.ID())
		if n := flushes(p, func() { prey.helpKiller(r, behavior.ID(p.entity.UniqueID())) }); n > 0 {
			done = true
		}
		return done
	})
	onRegion(d, func(*world.Region) {
		if e, ok := p.effects.Get(EffectRegeneration); !ok || e.Duration <= 0 || e.Duration > 100 {
			t.Errorf("regeneration %+v %v", e, ok)
		}
	})
}
