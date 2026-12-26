package player

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// awardWorld is a world with mobs and one player other players' code finds, at the middle of the
// block above the ground at 8, 8. awards runs fn on the region and returns the achievements the
// player was sent meanwhile.
func awardWorld(t *testing.T) (p *Player, d *world.Dimension, at mgl32.Vec3, awards func(fn func(r *world.Region)) []int32) {
	t.Helper()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	p.flush, p.uniqueID = func() {}, 1000
	at = mgl32.Vec3{8.5, float32(y + 1), 8.5}
	p.viewer = d.AddViewer(func(packet.Packet) {}, func() {})
	t.Cleanup(p.viewer.Close)
	p.viewer.Move(world.ChunkPos(8, 8), 2)
	p.entity = d.NewEntity(world.EntityConfig{
		UniqueID: p.uniqueID, RuntimeID: p.s.runtimeIDs.Add(1), Pos: at.Add(mgl32.Vec3{0, posHeight, 0}), Viewer: p.viewer, Owner: p,
	})
	d.Add(p.entity)
	waitPlayer(t, d, p)
	return p, d, at, func(fn func(r *world.Region)) (ids []int32) {
		onRegion(d, func(r *world.Region) {
			p.unsent = func(pk packet.Packet) {
				switch pk := pk.(type) {
				case *packet.AwardAchievement:
					ids = append(ids, pk.AchievementID)
				case *packet.Event:
					if ev, ok := pk.Event.(*protocol.AchievementAwardedEvent); ok {
						ids = append(ids, int32(ev.AchievementID))
					}
				}
			}
			fn(r)
			p.unsent = nil
		})
		return ids
	}
}

// awardMob is a mob of type typ at at that has ticked, so that its components are read.
func awardMob(t *testing.T, p *Player, d *world.Dimension, typ string, at mgl32.Vec3) *Mob {
	t.Helper()
	event := ""
	if typ == entityname.Pig {
		event = "minecraft:on_saddled" // so that it can be ridden
	}
	var m *Mob
	onRegion(d, func(*world.Region) { m, _ = p.s.SpawnMobEvent(d, typ, at, 0, event) })
	if m == nil {
		t.Fatalf("no %s", typ)
	}
	ticks := 0
	waitRegion(t, d, func(*world.Region) bool { ticks++; return ticks > 5 })
	return m
}

// wantAwards checks what was awarded in a step.
func wantAwards(t *testing.T, step string, got []int32, want ...int32) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: awarded %v, want %v", step, got, want)
	}
}

// TestPlayerStateAwards checks swimming in lava with Fire Resistance and wearing netherite.
func TestPlayerStateAwards(t *testing.T) {
	t.Parallel()
	p, _, _, awards := awardWorld(t)
	p.s.level.Achievements, p.s.level.GameMode = true, GameModeSurvival
	p.s.noCheats.Store(true)
	lava := func(*world.Region) { p.awardLavaSwim() }
	wantAwards(t, "lava without the effect", awards(lava))
	wantAwards(t, "lava with it", awards(func(r *world.Region) {
		p.AddEffect(EffectFireResistance, 0, 200)
		lava(r)
	}), protocol.AchievementStayinFrosty)
	p.s.noCheats.Store(false)
	wantAwards(t, "lava with cheats", awards(lava))

	wear := func(*world.Region) { p.awardNetherite() }
	for i, name := range netheriteArmour {
		wantAwards(t, "before "+name, awards(wear))
		p.inventory.armor[i] = ItemStack{Name: name, Count: 1}
	}
	wantAwards(t, "all netherite", awards(wear), protocol.AchievementCoverMeInDebris)
}

// TestWitchPoisonAward checks that only a splash potion of poison thrown by a player at a witch
// counts.
func TestWitchPoisonAward(t *testing.T) {
	t.Parallel()
	p, d, at, awards := awardWorld(t)
	witch, pig := awardMob(t, p, d, entityname.Witch, at), awardMob(t, p, d, entityname.Pig, at)
	splash := func(owner *Player, on *Mob, effect int32) func(*world.Region) {
		return func(*world.Region) {
			o := &Projectile{s: p.s, spec: ProjectileSpec{ID: nameSplashPotion}, owner: owner}
			o.splashOn(on, []ActiveEffect{{ID: effect, Duration: 900}}, 1)
		}
	}
	wantAwards(t, "poisoned witch", awards(splash(p, witch, EffectPoison)), protocol.AchievementTasteOfYourOwnMedicine)
	wantAwards(t, "slowed witch", awards(splash(p, witch, EffectSlowness)))
	wantAwards(t, "poisoned pig", awards(splash(p, pig, EffectPoison)))
	wantAwards(t, "nobody's potion", awards(splash(nil, witch, EffectPoison)))
}

