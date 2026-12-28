package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// savedBrute is a piglin brute as a bastion's template holds it, standing at pos.
func savedBrute(pos, home mgl32.Vec3) map[string]any {
	list := func(v ...float32) []any {
		out := make([]any, len(v))
		for i, f := range v {
			out[i] = f
		}
		return out
	}
	return map[string]any{
		nbtkey.Identifier: entityname.PiglinBrute, nbtkey.UniqueID: int64(-38654705658),
		nbtkey.Pos: list(pos[:]...), nbtkey.Rotation: list(90, 0), nbtkey.HomePos: list(home[:]...), mobKeyHomeDim: int32(1),
		nbtkey.Mainhand: []any{map[string]any{nbtkey.Name: itemname.GoldenAxe, nbtkey.Count: uint8(1), nbtkey.Damage: int16(0)}},
		KeyDefinitions:  []any{"+" + entityname.PiglinBrute, "+melee_unit", "+go_back_to_spawn"},
	}
}

// TestStructureMobFromSave checks that a mob a structure's template holds comes with what it was
// saved with, persistent and under an ID of its own, so that two of one template both live.
func TestStructureMobFromSave(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	p.s.setUpMobs()
	p.s.rules().DoMobSpawning = true
	at := mgl32.Vec3{4.5, float32(y), 4.5}
	m := world.GeneratedMob{Identifier: entityname.PiglinBrute, X: at[0], Y: at[1], Z: at[2], Persistent: true, Saved: savedBrute(at, at)}
	runIn(t, d, func(r *world.Region) {
		a, b := vanillaStructureMob(p.s, r, m), vanillaStructureMob(p.s, r, m)
		if a == nil || b == nil {
			t.Error("not spawned")
			return
		}
		if a.entity.UniqueID() == b.entity.UniqueID() || a.entity.UniqueID() == m.Saved[nbtkey.UniqueID] {
			t.Errorf("unique IDs %d and %d", a.entity.UniqueID(), b.entity.UniqueID())
		}
		if got := a.slotNBT(mob.EquipMainhand)[nbtkey.Name]; got != itemname.GoldenAxe {
			t.Errorf("holds %v", got)
		}
		if home, _, ok := a.m.HomeAt(); !ok || home != (behavior.Pos{X: 4, Y: int32(y), Z: 4}) {
			t.Errorf("home %v %v", home, ok)
		}
		if !a.m.Persistent() {
			t.Error("not persistent")
		}
	})
}

// TestStructureLoadMovesHome checks that a mob loaded with a structure has its home moved and
// turned with it, as BDS 1.26.70 reads it.
func TestStructureLoadMovesHome(t *testing.T) {
	t.Parallel()
	p, d, y := poolWorld(t)
	p.s.setUpMobs()
	saved := &mcdb.StructureTemplate{Size: [3]int32{3, 2, 2}, Origin: [3]int32{100, 40, -20},
		Entities: []map[string]any{savedBrute(mgl32.Vec3{100.5, 40, -19.5}, mgl32.Vec3{102, 41, -20})}}
	runIn(t, d, func(r *world.Region) {
		p.s.LoadStructureAt(r, saved, cube.Pos{5, y, 5}, StructureLoad{Rotation: 1, IncludeEntities: true, Integrity: 100})
	})
	waitRegion(t, d, func(r *world.Region) bool {
		for _, e := range r.AppendEntities(nil) {
			if o, ok := e.Owner().(*Mob); ok && o.m.Type() == entityname.PiglinBrute {
				// The corner (2,1,0) of 3x2x2 turned a quarter is (2,1,2).
				if home, _, ok := o.m.HomeAt(); !ok || home != (behavior.Pos{X: 7, Y: int32(y) + 1, Z: 7}) {
					t.Errorf("home %v %v", home, ok)
				}
				return true
			}
		}
		return false
	})
}
