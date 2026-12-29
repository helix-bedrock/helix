package player

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// reloaded is t after a save and a load, as after a restart, stuck in the block at.
func reloaded(t *testing.T, r *world.Region, shot *Projectile, at cube.Pos) *Projectile {
	t.Helper()
	shot.stuck, shot.stuckAt = true, at
	saved, ok := shot.saveEntity(shot.entity)
	if !ok {
		t.Fatal("not saved")
	}
	id := shot.s.newUniqueID()
	if !shot.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: id, Data: saved.Data}) {
		t.Fatal("not loaded")
	}
	shot.remove(shot.entity)
	back, _ := shot.s.entityByID(r, behavior.ID(id)).(*Projectile)
	if back == nil {
		t.Fatal("the loaded projectile is not there")
	}
	return back
}

// ownerWorld is machineWorld, standing still, with the player in it.
func ownerWorld(t *testing.T) (*Player, *world.Dimension) {
	t.Helper()
	p, d := machineWorld(t)
	freeze(d)
	p.uniqueID, p.flush = p.s.newUniqueID(), func() {}
	p.entity = d.NewEntity(world.EntityConfig{UniqueID: p.uniqueID, RuntimeID: p.s.runtimeIDs.Add(1), Pos: mgl32.Vec3{8, 90, 8}, Owner: p})
	d.Add(p.entity)
	p.s.global = &global{}
	p.s.global.list.Store(&[]*Player{p})
	return p, d
}

// TestTridentKeepsOwner checks a loyal trident stuck in a block comes back to who threw it after it was saved and
// loaded, into the slot it left, and that no other player may take it while its owner is online.
func TestTridentKeepsOwner(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	other := &Player{s: p.s, uniqueID: p.s.newUniqueID()}
	p.s.global.list.Store(&[]*Player{p, other})
	onRegion(d, func(r *world.Region) {
		spec, _ := p.s.projectileSpec(entityname.ThrownTrident, "")
		at := p.entity.Position()
		shot := p.s.SpawnProjectile(r.Dimension(), spec, at, mgl32.Vec3{0, 0, 1}, spec.Power, p)
		shot.carryTrident(ItemStack{Name: itemname.Trident, Count: 1, Tag: map[string]any{"ench": []any{map[string]any{"id": item.EnchantLoyalty, "lvl": int16(3)}}}})
		shot.slot = 7
		back := reloaded(t, r, shot, world.BlockAt(at))
		if back.pickedUpBy(r, back.entity, other) {
			t.Fatal("another player took a loyal trident")
		}
		back.stuckTicks = projectile.TridentReturnAfter
		if !back.tridentReturns(r, back.entity) {
			t.Fatal("the trident does not come back to its owner")
		}
		for n := 0; !back.gone && n < 200; n++ {
			back.tridentReturns(r, back.entity)
		}
		if got := p.inventory.main[shot.slot]; got.Name != itemname.Trident {
			t.Errorf("slot %d holds %v, want the trident", shot.slot, got)
		}
	})
}

// TestMobShotIsNobodys checks nobody picks up what a mob shot, before or after a save, that a mob's trident goes
// away and that a mob's arrow flies with the power its definition gives a mob's.
func TestMobShotIsNobodys(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	onRegion(d, func(r *world.Region) {
		for _, id := range []string{nameArrow, entityname.ThrownTrident} {
			spec, _ := p.s.projectileSpec(id, "")
			at := p.entity.Position()
			shot := p.s.SpawnProjectile(r.Dimension(), spec, at, mgl32.Vec3{0, 0, 1}, spec.Power, nil)
			shot.fromMob = true
			back := reloaded(t, r, shot, world.BlockAt(at))
			if back.pickedUpBy(r, back.entity, p) {
				t.Errorf("%s: picked up", id)
			}
			if back.staysStuck() {
				t.Errorf("%s: stays for ever", id)
			}
		}
	})
	if mob, _ := p.s.projectileSpec(nameArrow, arrowGroupMob); mob.Power != 1.6 {
		t.Errorf("a mob's arrow flies at %v, want 1.6", mob.Power)
	}
}

