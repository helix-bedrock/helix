package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestPatrolKeepsOffVillages checks a patrol does not spawn near a player who is in a village or
// close to one, and does near a player in the wild.
func TestPatrolKeepsOffVillages(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	w.Run(func(r *world.Region) {
		v, _ := w.villages.NearestView(w.feet(), -1)
		edge, y := v.Bounds().Max, w.Player.Position()[1]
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
			w.In.Place(at)
			w.In.PublishState()
			b := world.BlockAt(at.Add(mgl32.Vec3{one.away, 0, 0}))
			from := path.Pos{X: int32(b[0]), Y: int32(b[1]), Z: int32(b[2])} //nolint:gosec // block coordinates fit
			if got := w.HostIn.PlayerInVillage(r, from, dist, border); got != one.kept {
				t.Errorf("%s: kept away %v", one.what, got)
			}
		}
	})
}

// TestPatrolCaptain checks a captain wears the ominous banner and always drops it, and an
// ominous bottle only to a player who kills it, as measured on BDS.
func TestPatrolCaptain(t *testing.T) {
	t.Parallel()
	w := openRaid(t, nil)
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	*w.HostIn.EntityLoot = tables
	// promote is the event of a patrol's first pillager in the spawn rules.
	const promote = "minecraft:promote_to_patrol_captain"
	at := w.Player.Position().Add(mgl32.Vec3{20, 1, 0})
	for _, by := range []*player.Player{w.Player, nil} {
		m, ok := w.Host.SpawnMobEvent(w.Dim, entityname.Pillager, at, 0, promote)
		if !ok {
			t.Fatal("no pillager")
		}
		w.Wait(t, func(*world.Region) bool { return m.Entity().Region() != nil })
		w.WaitTicks(t, 2)
		w.Run(func(*world.Region) {
			worn := playertest.Mob(m).Worn(mob.EquipChest)
			if kind, _ := worn.Tag[player.BannerTypeTag].(int32); worn.Name != itemname.Banner || kind != player.BannerOminous {
				t.Errorf("a captain wears %+v", worn)
			}
			if !playertest.Mob(m).Brain.Flags().Has(state.FlagCaptain) {
				t.Error("not shown as a captain")
			}
			m.TakeDamage(1000, player.DamageSource{Cause: player.DamageEntityAttack, Attacker: by})
		})
		banners, bottles := 0, 0
		w.WaitTicks(t, 2)
		w.Run(func(r *world.Region) {
			for _, e := range r.AppendEntities(nil) {
				i, ok := e.Owner().(*player.ItemActor)
				if !ok {
					continue
				}
				switch i.Stack().Name {
				case itemname.Banner:
					banners++
				case itemname.OminousBottle:
					bottles++
					if i.Stack().Meta < 0 || i.Stack().Meta > 4 {
						t.Errorf("a bottle of level %d", i.Stack().Meta)
					}
				}
				i.Entity().Remove()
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
