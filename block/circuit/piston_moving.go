package circuit

import (
	"maps"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// The saved keys of a block being moved.
const (
	tagMovingBlock  = "movingBlock"
	tagMovingExtra  = "movingBlockExtra"
	tagMovingEntity = "movingEntity"
	tagExpanding    = "expanding"
	tagPistonX      = "pistonPosX"
	tagPistonY      = "pistonPosY"
	tagPistonZ      = "pistonPosZ"
)

// movingEntity is a block on its way, standing where it is going. It is drawn by its
// piston and set down when that piston is done, or as soon as the piston is gone.
type movingEntity struct {
	t     *Ticker
	block uint32
	// liquid is the carried liquid layer: air unless pistons move that liquid.
	liquid    uint32
	carried   carriedEntity
	piston    cube.Pos
	expanding bool
	// loaded is if it came from a save and its piston has not been looked at since.
	loaded bool
}

// carriedEntity is the block entity a moving block carries: the live one when it is
// a world.BlockEntityMover, else its saved data, which is also what a moving block
// loaded from the save has.
type carriedEntity struct {
	live  world.BlockEntity
	saved map[string]any
}

// takeCarried takes the block entity at pos out of its chunk to be carried.
func takeCarried(r *world.Region, pos cube.Pos) carriedEntity {
	be, ok := r.TakeBlockEntity(pos)
	if !ok {
		return carriedEntity{}
	}
	if m, ok := be.(world.BlockEntityMover); ok {
		m.BlockEntityMoving(r, pos)
		return carriedEntity{live: be}
	}
	return carriedEntity{saved: be.SaveData(pos)}
}

// data is the carried block entity as BDS saves it inside the moving block, or nil.
func (c carriedEntity) data(pos cube.Pos) map[string]any {
	if c.live != nil {
		return c.live.SaveData(pos)
	}
	return c.saved
}

// SaveData is the moving block as BDS saves it.
func (m *movingEntity) SaveData(pos cube.Pos) map[string]any {
	out := m.fields(pos)
	if data := m.carried.data(pos); data != nil {
		out[tagMovingEntity] = data
	}
	return out
}

// NetworkData is the moving block with the client's view of the block entity it carries,
// as BDS sends it: the client draws a carried block's block entity part from it, such as
// a piston's head, which is missing while the piston travels without it.
func (m *movingEntity) NetworkData(pos cube.Pos) map[string]any {
	out := m.fields(pos)
	switch c := m.carried; {
	case c.live != nil:
		out[tagMovingEntity] = c.live.NetworkData(pos)
	case c.saved != nil:
		out[tagMovingEntity] = world.SavedNetworkData(c.saved)
	}
	return out
}

// fields is the moving block's own saved fields.
func (m *movingEntity) fields(pos cube.Pos) map[string]any {
	blocks := m.t.blocks
	return map[string]any{
		nbtkey.ID: nbtkey.BlockEntityMovingBlock, nbtkey.IsMovable: uint8(0), tagExpanding: flag(m.expanding),
		nbtkey.X: int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
		tagMovingBlock: blockCompound(blocks, m.block),
		tagMovingExtra: blockCompound(blocks, m.liquid),
		tagPistonX:     int32(m.piston[0]), tagPistonY: int32(m.piston[1]), tagPistonZ: int32(m.piston[2]), //nolint:gosec // block coordinates fit int32
	}
}

// carries reports whether the piston, pointing dir, has a block on its way to to.
func (e *pistonEntity) carries(to cube.Pos, dir pistonFacing) bool {
	switch e.state {
	case pistonExpanding:
		dir = dir.opposite()
	case pistonRetracting:
	default:
		return false
	}
	return slices.Contains(e.attached, to.Side(pistonFaces[dir]))
}

// TickBlockEntity first empties a moving block that carries an immovable block, then
// sets the block down if its piston is gone, or if it was saved after its
// piston had forgotten it, which worlds stopped in the middle of a push once were.
func (m *movingEntity) TickBlockEntity(r *world.Region, pos cube.Pos) {
	m.dropImmovable()
	b, ok := r.Block(m.piston, 0)
	if !ok {
		return
	}
	if m.t.kind(b) != kindPiston {
		m.settleAlone(r, pos)
		return
	}
	if !m.loaded {
		return
	}
	m.loaded = false
	if be, ok := r.BlockEntity(m.piston); ok {
		if e, ok := be.(*pistonEntity); ok && !e.carries(pos, m.t.facingOf(b)) {
			m.settleAlone(r, pos)
		}
	}
}

// dropImmovable empties a moving block that carries a block no piston moves, in either
// layer: as BDS, both layers become air and it sets down nothing. That is what a cell
// carried while it was still a moving block of the same move ends as.
func (m *movingEntity) dropImmovable() {
	immovable := m.t.pistons.immovable
	if !immovable[m.t.blocks.Name(m.block)] && !immovable[m.t.blocks.Name(m.liquid)] {
		return
	}
	m.block, m.liquid, m.carried = m.t.blocks.Air(), m.t.blocks.Air(), carriedEntity{}
}

// arrive sets the block down where its piston's move ends: the liquid layer first, then
// the block, as BDS. A block that holds water, carrying none, between two or more water
// sources beside it comes in waterlogged.
func (m *movingEntity) arrive(r *world.Region, pos cube.Pos) {
	extra := m.liquid
	if extra == m.t.blocks.Air() && m.t.water != m.t.blocks.Air() && m.waterBeside(r, pos) >= liquid.InfiniteSources {
		extra = m.t.water
	}
	m.setLiquid(r, pos, extra)
	m.place(r, pos)
}

// settleAlone sets the block down where it stands when its piston is gone: the block first,
// then its liquid layer, the other way round from arrive, as BDS.
func (m *movingEntity) settleAlone(r *world.Region, pos cube.Pos) {
	m.place(r, pos)
	m.setLiquid(r, pos, m.liquid)
}

// setLiquid puts extra in the liquid layer at pos, telling the neighbours; air does nothing.
func (m *movingEntity) setLiquid(r *world.Region, pos cube.Pos, extra uint32) {
	if extra != m.t.blocks.Air() && r.SetBlock(pos, 1, extra) {
		r.UpdateNeighbours(pos)
	}
}

// waterBeside counts the water sources the carried block could hold on the four sides of pos,
// in either layer.
func (m *movingEntity) waterBeside(r *world.Region, pos cube.Pos) int {
	n := 0
	for _, f := range pistonFaces[pistonHorizontal:] {
		side := pos.Side(f)
		for layer := range uint8(2) {
			if b, ok := r.Block(side, layer); ok && r.HoldsLiquid(m.block, b) {
				n++
				break
			}
		}
	}
	return n
}

// place sets the block down with its block entity, and tells its neighbours.
func (m *movingEntity) place(r *world.Region, pos cube.Pos) {
	if !r.SetBlock(pos, 0, m.block) {
		return
	}
	m.setDown(r, pos)
	r.UpdateNeighbours(pos)
	// An observer that was moved fires.
	if m.t.kind(m.block) == kindObserver {
		m.t.turnObserver(m.t.circuitOf(r), pos, m.t.With(m.block, statename.PoweredBit, flag(false)), true)
	}
}

// setDown puts the carried block entity in at pos: the live one as it is, saved data
// loaded again.
func (m *movingEntity) setDown(r *world.Region, pos cube.Pos) {
	c := m.carried
	m.carried = carriedEntity{}
	if c.live != nil {
		if r.SetBlockEntity(pos, c.live) {
			if mover, ok := c.live.(world.BlockEntityMover); ok {
				mover.BlockEntityMoved(r, pos)
			}
			r.SendBlockEntity(pos)
		}
		return
	}
	if c.saved == nil {
		return
	}
	restore := maps.Clone(c.saved)
	restore[nbtkey.X], restore[nbtkey.Y], restore[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	if maker := r.Dimension().BlockEntityMaker(); maker != nil {
		if be, ok := maker.Load(pos, restore); ok {
			r.SetBlockEntity(pos, be)
			r.SendBlockEntity(pos)
		}
	}
}

// blockCompound is a block as BDS saves one inside another.
func blockCompound(blocks *registry.Blocks, block uint32) map[string]any {
	return map[string]any{nbtkey.BlockName: blocks.Name(block), nbtkey.States: blocks.States(block), nbtkey.Version: blocks.Version(block)}
}

// loadMoving brings back a saved moving block.
func (t *Ticker) loadMoving(saved map[string]any) *movingEntity {
	m := &movingEntity{t: t, block: t.savedBlock(saved[tagMovingBlock]), liquid: t.savedBlock(saved[tagMovingExtra]), loaded: true}
	m.carried.saved, _ = saved[tagMovingEntity].(map[string]any)
	x, _ := saved[tagPistonX].(int32)
	y, _ := saved[tagPistonY].(int32)
	z, _ := saved[tagPistonZ].(int32)
	m.piston = cube.Pos{int(x), int(y), int(z)}
	expanding, _ := saved[tagExpanding].(uint8)
	m.expanding = expanding != 0
	return m
}

// savedBlock is the block saved as blockCompound writes one, or air.
func (t *Ticker) savedBlock(v any) uint32 {
	if c, ok := v.(map[string]any); ok {
		name, _ := c[nbtkey.BlockName].(string)
		states, _ := c[nbtkey.States].(map[string]any)
		if id, ok := t.blocks.StateID(name, states); ok {
			return id
		}
	}
	return t.blocks.Air()
}

// PistonProgress is how far out the arm of the piston whose block entity is be is, 0
// to 1: what BDS moves the arm's collision boxes by. ok is false when be is not a
// piston's.
func PistonProgress(be world.BlockEntity) (progress float32, ok bool) {
	e, ok := be.(*pistonEntity)
	if !ok {
		return 0, false
	}
	return e.progress, true
}

// MovingBlockBox is the collision box the moving block at pos gives entities, as BDS: the
// shape of the block it carries in the whole block it was in at the start of the tick and
// in the one it is in now, together (two blocks on a move's first step, one on its last).
// While its piston pushes entities the start of the tick is now too, so the box is where
// the block stood. lo and hi are relative to pos; ok is false when pos holds no moving
// block, its piston is gone, or the block has no shape. Runs: owner of pos's region.
func MovingBlockBox(r *world.Region, pos cube.Pos) (lo, hi mgl32.Vec3, ok bool) {
	sLo, sHi, now, was, ok := movingBlockCells(r, pos)
	if !ok {
		return lo, hi, false
	}
	for i := range 3 {
		lo[i], hi[i] = min(now[i], was[i])+sLo[i], max(now[i], was[i])+sHi[i]
	}
	return lo, hi, true
}

// MovingBlockRayBox is the box a ray meets in the moving block at pos, as BDS: the shape of
// the block it carries only in the whole block its drawn place is in now. So a projectile
// in it sticks in the moving block, at the face the ray leaves it by, and falls once the
// block that lands there leaves again (helix-bedrock/helix#70). lo, hi and ok are as
// MovingBlockBox's. Runs: owner of pos's region.
func MovingBlockRayBox(r *world.Region, pos cube.Pos) (lo, hi mgl32.Vec3, ok bool) {
	sLo, sHi, now, _, ok := movingBlockCells(r, pos)
	if !ok {
		return lo, hi, false
	}
	return now.Add(sLo), now.Add(sHi), true
}

// movingBlockCells is the shape sLo..sHi of the block the moving block at pos carries, in
// its own space, and the low corners of the whole blocks it is in now and was in at the start
// of the tick, relative to pos; ok as MovingBlockBox's.
func movingBlockCells(r *world.Region, pos cube.Pos) (sLo, sHi, now, was mgl32.Vec3, ok bool) {
	be, found := r.BlockEntity(pos)
	if !found {
		return sLo, sHi, now, was, false
	}
	m, isMoving := be.(*movingEntity)
	if !isMoving {
		return sLo, sHi, now, was, false
	}
	pbe, found := r.BlockEntity(m.piston)
	if !found {
		return sLo, sHi, now, was, false
	}
	e, isPiston := pbe.(*pistonEntity)
	if !isPiston {
		return sLo, sHi, now, was, false
	}
	block, loaded := r.Block(m.piston, 0)
	if !loaded || m.t.kind(block) != kindPiston {
		return sLo, sHi, now, was, false
	}
	shape := m.t.movedShape.get()
	if shape == nil {
		return sLo, sHi, now, was, false
	}
	if sLo, sHi, ok = shape(r, pos, m.block); !ok {
		return sLo, sHi, now, was, false
	}
	front := m.piston.Side(pistonFaces[m.t.facingOf(block)])
	travel := mgl32.Vec3{float32(front[0] - m.piston[0]), float32(front[1] - m.piston[1]), float32(front[2] - m.piston[2])}
	gone, moved := e.progress, e.progress-e.last
	if !m.expanding {
		travel, gone, moved = travel.Mul(-1), 1-e.progress, e.last-e.progress
	}
	at := mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
	base := at.Sub(travel)
	now, was = wholeBlock(base.Add(travel.Mul(gone))).Sub(at), wholeBlock(base.Add(travel.Mul(gone-moved))).Sub(at)
	return sLo, sHi, now, was, true
}