// TestArrowSavesBow checks an arrow keeps its shooter, its bow's enchantments and its part of the definition, and
// that one from a bow with Infinity is cleared by anyone, for nothing.
func TestArrowSavesBow(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	onRegion(d, func(r *world.Region) {
		spec, _ := p.s.projectileSpec(nameArrow, arrowGroupPlayer)
		at := p.entity.Position()
		shot := p.s.SpawnProjectile(r.Dimension(), spec, at, mgl32.Vec3{0, 0, 1}, spec.Power, p)
		shot.power, shot.punch, shot.pickup = 5, punchPerLevel, arrowPickupInfinity
		shot.setFlame()
		back := reloaded(t, r, shot, world.BlockAt(at))
		back.findOwner(r)
		if back.owner != p || back.power != 5 || back.punch != punchPerLevel || !back.flame || back.fireTicks == 0 || back.spec.Group != arrowGroupPlayer {
			t.Errorf("came back owner %v power %d punch %v flame %v group %q", back.owner == p, back.power, back.punch, back.flame, back.spec.Group)
		}
		if saved, _ := back.saveEntity(back.entity); saved.Data[ownerIDTag] != p.uniqueID || saved.Data[nbtkey.OnGround] != uint8(1) {
			t.Errorf("saved owner %v on ground %v", saved.Data[ownerIDTag], saved.Data[nbtkey.OnGround])
		}
		if !back.pickedUpBy(r, back.entity, p) || p.inventory.freeSlot() != 1 {
			t.Error("an Infinity arrow is not cleared for nothing")
		}
	})
}

// TestMobArrowDamageByDifficulty checks how often a skeleton's arrow at the speed it has after some ten blocks does
// 3 damage or less: about 31, 16 and 5 of 100 hits on BDS on easy, normal and hard, where a few of the bows had
// Power. A mob's crossbow and a player's bow do not ask the difficulty.
func TestMobArrowDamageByDifficulty(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a test
	t.Parallel()
	p := testPlayer(t)
	const shots, speed = 20000, 1.5
	low := func(group string, difficulty int32) float64 {
		spec, ok := p.s.projectileSpec(nameArrow, group)
		if !ok {
			t.Fatalf("no arrow for %s", group)
		}
		n := 0
		for range shots {
			if spec.Damage(rnd, speed, 0, false, difficulty) <= 3 {
				n++
			}
		}
		return float64(n) / shots
	}
	for difficulty, want := range map[int32]float64{1: 0.33, 2: 0.19, 3: 0.09} {
		if got := low(arrowGroupMob, difficulty); math.Abs(got-want) > 0.03 {
			t.Errorf("difficulty %d: %.3f of the arrows do 3 or less, want about %.2f", difficulty, got, want)
		}
	}
	for _, group := range []string{arrowGroupMobCrossbow, arrowGroupPlayer} {
		if got := low(group, DifficultyHard); got != 1 {
			t.Errorf("%s: %.3f of the arrows do 3 or less, want all", group, got)
		}
	}
}

// TestLoadedPearlMovesNobody checks a pearl moves its thrower where it lands, and that one saved and loaded since
// (a restart, or its chunk unloaded and loaded again) moves nobody, its thrower online, as on BDS.
func TestLoadedPearlMovesNobody(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	onRegion(d, func(r *world.Region) {
		spec, _ := p.s.projectileSpec(entityname.EnderPearl, "")
		start := p.entity.Position()
		shot := p.s.SpawnProjectile(r.Dimension(), spec, start, mgl32.Vec3{0, -1, 0}, spec.Power, p)
		back := reloaded(t, r, shot, world.BlockAt(start))
		back.findOwner(r)
		if back.owner != p {
			t.Fatal("the loaded pearl does not know its thrower")
		}
		back.teleportOwner(r, start.Add(mgl32.Vec3{3, 0, 0}))
		if got := p.entity.Position(); got != start {
			t.Errorf("a loaded pearl moved its thrower to %v", got)
		}
		fresh := p.s.SpawnProjectile(r.Dimension(), spec, start, mgl32.Vec3{0, -1, 0}, spec.Power, p)
		to := start.Add(mgl32.Vec3{3, 0, 0})
		fresh.teleportOwner(r, to)
		if got := p.entity.Position(); got == start {
			t.Errorf("a thrown pearl left its thrower at %v, want near %v", got, to)
		}
	})
}

