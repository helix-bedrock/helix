package village_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// emptyEnv is an engine without mobs, whose blocks are loaded or not.
type emptyEnv struct {
	village.Env
	// loaded says whether every block is loaded.
	loaded bool
}

// POIAt finds no POI.
func (e *emptyEnv) POIAt(*world.Region, cube.Pos) (*village.Def, bool) { return nil, e.loaded }

// Dweller finds no mob.
func (e *emptyEnv) Dweller(*world.Region, behavior.ID) (village.Dweller, bool) { return nil, false }

// TestUnloadedDwellerStays checks a dweller in a chunk that is not loaded keeps its village and
// its bed however long that takes, and one that is gone from its loaded chunk loses them.
func TestUnloadedDwellerStays(t *testing.T) {
	t.Parallel()
	env := &emptyEnv{}
	m := village.NewManager(env, nil, func(int32) int32 { return 0 })
	in := m.Inside(inside.Open())
	v := in.Settle(1, &village.Def{Kind: village.Bed})
	now := int64(0)
	for range 5 {
		now += 2 * village.InactiveTicks
		if in.DropInactive(nil, v, now) {
			t.Fatal("an unloaded dweller was dropped")
		}
		if dwellers, beds := in.Claims(v); dwellers != 1 || beds != 1 {
			t.Fatal("an unloaded dweller lost its village")
		}
	}
	env.loaded = true
	now += 2 * village.InactiveTicks
	if in.DropInactive(nil, v, now) {
		t.Error("the dweller had no time to load")
	}
	dropped := in.DropInactive(nil, v, now+village.ClaimEvery)
	if dwellers, beds := in.Claims(v); !dropped || dwellers != 0 || beds != 0 {
		t.Error("a dweller that is gone kept its village")
	}
}

// oneBedEnv is an engine without mobs and players, whose only point of interest is a bed.
type oneBedEnv struct {
	emptyEnv
	// at is where the bed stands, def what it is.
	at  cube.Pos
	def *village.Def
	// later is what it is once the test puts it there.
	later *village.Def
}

// POIAt finds the bed at its place.
func (e *oneBedEnv) POIAt(_ *world.Region, p cube.Pos) (*village.Def, bool) {
	if p == e.at {
		return e.def, true
	}
	return nil, true
}

// PlayerNear finds no player.
func (e *oneBedEnv) PlayerNear(*world.Region, behavior.Box) bool { return false }

// seeker is a dweller without a village that looks for points of interest where it stands.
type seeker struct {
	village.Dweller
	id  behavior.ID
	pos behavior.Vec3
}

func (s *seeker) ID() behavior.ID                       { return s.id }
func (s *seeker) Pos() behavior.Vec3                    { return s.pos }
func (*seeker) VillageID() uuid.UUID                    { return uuid.Nil }
func (*seeker) SetVillage(*village.Village)             {}
func (*seeker) SetPOI(village.Kind, behavior.POI, bool) {}

// TestScanOutOfReachGivenUp checks the scan of a dweller whose chunk stopped ticking does not hold
// up the scans of the others for good.
func TestScanOutOfReachGivenUp(t *testing.T) {
	t.Parallel()
	at := cube.Pos{5, 70, 5}
	near := behavior.Vec3{X: float32(at[0]), Y: float32(at[1]), Z: float32(at[2])}
	m := village.NewManager(&oneBedEnv{at: at, def: &village.Def{Kind: village.Bed}}, nil, func(int32) int32 { return 0 })
	const away, here = 1, 2
	m.Submit(away, behavior.Vec3{X: 1000, Y: near.Y, Z: 1000}, 0)
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	home := mcdb.ChunkPos{int32(at[0] >> 4), int32(at[2] >> 4)}
	regiontest.Ticks(t, d, home, 60, func(r *world.Region) {
		m.DwellerTick(r, &seeker{id: here, pos: near}, true, false)
		m.ChunkTick(r, home)
	})
	if _, ok := m.Nearest(near, 64); !ok {
		t.Error("the scan of the dweller that is there was never made")
	}
}

// TestLoneDwellerFindsItsBed checks a dweller that asks only now and then, with nobody else around,
// has its search made and not given up for the time since the last one asked.
func TestLoneDwellerFindsItsBed(t *testing.T) {
	t.Parallel()
	at := cube.Pos{5, 70, 5}
	near := behavior.Vec3{X: float32(at[0]), Y: float32(at[1]), Z: float32(at[2])}
	bed := &oneBedEnv{at: at, later: &village.Def{Kind: village.Bed}}
	m := village.NewManager(bed, nil, func(int32) int32 { return 0 })
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	home := mcdb.ChunkPos{int32(at[0] >> 4), int32(at[2] >> 4)}
	const every = 50
	tick := 0
	regiontest.Ticks(t, d, home, 3*every, func(r *world.Region) {
		if tick%every == 0 {
			m.DwellerTick(r, &seeker{id: 1, pos: near}, true, false)
		}
		if tick++; tick > every {
			bed.def = bed.later
		}
		m.ChunkTick(r, home)
	})
	if _, ok := m.Nearest(near, 64); !ok {
		t.Error("the search was given up")
	}
}