// TestPigFallAward checks that the rider of a pig that takes fall damage gets the achievement.
func TestPigFallAward(t *testing.T) {
	t.Parallel()
	p, d, at, awards := awardWorld(t)
	pig := awardMob(t, p, d, entityname.Pig, at)
	wantAwards(t, "no rider", awards(func(*world.Region) { pig.hurt(1, nil, DamageFall) }))
	wantAwards(t, "rider", awards(func(*world.Region) {
		if !pig.m.AddRider(p, actorOf(p.entity)) {
			t.Error("the pig takes no rider")
		}
		pig.hurt(3, nil, DamageFall) // more than the last hit, so its cooldown lets some through
	}), protocol.AchievementWhenPigsFly)
}

// TestMuleAward checks that the player who fed the parents gets the achievement for a mule and for
// no other baby.
func TestMuleAward(t *testing.T) {
	t.Parallel()
	p, d, at, awards := awardWorld(t)
	horse := awardMob(t, p, d, entityname.Horse, at)
	born := func(baby string, by behavior.ID) func(*world.Region) {
		return func(*world.Region) {
			if horse.Born(horse.m, state.Birth{Baby: baby, LoveCause: by}) == nil {
				t.Errorf("no %s born", baby)
			}
		}
	}
	by := behavior.ID(p.entity.UniqueID())
	wantAwards(t, "mule", awards(born(entityname.Mule, by)), protocol.AchievementArtificialSelection)
	wantAwards(t, "horse", awards(born(entityname.Horse, by)))
	wantAwards(t, "mule nobody bred", awards(born(entityname.Mule, behavior.NoID)))
}

// TestFishBucketAward checks that catching a fish in a bucket counts and an axolotl does not.
func TestFishBucketAward(t *testing.T) {
	t.Parallel()
	p, d, at, awards := awardWorld(t)
	for typ, want := range map[string][]int32{entityname.Cod: {protocol.AchievementImAMarineBiologist}, entityname.Axolotl: nil} {
		fish := awardMob(t, p, d, typ, at)
		wantAwards(t, typ, awards(func(r *world.Region) {
			p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.WaterBucket, Count: 1}
			if !p.bucketMob(r, fish) {
				t.Errorf("%s not caught", typ)
			}
		}), want...)
	}
}

// TestCatGiftAward checks that a cat's gift counts and another mob's does not.
func TestCatGiftAward(t *testing.T) {
	t.Parallel()
	p, d, at, awards := awardWorld(t)
	to := behavior.ID(p.entity.UniqueID())
	cat, pig := awardMob(t, p, d, entityname.Cat, at), awardMob(t, p, d, entityname.Pig, at)
	wantAwards(t, "cat", awards(func(*world.Region) { cat.GiftDropped(cat.m, to) }), protocol.AchievementWhereHaveYouBeen)
	wantAwards(t, "pig", awards(func(*world.Region) { pig.GiftDropped(pig.m, to) }))
}

// TestSkeletonKinds checks which mobs count for a snipe.
func TestSkeletonKinds(t *testing.T) {
	for typ, want := range map[string]bool{
		entityname.Skeleton: true, entityname.Stray: true, entityname.WitherSkeleton: true, entityname.Bogged: true,
		entityname.Parched: true, entityname.SkeletonHorse: false, entityname.Zombie: false,
	} {
		if mobClasses[typ].skeleton != want {
			t.Errorf("%s: %v", typ, !want)
		}
	}
}

// TestShootingStarAward checks which rockets count: a star with a trail and a twinkle, fired by a
// dispenser.
func TestShootingStarAward(t *testing.T) {
	t.Parallel()
	p, d, at, awards := awardWorld(t)
	for _, c := range []struct {
		// name is the case, stars what the rocket holds, dispensed if a dispenser fired it.
		name      string
		stars     []any
		dispensed bool
		want      []int32
	}{
		{"star", []any{rocketStar(0, 1, 1), rocketStar(2, 1, 1)}, true, []int32{protocol.AchievementShootingStar}},
		{"by hand", []any{rocketStar(2, 1, 1)}, false, nil},
		{"mixed", []any{rocketStar(2, 0, 1), rocketStar(2, 1, 0), rocketStar(1, 1, 1)}, true, nil},
		{"empty", nil, true, nil},
	} {
		f := &FireworkRocket{s: p.s, dispensed: c.dispensed, item: ItemStack{
			Name: itemname.FireworkRocket, Count: 1, Tag: map[string]any{"Fireworks": map[string]any{"Explosions": c.stars}},
		}}
		f.entity = d.NewEntity(world.EntityConfig{UniqueID: 2000, RuntimeID: p.s.runtimeIDs.Add(1), Pos: at.Add(mgl32.Vec3{0, 45, 0}), Owner: f})
		wantAwards(t, c.name, awards(func(r *world.Region) { vanillaFirework(r, f) }), c.want...)
	}
}

// rocketStar is one explosion of a rocket.
func rocketStar(shape, trail, flicker uint8) map[string]any {
	return map[string]any{"FireworkType": shape, "FireworkTrail": trail, "FireworkFlicker": flicker}
}

