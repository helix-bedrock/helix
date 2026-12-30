package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// How a projectile is saved with its chunk and read back.

func (t *Projectile) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if t.gone {
		return chunk.Entity{}, false
	}
	data := maps.Clone(t.saved)
	if data == nil {
		data = map[string]any{}
	}
	pos := e.Position()
	data[nbtkey.Identifier] = t.spec.ID
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Motion] = []float32{t.vel[0], t.vel[1], t.vel[2]}
	data[nbtkey.Rotation] = []float32{t.rot.Yaw, t.rot.Pitch}
	data[actorKeyIsGlobal] = nbtnum.Bool(t.global)
	t.stay.save(data)
	delete(data, projectileKeyInGround)
	delete(data, projectileKeyPickup)
	delete(data, projectileKeyStuckAt)
	delete(data, projectileKeyStuckTo)
	// BDS's on-ground flag: stuck, or kept by a trident flying back from the ground (see
	// returnStep), which BDS saves with the block and the point it stuck at. Measured on BDS
	// 1.26.70: such a trident read back with no owner hangs where it is, held by that block.
	ground := t.stuck || e.OnGround()
	if ground {
		data[projectileKeyStuckTo] = []int32{int32(t.stuckAt[0]), int32(t.stuckAt[1]), int32(t.stuckAt[2])} //nolint:gosec // block positions fit
	}
	if t.pointKnown {
		data[projectileKeyHitPoint] = []float32{t.stuckPoint[0], t.stuckPoint[1], t.stuckPoint[2]}
	}
	data[nbtkey.OnGround] = nbtnum.Bool(ground)
	t.saveOwner(data)
	t.saveTrident(data)
	if t.isPotion() {
		data[projectileKeyPotion] = t.potion
	} else if t.spec.ID == nameArrow {
		data[projectileKeyAux] = t.aux
	}
	if t.climate != "" {
		data[mobKeyProperties] = map[string]any{propClimate: t.climate}
	}
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// savedCubePos reads a saved block position: a list of three ints, or an int array.
func savedCubePos(v any) (cube.Pos, bool) {
	switch l := v.(type) {
	case []int32:
		if len(l) == 3 {
			return cube.Pos{int(l[0]), int(l[1]), int(l[2])}, true
		}
	case [3]int32:
		return cube.Pos{int(l[0]), int(l[1]), int(l[2])}, true
	}
	return cube.Pos{}, false
}

// isProjectile reports whether the entity type id is a projectile: its definition has the
// projectile component. Such a type is never a mob, so nothing can target or hurt it as one.
// Runs: anywhere.
func (s *Host) isProjectile(id string) bool {
	_, ok := s.projectileSpec(id, "")
	return ok
}

// savedAsMob reports a projectile's save that has a health attribute, which only mobs have.
// Helix used to load skulls, fireballs and other projectiles it did not list as mobs, and
// saved them back as ones.
func savedAsMob(data map[string]any) bool {
	l, _ := data[nbtkey.Attributes].([]any)
	for _, a := range l {
		if m, ok := a.(map[string]any); ok && m[nbtkey.Name] == attrHealthName {
			return true
		}
	}
	return false
}

// isPotion reports a thrown potion.
func (t *Projectile) isPotion() bool {
	return t.spec.ID == nameSplashPotion || t.spec.ID == nameLingeringPotion
}

// loadProjectile brings back a saved one, still its shooter's (see loadOwner). One that was saved
// as a mob is dropped: its flight is lost, and it would hang where it is or go off there.
func (s *Host) loadProjectile(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity, id string) bool {
	if savedAsMob(saved.Data) {
		return true
	}
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return false
	}
	group := ""
	if id == nameArrow {
		group = savedArrowGroup(saved.Data)
	}
	spec, ok := s.projectileSpec(id, group)
	if !ok {
		return false
	}
	t := &Projectile{s: s, spec: spec, saved: saved.Data, slot: tridentNoSlot, global: savedGlobal(saved.Data), settle: true}
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		t.vel = mgl32.Vec3{v[0], v[1], v[2]}
	}
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		t.rot = world.Rotation{Yaw: v[0], HeadYaw: v[0], Pitch: v[1]}
	}
	// BDS's keys: the block it is stuck in, and who may take it.
	if at, ok := savedCubePos(saved.Data[projectileKeyStuckTo]); ok && savedStuck(saved.Data) {
		t.stuck, t.stuckAt = true, at
	}
	// BDS reads the point back as the corner of the block it is in.
	if v, isList := floats(saved.Data[projectileKeyHitPoint]); isList && len(v) == 3 {
		at := world.BlockAt(mgl32.Vec3{v[0], v[1], v[2]})
		t.stuckPoint, t.pointKnown = mgl32.Vec3{float32(at[0]), float32(at[1]), float32(at[2])}, true
	}
	t.loadOwner(saved.Data)
	t.stay.load(saved.Data)
	// What Helix saved before.
	if v, isByte := saved.Data[projectileKeyInGround].(uint8); isByte {
		t.stuck = v != 0
	}
	if v, isByte := saved.Data[projectileKeyPickup].(uint8); isByte {
		t.pickup = arrowPickup(v)
	}
	if at, ok := savedCubePos(saved.Data[projectileKeyStuckAt]); ok {
		t.stuckAt = at
	}
	t.loadTrident(saved.Data)
	if v, isShort := saved.Data[projectileKeyPotion].(int16); isShort {
		t.potion = v
	}
	if v, isByte := saved.Data[projectileKeyAux].(uint8); isByte {
		t.aux = v
	}
	if props, isMap := saved.Data[mobKeyProperties].(map[string]any); isMap {
		t.climate, _ = props[propClimate].(string)
	}
	t.entity = r.AddLoadedEntity(at, t.config(saved.ID, s.runtimeIDs.Add(1), mgl32.Vec3{pos[0], pos[1], pos[2]}, t.rot))
	return true
}
