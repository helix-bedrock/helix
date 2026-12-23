package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
)

// TestPatrolKeepsOffVillages checks a patrol does not spawn near a player who is in a village or
// close to one, and does near a player in the wild.
func TestPatrolKeepsOffVillages(t *testing.T) {
	t.Parallel()
	p, d, mgr := raidWorld(t, func(*Setup) {})
	onRegion(d, func(r *world.Region) {
		v, _ := mgr.NearestView(vec(p.feet()), -1)
		edge, y := v.Bounds().Max, p.feet()[1]
		// The distance and border of pillager_patrol's spawn rule.
		const dist, border = 48, 32
		for _, one := range []struct {
			what string
			// out is how far past the village the player is, and away how far from the player
			// the patrol would come.
			out, away float32
			kept      bool
		}{
			{"in the village", -1, 30, true},
			{"close to the village", border - 2, 30, true},
			{"far from the player", -1, dist + 5, false},
			{"in the wild", border + 5, 30, false},
		} {
			at := mgl32.Vec3{edge.X + one.out, y, edge.Z - 1}
			p.entity.Apply(world.Movement{Pos: positionAt(at)})
			p.publishState()
			w := spawnWorld{s: p.s, r: r, d: d}
			from := path.Pos{X: floor32(at[0] + one.away), Y: floor32(y), Z: floor32(at[2])}
			if got := w.PlayerInVillage(from, dist, border); got != one.kept {
				t.Errorf("%s: kept away %v", one.what, got)
			}
		}
	})
}

// TestPatrolCaptain checks a captain wears the ominous banner and always drops it, and an
// ominous bottle only to a player who kills it, as measured on BDS.
func TestPatrolCaptain(t *testing.T) {
	t.Parallel()
	p, d, _ := raidWorld(t, func(*Setup) {})
	var err error
	if p.s.entityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	// promote is the event of a patrol's first pillager in the spawn rules.
	const promote = "minecraft:promote_to_patrol_captain"
	at := p.feet().Add(mgl32.Vec3{20, 1, 0})
	for _, by := range []*Player{p, nil} {
		m, ok := p.s.SpawnMobEvent(d, entityname.Pillager, at, 0, promote)
		if !ok {
			t.Fatal("no pillager")
		}
		waitRegion(t, d, func(*world.Region) bool { return m.entity.Region() != nil })
		waitTicks(t, d, 2)
		onRegion(d, func(*world.Region) {
			worn := m.items.stacks[mob.EquipChest]
			if kind, _ := tagInt(worn.Tag, bannerTypeTag); worn.Name != itemname.Banner || kind != BannerOminous {
				t.Errorf("a captain wears %+v", worn)
			}
			if !m.m.Flags().Has(state.FlagCaptain) {
				t.Error("not shown as a captain")
			}
			m.hurt(1000, by, DamageEntityAttack)
		})
		banners, bottles := 0, 0
		waitTicks(t, d, 2)
		onRegion(d, func(r *world.Region) {
			for _, e := range r.AppendEntities(nil) {
				i, ok := e.Owner().(*ItemActor)
				if !ok {
					continue
				}
				switch i.stack.Name {
				case itemname.Banner:
					banners++
				case itemname.OminousBottle:
					bottles++
					if i.stack.Meta < 0 || i.stack.Meta > 4 {
						t.Errorf("a bottle of level %d", i.stack.Meta)
					}
				}
				i.entity.Remove()
			}
		})
		want := 0
		if by != nil {
			want = 1
		}
		if banners != 1 || bottles != want {
			t.Errorf("dropped %d banners and %d bottles, want 1 and %d", banners, bottles, want)
		}
	}
}
