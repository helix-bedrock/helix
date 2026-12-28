package village_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// claimEnv is an engine with one bed, a player near it and the dwellers of mobs.
type claimEnv struct {
	oneBedEnv
	mobs map[behavior.ID]*claimer
}

func (e *claimEnv) Dweller(_ *world.Region, id behavior.ID) (village.Dweller, bool) {
	d, ok := e.mobs[id]
	return d, ok
}

func (*claimEnv) PlayerNear(*world.Region, behavior.Box) bool           { return true }
func (*claimEnv) MobsSpawn() bool                                       { return false }
func (*claimEnv) BlockSpot(*world.Region, cube.Pos) behavior.Vec3       { return behavior.Vec3{} }
func (*claimEnv) LevelEvent(*world.Region, int32, int32, behavior.Vec3) {}
func (*claimEnv) Sound(*world.Region, string, behavior.Vec3)            {}

// claimer is a dweller of a role that remembers whether it has a bed.
type claimer struct {
	seeker
	role string
	bed  bool
}

func (c *claimer) Role() string          { return c.role }
func (*claimer) HealthValue() float32    { return 1 }
func (*claimer) HeadY() float32          { return 1 }
func (*claimer) BodySpot() behavior.Vec3 { return behavior.Vec3{} }
func (*claimer) Baby() bool              { return false }
func (*claimer) Nitwit() bool            { return false }
func (*claimer) Locked() bool            { return false }
func (*claimer) Profession() string      { return "" }

func (c *claimer) SetPOI(kind village.Kind, _ behavior.POI, ok bool) {
	if kind == village.Bed {
		c.bed = ok
	}
}

// TestOnlyInhabitantsClaim checks the golem, the cat and the raider that joined a village first
// leave its bed to the villager.
func TestOnlyInhabitantsClaim(t *testing.T) {
	t.Parallel()
	at := cube.Pos{5, 70, 5}
	near := behavior.Vec3{X: float32(at[0]), Y: float32(at[1]), Z: float32(at[2])}
	e := &claimEnv{oneBedEnv: oneBedEnv{at: at, def: &village.Def{Kind: village.Bed, Capacity: 1}}, mobs: map[behavior.ID]*claimer{}}
	roles := []string{village.RoleDefender, village.RolePassive, village.RoleHostile, village.RoleInhabitant}
	for i, role := range roles {
		id := behavior.ID(i + 1)
		e.mobs[id] = &claimer{seeker: seeker{id: id, pos: near}, role: role}
	}
	m := village.NewManager(e, nil, func(int32) int32 { return 0 })
	home := mcdb.ChunkPos{int32(at[0] >> 4), int32(at[2] >> 4)}
	regiontest.Ticks(t, regiontest.OpenFlat(t, regtest.Vanilla(t), nil), home, 3*village.ClaimEvery+60, func(r *world.Region) {
		for i := range roles {
			d := e.mobs[behavior.ID(i+1)]
			m.DwellerTick(r, d, d.role == village.RoleInhabitant, true)
		}
		m.ChunkTick(r, home)
	})
	for _, d := range e.mobs {
		if want := d.role == village.RoleInhabitant; d.bed != want {
			t.Errorf("%s has a bed: %v, want %v", d.role, d.bed, want)
		}
	}
}
