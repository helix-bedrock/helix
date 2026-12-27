package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The mobs a village brings in (village.SpawnEnv): the blocks they may stand on, and the golem and
// the cat themselves, which pass the spawn check of their kind as the natural spawner's do.

var _ village.SpawnEnv = villageEnv{}

// The events a village's own mobs come with.
const (
	golemFromVillage = "minecraft:from_village"
	catFromVillage   = "minecraft:spawn_from_village"
	catAtFullMoon    = "minecraft:spawn_midnight_cat"
)

// MobsSpawn reports whether mobs spawn on their own.
func (e villageEnv) MobsSpawn() bool { return e.v.s.naturalSpawning() }

// Footing reports air or water at pos over a block to stand on.
func (e villageEnv) Footing(r *world.Region, pos cube.Pos) bool {
	sg := e.v.s.spawning
	if sg == nil {
		return false
	}
	at, ok := r.Block(pos, 0)
	below, okBelow := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok || !okBelow {
		return false
	}
	m := sg.blocks.Block(at).Material
	return (m == spawn.MaterialAir || m == spawn.MaterialWater) && sg.blocks.Footing(below)
}

// SpawnGolem has an iron golem come to pos.
func (e villageEnv) SpawnGolem(r *world.Region, pos cube.Pos) (behavior.ID, bool) {
	return e.bring(r, pos, entityname.IronGolem, golemFromVillage)
}

// SpawnCat has a cat come to pos.
func (e villageEnv) SpawnCat(r *world.Region, pos cube.Pos, black bool) (behavior.ID, bool) {
	if black {
		return e.bring(r, pos, entityname.Cat, catAtFullMoon)
	}
	return e.bring(r, pos, entityname.Cat, catFromVillage)
}

// bring puts a mob in the middle of the block at pos when it may spawn there and fits
// between the blocks.
func (e villageEnv) bring(r *world.Region, pos cube.Pos, typ, event string) (behavior.ID, bool) {
	rs := e.v.s.regionSpawnState(r)
	if rs == nil {
		return behavior.NoID, false
	}
	defer rs.done()
	at := path.Vec3{X: float32(pos[0]) + 0.5, Y: float32(pos[1]), Z: float32(pos[2]) + 0.5}
	o, ok := rs.w.NewMob(typ+"<"+event+">", at, true).(*spawnedMob)
	if !ok || !spawn.CheckSpawnRules(&rs.w, &rs.lv, &rs.rnd, typ, o) || o.o.m.InBlocks() || !o.o.spawn(r, SpawnNatural) {
		return behavior.NoID, false
	}
	return o.o.m.ID(), true
}

// Cats counts the cats in box.
func (e villageEnv) Cats(r *world.Region, box behavior.Box) (n int) {
	for _, a := range r.AppendActorsTouching(nil, mglVec(box.Min), mglVec(box.Max), 0) {
		if o, ok := a.Owner().(*Mob); ok && !o.gone && o.m.Type() == entityname.Cat {
			n++
		}
	}
	return n
}

// FullMoon reports a full moon, which only the overworld has.
func (e villageEnv) FullMoon(r *world.Region) bool {
	return r.Dimension() == e.v.s.overworld && daytime.MoonPhase(int64(e.v.s.DayTime())) == daytime.FullMoon
}

// PlayerNear reports a player of r's dimension within half the ticked area's reach of box.
func (e villageEnv) PlayerNear(r *world.Region, box behavior.Box) bool {
	const chunk = 16
	reach := float32(r.Dimension().SimulationDistance() * chunk / 2)
	near := func(at mgl32.Vec3) bool {
		return at[0] >= box.Min.X-reach && at[0] <= box.Max.X+reach && at[1] >= box.Min.Y-reach && at[1] <= box.Max.Y+reach &&
			at[2] >= box.Min.Z-reach && at[2] <= box.Max.Z+reach
	}
	for _, p := range e.v.s.global.online() {
		if st := p.State(); st.Region != nil && st.Region.Dimension() == r.Dimension() && near(positionAt(st.Position)) {
			return true
		}
	}
	return false
}
