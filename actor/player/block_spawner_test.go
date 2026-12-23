package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestSpawnerActors sets a spawner to what is no mob: it makes the real thing, as a mob spawner does on BDS
// 1.26.70, and counts those of its type around it.
func TestSpawnerActors(t *testing.T) {
	t.Parallel()
	p, d := summonWorld(t)
	onRegion(d, func(r *world.Region) {
		for _, typ := range []string{
			entityname.Tnt, entityname.EnderCrystal, entityname.Arrow, entityname.Snowball, entityname.Boat, entityname.ChestBoat,
			entityname.Minecart, entityname.WitherSkull, nameEvokerFang, leashKnotID, entityname.XpOrb,
		} {
			pos := cube.Pos{8, 100, 8}
			sp := p.s.newSpawner()
			sp.entity = typ
			before := sp.nearbyCount(r, pos)
			if !sp.spawnAt(r, pos, mgl32.Vec3{9.5, 100, 9.5}) {
				t.Errorf("%s: nothing spawned", typ)
				continue
			}
			if n := sp.nearbyCount(r, pos) - before; n != 1 {
				t.Errorf("%s: counts %d more around the spawner after a spawn, want 1", typ, n)
			}
		}
		for _, e := range r.AppendEntities(nil) {
			if o, ok := e.Owner().(*Mob); ok {
				t.Errorf("%s was made as a mob", o.Type())
			}
		}
	})
}

// TestSpawnerShortLived sets a spawner to what lacks something without its maker (an angler, an item, a
// potion). The sizes of the flames and the ticks each lives are measured on BDS 1.26.70.
func TestSpawnerShortLived(t *testing.T) {
	t.Parallel()
	p, d := summonWorld(t)
	freeze(d)
	table, err := fall.New(p.s.reg.Blocks, func(uint32, cube.Face) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	onRegion(d, func(r *world.Region) {
		p.s.SetFalling(table)
		for x := 8; x <= 10; x++ {
			for z := 8; z <= 10; z++ {
				setNamed(t, p, r, cube.Pos{x, 100, z}, blockname.Stone, nil)
			}
		}
	})
	for _, tt := range []struct {
		typ           string
		width, height float64
		// ticks is how many ticks it lives, 0 when chance or the chunks around decide, none when it never joins.
		ticks int
	}{
		{entityname.LightningBolt, 1, 2, 0}, {entityname.FireworksRocket, 1, 1, 29}, {entityname.AreaEffectCloud, 1, 2, 2}, {entityname.FishingHook, 1, 1, 1},
		{entityname.EyeOfEnderSignal, 1, 1, 81}, {itemname.Painting, 1, 1, 0}, {fallingBlockID, 1, 1, 1}, {itemEntityID, 1, 1, none},
	} {
		onRegion(d, func(r *world.Region) {
			before := len(r.AppendEntities(nil))
			e, ok := p.s.placeActor(r, tt.typ, mgl32.Vec3{9.5, 101, 9.5}, 0, "")
			if !ok || e == nil {
				t.Errorf("%s was not made", tt.typ)
				return
			}
			lo, hi := EntityTarget{e: e}.body(p.s)
			if w, h := math.Ceil(float64(hi[0]-lo[0])), math.Ceil(float64(hi[1]-lo[1])); w != tt.width || h != tt.height {
				t.Errorf("%s: flames for %v by %v, want %v by %v", tt.typ, w, h, tt.width, tt.height)
			}
			if tt.ticks == none {
				if n := len(r.AppendEntities(nil)); n != before {
					t.Errorf("%s joined the world", tt.typ)
				}
				return
			}
			o := e.Owner().(interface{ tick(e *world.Entity) })
			n := 0
			for ; !e.Removed() && n < 200; n++ {
				o.tick(e)
			}
			if tt.ticks != 0 && n != tt.ticks {
				t.Errorf("%s: gone after %d ticks, want %d", tt.typ, n, tt.ticks)
			}
		})
	}
}

// none is a spawner's actor that never joins the world.
const none = -1