// TestReturningTridentHangsAfterLoad is as measured on BDS 1.26.70: a loyal trident flying
// back from a wall when it is saved keeps the wall's block and point; read back with its owner
// gone, that block holds it where it is, in mid-air, and nothing ends it.
func TestReturningTridentHangsAfterLoad(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	wall := cube.Pos{8, 90, 14}
	face := mgl32.Vec3{float32(wall[0]) + 0.5, float32(wall[1]) + 0.5, float32(wall[2])}
	var shot *Projectile
	onRegion(d, func(r *world.Region) {
		stone, _ := p.s.reg.Blocks.Block(blockname.Stone)
		r.SetBlock(wall, 0, stone)
		spec, _ := p.s.projectileSpec(entityname.ThrownTrident, "")
		// Out in the air on its way back, away from the wall, as BDS saved it.
		shot = p.s.SpawnProjectile(r.Dimension(), spec, face.Sub(mgl32.Vec3{0, 0, 3}), mgl32.Vec3{0, 0, 1}, spec.Power, p)
		shot.carryTrident(ItemStack{Name: itemname.Trident, Count: 1, Tag: map[string]any{"ench": []any{map[string]any{"id": item.EnchantLoyalty, "lvl": int16(3)}}}})
	})
	onRegion(d, func(r *world.Region) {
		shot.lie(wall, face)
		shot.entity.Apply(world.Movement{Pos: shot.entity.Position(), Rot: shot.rot, OnGround: true, Tick: shot.entity.Tick()})
		shot.stuckTicks = projectile.TridentReturnAfter
		for range projectile.TridentReturnAfter {
			if !shot.tridentReturns(r, shot.entity) {
				t.Fatal("the trident does not fly back")
			}
		}
		saved, ok := shot.saveEntity(shot.entity)
		if !ok {
			t.Fatal("not saved")
		}
		shot.remove(shot.entity)
		p.s.global.list.Store(&[]*Player{})
		id := p.s.newUniqueID()
		if !p.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: id, Data: saved.Data}) {
			t.Fatal("not loaded")
		}
		back, _ := p.s.entityByID(r, behavior.ID(id)).(*Projectile)
		if back == nil {
			t.Fatal("the loaded trident is not there")
		}
		at := back.entity.Position()
		for range projectileLife / 10 {
			back.tick(back.entity)
		}
		if back.gone || back.entity.Position() != at {
			t.Errorf("gone %v at %v, want it hanging at %v", back.gone, back.entity.Position(), at)
		}
	})
}

// TestLoadedArrowSettles is as measured on BDS 1.26.70: an arrow read from a save is pushed
// out of the blocks its box is in on its first tick. Half in the side of a wall it moves
// 0.125 out and stays stuck; across the line between two blocks of that wall, or in a
// ceiling, the push is up or down, which takes it off the ground: it falls to the floor.
func TestLoadedArrowSettles(t *testing.T) {
	t.Parallel()
	const floorY, wallZ, ceilingY = 100, 12, 104
	for _, c := range []struct {
		name   string
		pos    mgl32.Vec3
		at     cube.Pos
		wantY  float32
		wantZ  float32
		staysY bool
	}{
		{"side", mgl32.Vec3{3.5, 102.1459, wallZ}, cube.Pos{3, 102, wallZ}, 102.1459, wallZ - 0.125, true},
		{"across", mgl32.Vec3{3.5, 101.9058, wallZ}, cube.Pos{3, 101, wallZ}, floorY + 1, wallZ - 0.125, false},
		{"ceiling", mgl32.Vec3{5.5, ceilingY, 9.5}, cube.Pos{5, ceilingY, 9}, floorY + 1, 9.5, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p, d := ownerWorld(t)
			onRegion(d, func(r *world.Region) {
				stone, _ := p.s.reg.Blocks.Block(blockname.Stone)
				for x := 2; x <= 6; x++ {
					for z := 8; z <= wallZ; z++ {
						r.SetBlock(cube.Pos{x, floorY, z}, 0, stone)
					}
					for y := floorY + 1; y < ceilingY; y++ {
						r.SetBlock(cube.Pos{x, y, wallZ}, 0, stone)
					}
				}
				r.SetBlock(cube.Pos{5, ceilingY, 9}, 0, stone)
				spec, _ := p.s.projectileSpec(nameArrow, "")
				shot := p.s.newProjectile(spec, c.pos, mgl32.Vec3{0, 0, 1}, 0, nil)
				shot.add(d)
				shot.lie(c.at, c.pos)
				shot.entity.Apply(world.Movement{Pos: c.pos, Rot: shot.rot, OnGround: true, Tick: shot.entity.Tick()})
				back := reloaded(t, r, shot, c.at)
				for range 40 {
					back.tick(back.entity)
				}
				got := back.entity.Position()
				if back.gone || got[1] != c.wantY || got[2] != c.wantZ || !back.stuck {
					t.Errorf("gone %v stuck %v at %v, want stuck at y %v z %v", back.gone, back.stuck, got, c.wantY, c.wantZ)
				}
			})
		})
	}
}
