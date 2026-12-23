package player

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestPearlIntoEndGateway throws a pearl at an end gateway in the End: the pearl stops on
// it, the thrower lands in it and the gateway sends them to its exit.
func TestPearlIntoEndGateway(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.s.end = d
	at, exit := cube.Pos{4, -1, 8}, cube.Pos{11, -2, 11}
	var g *EndGateway
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, blockname.EndGateway, nil)
		be, _ := r.BlockEntity(at)
		g, _ = be.(*EndGateway)
	})
	if g == nil {
		t.Fatal("no gateway block entity")
	}
	spec, _ := p.s.projectileSpec(nameEnderPearl, "")
	var pearl *Projectile
	runIn(t, d, func(r *world.Region) {
		g.SetExit(r, at, exit)
		pearl = p.s.SpawnProjectile(r.Dimension(), spec, mgl32.Vec3{4.5, -0.5, 5.5}, mgl32.Vec3{0, 0, 1}, spec.Power, p)
	})
	want := mgl32.Vec3{11.5, -1, 11.5}
	waitRegion(t, d, func(*world.Region) bool {
		return pearl.gone && p.entity.Position().Sub(mgl32.Vec3{0, posHeight, 0}) == want
	})
}

// TestItemThroughEndPortal drops an item into an end portal in the End: it comes out at
// the overworld's spawn. The test's one dimension stands in for both, so the item only
// moves to the spawn.
func TestItemThroughEndPortal(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.s.end, p.s.overworld = d, d
	blocks, err := portal.NewBlocks(p.s.reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	p.s.portals = &portal.Portals{Blocks: blocks}
	p.s.level.Spawn = [3]int32{10, -1, 10}
	at := cube.Pos{4, -1, 4}
	var item *ItemActor
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, blockname.EndPortal, nil)
		item = p.s.spawnItem(r.Dimension(), ItemStack{Name: "minecraft:emerald", Count: 1}, mgl32.Vec3{4.5, 0.5, 4.5}, mgl32.Vec3{}, 0, 0)
	})
	waitRegion(t, d, func(*world.Region) bool { return item.taken })
	waitRegion(t, d, func(r *world.Region) bool {
		for _, e := range r.AppendEntitiesIn(nil, 9, 9, 12, 12) {
			if _, ok := e.Owner().(*ItemActor); ok {
				return true
			}
		}
		return false
	})
}

// TestThroughNetherPortal puts what is not alive into a nether portal: it comes out of the
// recorded portal as far along it as it stood in the first, turned by a quarter as the two
// face different ways, and is held there by its cooldown. With no portal to come out of it
// stays. The test's one dimension stands in for both, and counts as the Nether.
func TestThroughNetherPortal(t *testing.T) {
	t.Parallel()
	for name, spawn := range map[string]func(s *Host, d *world.Dimension, at mgl32.Vec3) *world.Entity{
		"item": func(s *Host, d *world.Dimension, at mgl32.Vec3) *world.Entity {
			return s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 1}, at.Add(mgl32.Vec3{0, 0.4, 0}), mgl32.Vec3{}, 100, 0).entity
		},
		"chest minecart": func(s *Host, d *world.Dimension, at mgl32.Vec3) *world.Entity {
			return s.SpawnMinecart(d, nameChestMinecart, at.Add(mgl32.Vec3{0, 0.4, 0})).entity
		},
		"minecart": func(s *Host, d *world.Dimension, at mgl32.Vec3) *world.Entity {
			return s.SpawnMinecart(d, nameMinecart, at.Add(mgl32.Vec3{0, 0.4, 0})).entity
		},
	} {
		for _, exit := range []bool{true, false} {
			t.Run(fmt.Sprint(name, " exit ", exit), func(t *testing.T) {
				t.Parallel()
				p, d := meleeScene(t)
				p.s.overworld, p.s.nether = d, d
				blocks, err := portal.NewBlocks(p.s.reg.Blocks)
				if err != nil {
					t.Fatal(err)
				}
				recs := &portal.Records{}
				p.s.portals = &portal.Portals{Blocks: blocks, Records: recs}
				recs.Add(mcdb.Nether, portal.Record{Pos: cube.Pos{4, -1, 4}, Span: 2, ZA: 1})
				if exit {
					recs.Add(mcdb.Overworld, portal.Record{Pos: cube.Pos{10, -1, 10}, Span: 2, XA: 1})
				}
				var e *world.Entity
				onRegion(d, func(r *world.Region) {
					for _, at := range []cube.Pos{{4, -1, 4}, {4, -1, 5}, {10, -1, 10}, {11, -1, 10}} {
						if b, ok := r.Block(at.Side(cube.FaceDown), 0); !ok || b == p.s.reg.Blocks.Air() {
							setNamed(t, p, r, at.Side(cube.FaceDown), blockname.Stone, nil)
						}
						setNamed(t, p, r, at, blockname.Portal, map[string]any{statename.PortalAxis: "x"})
					}
					e = spawn(p.s, d, mgl32.Vec3{4.5, -1, 5})
				})
				if !exit {
					time.Sleep(time.Second)
					if e.Removed() {
						t.Fatal("it went although there is no portal to come out of")
					}
					return
				}
				id := e.UniqueID()
				seen := 0
				waitRegion(t, d, func(r *world.Region) bool {
					for _, o := range r.AppendEntitiesIn(nil, 9, 9, 13, 13) {
						if o == e || o.UniqueID() != id {
							continue
						}
						if pos := o.Position(); pos[0] < 10.7 || pos[0] > 11.3 || pos[2] != 10.5 {
							t.Errorf("came out at %v", pos)
						}
						if seen++; seen == 1 && name == "item" && o.Rotation().Yaw != -90 {
							t.Errorf("turned to %v", o.Rotation().Yaw)
						}
					}
					return seen > 10
				})
			})
		}
	}
}

