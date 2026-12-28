package village_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// claimEnv is an engine with one bed, a player near it and the dwellers of mobs.
type claimEnv struct {
	oneBedEnv
	mobs []*claimer
}

func (e *claimEnv) Dweller(_ *world.Region, id behavior.ID) (village.Dweller, bool) {
	for _, d := range e.mobs {
		if d.id == id {
			return d, true
		}
	}
	return nil, false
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

// claimBed is a village's manager in a world with one bed.
type claimBed struct {
	t   *testing.T
	at  behavior.Vec3
	env *claimEnv
	m   *village.Manager
}

func newClaimBed(t *testing.T) *claimBed {
	t.Helper()
	at := cube.Pos{5, 70, 5}
	b := &claimBed{t: t, at: behavior.Vec3{X: float32(at[0]), Y: float32(at[1]), Z: float32(at[2])}}
	table, err := village.Vanilla()
	if err != nil {
		t.Fatal(err)
	}
	bed, _ := table.Lookup(blockname.Bed)
	b.env = &claimEnv{oneBedEnv: oneBedEnv{at: at, def: bed}}
	b.m = village.NewManager(b.env, table, func(int32) int32 { return 0 })
	return b
}

// add puts a mob of the role at the bed.
func (b *claimBed) add(role string, id behavior.ID) *claimer {
	c := &claimer{seeker: seeker{id: id, pos: b.at}, role: role}
	b.env.mobs = append(b.env.mobs, c)
	return c
}

// run ticks the village and its mobs long enough for a claim.
func (b *claimBed) run() {
	b.t.Helper()
	home := mcdb.ChunkPos{int32(b.at.X) >> 4, int32(b.at.Z) >> 4}
	regiontest.Ticks(b.t, regiontest.OpenFlat(b.t, regtest.Vanilla(b.t), nil), home, 3*village.ClaimEvery+60, func(r *world.Region) {
		for _, d := range b.env.mobs {
			b.m.DwellerTick(r, d, d.role == village.RoleInhabitant, true)
		}
		b.m.ChunkTick(r, home)
	})
}

// TestOnlyInhabitantsClaim checks the golem, the cat and the raider that joined a village first leave its bed to
// the villager.
func TestOnlyInhabitantsClaim(t *testing.T) {
	t.Parallel()
	b := newClaimBed(t)
	for i, role := range slices.Backward(roleOrder) {
		b.add(role, behavior.ID(i+1))
	}
	b.run()
	for _, d := range b.env.mobs {
		if want := d.role == village.RoleInhabitant; d.bed != want {
			t.Errorf("%s has a bed: %v, want %v", d.role, d.bed, want)
		}
	}
}

// roleOrder is the roles in the order DWELLERS lists them.
var roleOrder = []string{village.RoleInhabitant, village.RoleDefender, village.RoleHostile, village.RolePassive}

// TestOldClaims checks a bed an older world saved for a golem, a cat or a raider goes to the villager
// that has none, and one saved for a villager stays his while he is not loaded.
func TestOldClaims(t *testing.T) {
	t.Parallel()
	for _, role := range roleOrder {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			b := newClaimBed(t)
			holder := b.add(village.RoleInhabitant, 1)
			b.run()
			if !holder.bed {
				t.Fatal("the first villager took no bed")
			}
			st := &regiontest.LevelStore{Keys: map[string][]byte{}}
			if err := b.m.Save(st, mcdb.Overworld); err != nil {
				t.Fatal(err)
			}
			giveRole(t, st, role)
			b = newClaimBed(t)
			if err := b.m.Load(st, mcdb.Overworld); err != nil {
				t.Fatal(err)
			}
			other := b.add(village.RoleInhabitant, holder.id+1)
			b.run()
			if want := role != village.RoleInhabitant; other.bed != want {
				t.Errorf("the villager got the bed: %v, want %v", other.bed, want)
			}
		})
	}
}

// giveRole moves the saved inhabitants to another role's list.
func giveRole(t *testing.T, st *regiontest.LevelStore, role string) {
	t.Helper()
	for key, raw := range st.Keys {
		var tag map[string]any
		if err := nbt.UnmarshalEncoding(raw, &tag, nbt.LittleEndian); err != nil {
			t.Fatal(err)
		}
		lists, ok := tag[nbtkey.VillageDwellers].([]any)
		if !ok || !strings.HasPrefix(key, mcdb.LevelPrefixVillageIn(mcdb.Overworld)) {
			continue
		}
		to := slices.Index(roleOrder, role)
		lists[0], lists[to] = lists[to], lists[0]
		raw, err := nbt.MarshalEncoding(tag, nbt.LittleEndian)
		if err != nil {
			t.Fatal(err)
		}
		st.Keys[key] = raw
	}
}
