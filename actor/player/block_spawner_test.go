package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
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