// TestFashionShowAward checks that the stand must be fully dressed and the player's item held like
// a tool.
func TestFashionShowAward(t *testing.T) {
	t.Parallel()
	p, d, at, _ := awardWorld(t)
	stand := awardMob(t, p, d, entityname.ArmorStand, at)
	onRegion(d, func(*world.Region) {
		for i, c := range []struct {
			// worn is how many armour slots are filled, held what the player holds.
			worn int
			held string
			want bool
		}{{4, itemname.IronSword, true}, {3, itemname.IronSword, false}, {4, itemname.Stick, true}, {4, itemname.Bow, false}, {4, "", false}} {
			for j, name := range netheriteArmour {
				s := &stand.items.stacks[standSlot(standSlotArmour+j)]
				if *s = (ItemStack{}); j < c.worn {
					*s = ItemStack{Name: name, Count: 1}
				}
			}
			p.inventory.main[p.inventory.held] = ItemStack{}
			if c.held != "" {
				p.inventory.main[p.inventory.held] = ItemStack{Name: c.held, Count: 1}
			}
			if got := p.fashionShow(stand); got != c.want {
				t.Errorf("case %d: %v", i, got)
			}
		}
	})
}

// TestKelpFuelAward checks that lighting a furnace with dried kelp blocks counts for who looks into
// it, and other fuel does not.
func TestKelpFuelAward(t *testing.T) {
	t.Parallel()
	p, d, at, awards := awardWorld(t)
	pos := world.BlockAt(at)
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, pos, blockname.Furnace, nil) })
	var c *Chest
	waitRegion(t, d, func(r *world.Region) bool { c = p.s.chestAt(r, pos); return c != nil })
	light := func(fuel string) func(*world.Region) {
		return func(r *world.Region) {
			c.items[container.FurnaceInput] = ItemStack{Name: itemname.RawIron, Count: 1}
			c.items[container.FurnaceFuel] = ItemStack{Name: fuel, Count: 2}
			c.furnace.SetBurnTime(0, 0)
			c.tickFurnace(r, pos)
			if !c.furnace.Lit() {
				t.Errorf("%s does not burn", fuel)
			}
		}
	}
	wantAwards(t, "nobody looks", awards(light(blockname.DriedKelpBlock)))
	onRegion(d, func(*world.Region) { c.viewers = append(c.viewers, p) })
	wantAwards(t, "kelp", awards(light(blockname.DriedKelpBlock)), protocol.AchievementAlternativeFuel)
	wantAwards(t, "coal", awards(light(itemname.Coal)))
	onRegion(d, func(*world.Region) { c.viewers = nil })
}

// TestConduitAward checks that a conduit counts from its second look at a whole frame on.
func TestConduitAward(t *testing.T) {
	t.Parallel()
	p, _, at, awards := awardWorld(t)
	pos := world.BlockAt(at).Add(cube.Pos{0, 3, 0})
	c := &Conduit{s: p.s, target: conduitNoTarget}
	look := func(r *world.Region) { c.timer = 0; c.TickBlockEntity(r, pos) }
	wantAwards(t, "no frame", awards(look))
	wantAwards(t, "first look", awards(func(r *world.Region) {
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				for dz := -1; dz <= 1; dz++ {
					setNamed(t, p, r, pos.Add(cube.Pos{dx, dy, dz}), blockname.Water, nil)
				}
			}
		}
		for _, off := range conduitFrame {
			setNamed(t, p, r, pos.Add(off), blockname.Prismarine, nil)
		}
		look(r)
	}))
	wantAwards(t, "second look", awards(look), protocol.AchievementMoskstraumen)
}

// TestSculkAward checks that a catalyst taking a mob's death counts for the player who hurt it.
func TestSculkAward(t *testing.T) {
	t.Parallel()
	p, d, at, awards := awardWorld(t)
	hit, own := awardMob(t, p, d, entityname.Zombie, at), awardMob(t, p, d, entityname.Zombie, at)
	wantAwards(t, "nobody hurt it", awards(func(r *world.Region) { own.awardSpread(r) }))
	wantAwards(t, "player hurt it", awards(func(r *world.Region) {
		// More than the sun's fire does: a hit no stronger than the last is lost for half a second.
		hit.hurt(5, p, DamageEntityAttack)
		hit.awardSpread(r)
	}), protocol.AchievementItSpreads)
}

// TestCrafterAward checks that a crafter thrown out by a crafter counts near it, outside creative.
func TestCrafterAward(t *testing.T) {
	t.Parallel()
	p, _, at, awards := awardWorld(t)
	pos := world.BlockAt(at)
	for _, c := range []struct {
		// name is the case, off how far the crafter is along x, mode the player's.
		name string
		off  int
		mode int32
		want []int32
	}{
		{"beside", 1, GameModeSurvival, []int32{protocol.AchievementCraftersCraftingCrafters}},
		{"creative", 1, GameModeCreative, nil},
		{"8 blocks", 8, GameModeSurvival, []int32{protocol.AchievementCraftersCraftingCrafters}},
		{"9 blocks", 9, GameModeSurvival, nil},
	} {
		p.gameMode = c.mode
		wantAwards(t, c.name, awards(func(r *world.Region) { awardCrafter(r, pos.Add(cube.Pos{c.off, 0, 0})) }), c.want...)
	}
}
