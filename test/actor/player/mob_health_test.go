package player_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// healthRange is a minecraft:health component: one value or a range to roll in.
type healthRange struct{ lo, hi float32 }

// healthOf reads every health component of a definition, its groups' too.
func healthOf(t *testing.T, def *definition.Definition) []healthRange {
	t.Helper()
	var all []healthRange
	read := func(g definition.Group) {
		raw, ok := g[attribute.Health]
		if !ok {
			return
		}
		var c struct {
			Value json.RawMessage `json:"value"`
		}
		var r struct {
			Lo float32 `json:"range_min"`
			Hi float32 `json:"range_max"`
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		if json.Unmarshal(c.Value, &r.Lo) == nil {
			r.Hi = r.Lo
		} else if err := json.Unmarshal(c.Value, &r); err != nil {
			t.Fatal(err)
		}
		all = append(all, healthRange{r.Lo, r.Hi})
	}
	read(def.Components)
	for _, g := range def.Groups {
		read(g)
	}
	return all
}

// TestMobHealth spawns a mob of every type: each is at full health, which is what a health component of its
// definition says. One without such a component has 20 and no maximum.
func TestMobHealth(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	types := 0
	for _, typ := range w.Host.Registry().EntityTypes.All() {
		// A wither fills its health up by itself, to a maximum the difficulty sets.
		if !w.Host.CanSpawnMob(typ.Name) || typ.Name == entityname.Wither {
			continue
		}
		// One at a time, so that none hurts another.
		var o *player.Mob
		w.Run(func(r *world.Region) {
			o, _ = w.Host.SpawnMobEvent(r, typ.Name, mgl32.Vec3{8.5, 200, 8.5}, 0, "")
		})
		if o == nil {
			t.Errorf("%s did not spawn", typ.Name)
			continue
		}
		types++
		w.WaitTicks(t, 1)
		w.Run(func(*world.Region) {
			m := playertest.Mob(o).Brain
			checkHealth(t, typ.Name, m.HealthValue(), m.MaxHealth(), healthOf(t, m.Definition()))
			o.Remove()
		})
	}
	if types < 100 {
		t.Errorf("only %d types spawned", types)
	}
}

// burn is what the sun takes from an undead mob in its first tick.
const burn = 1

// checkHealth reports a mob that is not at the full health of one of its definition's components.
func checkHealth(t *testing.T, typ string, health, most float32, all []healthRange) {
	t.Helper()
	if len(all) == 0 {
		if health != 20 || most != math.MaxFloat32 {
			t.Errorf("%s: %v of %v health, want 20 without a maximum", typ, health, most)
		}
		return
	}
	for _, c := range all {
		if health >= most-burn && most >= c.lo && most <= c.hi {
			return
		}
	}
	t.Errorf("%s: %v of %v health, want all of one of %v", typ, health, most, all)
}
