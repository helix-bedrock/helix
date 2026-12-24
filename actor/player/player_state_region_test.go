package player

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// TestShotFromOtherRegion has the arrows of a player who is in another region by now hit a player who wears Thorns
// and kill a mob, while the shooter goes on in its own region: what the hits do to the shooter happens there. Run
// with -race it shows any touch of the shooter from the wrong region.
func TestShotFromOtherRegion(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	rules := *p.s.ruleSet.Load()
	rules.PVP = true
	p.s.ruleSet.Store(&rules)
	far := mcdb.ChunkPos{200, 0}
	defer d.KeepLoaded(world.Chunks(far), true).Release()
	at := mgl32.Vec3{200*16 + 8, posHeight, 8}
	q := &Player{s: p.s, gameMode: GameModeSurvival, abilities: DefaultAbilities(), attributes: DefaultAttributes()}
	q.entity = d.NewEntity(world.EntityConfig{UniqueID: 1 << 30, RuntimeID: 1 << 30, Pos: at})
	for _, pl := range []*Player{p, q} {
		pl.flush = func() {}
		pl.unsent = func(packet.Packet) {}
		pl.attributes.set(attrHealth, 20)
		pl.rng = rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a test's dice
	}
	q.inventory.armor[armorChest] = ItemStack{Name: itemname.IronChestplate, Count: 1}.WithEnchant(item.EnchantThorns, 12)
	d.Add(q.entity)
	var o *Mob
	regiontest.Run(d, far, func(r *world.Region) {
		var ok bool
		if o, ok = p.s.newMob("minecraft:skeleton", at.Add(mgl32.Vec3{2, 0, 0}), 0, definition.InitSpawned, ""); !ok || !o.spawn(r, SpawnCommand) {
			t.Error("no skeleton")
		}
	})
	regiontest.Wait(t, d, far, func(r *world.Region) bool { return q.entity.Region() == r && o.entity.Region() == r })
	freeze(d)
	runIn(t, d, func(r *world.Region) {
		if q.entity.Region() == r {
			t.Error("one region has both")
		}
		p.publishState()
	})
	spec, ok := p.s.ProjectileSpec(nameArrow)
	if !ok {
		t.Fatal("no arrow")
	}
	// The shooter's own region changes it all the while.
	running, stop, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	d.RunAt(mcdb.ChunkPos{}, func(*world.Region) {
		defer close(stopped)
		close(running)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.DiamondSword, Count: 1, Meta: int16(i % 2)} //nolint:gosec // small
			p.hurts.stamp++
			p.gameMode = GameModeSurvival
			p.attributes.set(attrHealth, 20)
			p.attributes.set(attrLuck, float32(i%3))
			p.move.fall = float32(i)
			p.publishState()
		}
	})
	<-running
	regiontest.Run(d, far, func(r *world.Region) {
		arrow := func() *Projectile {
			a := p.s.newProjectile(spec, at, mgl32.Vec3{1, 0, 0}, 3, p)
			a.entity = q.entity // only its region is asked for
			return a
		}
		arrow().hitPlayer(q, q.feet().Sub(mgl32.Vec3{0, 0, 1}))
		if q.Health() >= 20 {
			t.Error("the arrow did not hurt")
		}
		for range 40 {
			o.m.SetHealth(0.5)
			arrow().hitMob(o, o.entity.Position().Sub(mgl32.Vec3{0, 0, 1}))
			if o.m.Dead() {
				break
			}
		}
		if !o.m.Dead() || o.killer() != p {
			t.Errorf("skeleton dead %v, killer %v", o.m.Dead(), o.killer())
		}
	})
	close(stop)
	<-stopped
	runIn(t, d, func(*world.Region) {
		if p.Health() != 20 || p.hurts.mob != behavior.NoID && p.hurts.mob != 0 {
			t.Errorf("before its own tick the shooter has %v health and hurt %v", p.Health(), p.hurts.mob)
		}
		p.runQueued()
		if p.Health() >= 20 {
			t.Error("Thorns did not strike back")
		}
		if p.hurts.mob != o.m.ID() {
			t.Error("the shooter does not know what it hurt")
		}
	})
}

// TestFarKillerLoots has a player kill mobs in another region: the Looting of what it holds counts all the same.
func TestFarKillerLoots(t *testing.T) {
	p, d := machineWorld(t)
	p.s.setUpMobs()
	var err error
	if p.s.entityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	far := mcdb.ChunkPos{200, 0}
	defer d.KeepLoaded(world.Chunks(far), true).Release()
	at := mgl32.Vec3{200*16 + 8, posHeight, 8}
	freeze(d)
	const level = 1000
	runIn(t, d, func(*world.Region) {
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.DiamondSword, Count: 1}.WithEnchant(item.EnchantLooting, level)
		p.publishState()
	})
	flesh := 0
	var zombies []*Mob
	regiontest.Run(d, far, func(r *world.Region) {
		if p.inRegion(r) {
			t.Error("one region has both")
		}
		for range 5 {
			o, ok := p.s.newMob(entityname.Zombie, at, 0, definition.InitSpawned, "")
			if !ok || !o.spawn(r, SpawnCommand) {
				t.Fatal("no zombie")
			}
			zombies = append(zombies, o)
		}
	})
	regiontest.Run(d, far, func(*world.Region) {
		for _, o := range zombies {
			o.hurt(level, p, DamageEntityAttack)
			if !o.m.Dead() {
				t.Error("not killed")
			}
		}
	})
	regiontest.Run(d, far, func(r *world.Region) {
		for _, e := range r.AppendEntitiesIn(nil, at[0]-2, at[2]-2, at[0]+2, at[2]+2) {
			if i, ok := e.Owner().(*ItemActor); ok && i.stack.Name == itemname.RottenFlesh {
				flesh += int(i.stack.Count)
			}
		}
	})
	// Five zombies without Looting drop 10 at most.
	if flesh <= 10 {
		t.Errorf("%d rotten flesh with Looting %d", flesh, level)
	}
}

// TestEmoteIDLimit checks an emote ID longer than any real one is not passed on.
func TestEmoteIDLimit(t *testing.T) {
	var heard []string
	p, d := machineWorldOf(t, func(s *Setup) {
		_ = OnEmote(s, func(e *EmoteEvent) {
			heard = append(heard, e.Emote)
			e.Cancel()
		}, Normal)
	})
	p.attributes.set(attrHealth, 20)
	const id = "4c8ae710-df2e-47cd-814d-cc7bf21a3d67"
	runIn(t, d, func(*world.Region) {
		handleEmote(p, &packet.Emote{EntityRuntimeID: p.runtimeID, EmoteID: strings.Repeat("a", maxEmoteID+1)})
		handleEmote(p, &packet.Emote{EntityRuntimeID: p.runtimeID, EmoteID: id})
	})
	if len(heard) != 1 || heard[0] != id {
		t.Errorf("%d emotes passed on, want only the real one", len(heard))
	}
}