// TestOrbSpread checks a new orb gets BDS's random speed: up to 0.2 either way across and up
// to 0.4 upward.
func TestOrbSpread(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	moved := false
	checked := make(chan struct{})
	look := func(r *world.Region) {
		defer close(checked)
		for _, e := range r.AppendEntitiesIn(nil, -4, -4, 5, 5) {
			o, ok := e.Owner().(*XPOrb)
			if !ok {
				continue
			}
			v := o.body.vel
			if v[0] < -0.2 || v[0] > 0.2 || v[2] < -0.2 || v[2] > 0.2 || v[1] < 0 || v[1] > 0.4 {
				t.Errorf("orb speed %v out of range", v)
			}
			moved = moved || v.Len() > 0
		}
	}
	// No orb ticks, so none falls, while the world is frozen.
	d.Scheduler().Freeze()
	onRegion(d, func(r *world.Region) {
		for range 12 {
			p.s.spawnOrbOrMerge(r, mgl32.Vec3{0.5, 10, 0.5}, 1)
		}
		// Asked for in this turn, it comes once the orbs are in the world.
		d.RunAt(world.ChunkPos(0, 0), look)
	})
	<-checked
	if !moved {
		t.Error("no orb got a speed")
	}
}

// TestOrbSizesStay checks one drop of experience keeps the sizes it splits into, as on BDS,
// while an orb whose unique ID is 13 apart joins at once, with nothing lost.
func TestOrbSizesStay(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	const first, later = 960, 3
	orbs := func(r *world.Region) (list []*XPOrb, values []int32) {
		for _, e := range r.AppendEntitiesIn(nil, 0, 0, 15, 15) {
			if o, ok := e.Owner().(*XPOrb); ok && !o.taken {
				list, values = append(list, o), append(values, o.value)
			}
		}
		slices.Sort(values)
		return list, values
	}
	onRegion(d, func(r *world.Region) { p.s.SpawnExperience(r, mgl32.Vec3{8.5, 10, 8.5}, first) })
	waitRegion(t, d, func(r *world.Region) bool {
		list, got := orbs(r)
		if len(list) == 0 || list[0].ticks == 0 {
			return false
		}
		if !slices.Equal(got, []int32{1, 1, 17, 17, 307, 617}) {
			t.Errorf("orbs of %d: %v", first, got)
			return true
		}
		big := list[slices.IndexFunc(list, func(o *XPOrb) bool { return o.value == 617 })]
		// The new orb looks for others first in two ticks, in the block above it: one
		// thrown up fast would have left that space, so the big orb is held where it is.
		big.body.vel = mgl32.Vec3{}
		// Seven IDs on, the next orb is 13 past the first of the six.
		for range 7 {
			p.s.newUniqueID()
		}
		p.s.SpawnExperience(r, big.entity.Position().Sub(mgl32.Vec3{0.5, 0.5, 0.5}), later)
		return true
	})
	if t.Failed() {
		return
	}
	waitRegion(t, d, func(r *world.Region) bool {
		_, got := orbs(r)
		return slices.Equal(got, []int32{1, 1, 17, 17, 307, 617 + later})
	})
}
