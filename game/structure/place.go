package structure

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Load is how the cells of a structure are placed.
type Load struct {
	// Turn is the rotation and mirror.
	Turn Turn
	// IncludeBlocks places the blocks.
	IncludeBlocks bool
	// Waterlogged keeps the water already in the cells: blocks that hold water are
	// waterlogged and the structure's air leaves the water. Off, cells are replaced whole.
	Waterlogged bool
	// Integrity is the percent of cells placed, 0 to 100, picked with Seed.
	Integrity float32
	// Seed picks the cells integrity leaves out.
	Seed uint32
	// AnimationMode is protocol.AnimationModeNone, AnimationModeLayers or AnimationModeBlocks.
	AnimationMode uint8
	// AnimationTicks is how long an animated load takes, in ticks.
	AnimationTicks int32
}

// Site is the world a structure is placed in, as far as setting a cell is more than setting a
// block. All of it runs on the owner of the cell's chunk.
type Site interface {
	// Replace takes away what the block old at pos keeps, before next goes there.
	Replace(r *world.Region, pos cube.Pos, old, next uint32)
	// Set sets the block at pos, half a double plant as that.
	Set(r *world.Region, pos cube.Pos, block uint32)
	// SetBlockEntity gives the block at pos its saved block entity, whose position is already
	// the new one; turn is how the structure is turned.
	SetBlockEntity(r *world.Region, pos cube.Pos, saved map[string]any, turn Turn)
}

// Placement is one load being placed. Parts run on the regions owning their chunks,
// in parallel maybe, and only read it.
type Placement struct {
	blocks *registry.Blocks
	t      *mcdb.StructureTemplate
	// at is the placed box's lowest corner; size the placed box's size.
	at   cube.Pos
	size [3]int32
	load Load
	// ids are the turned block of each palette entry; ok false for one the registry lacks.
	ids []uint32
	ok  []bool
	// cells are, per template cell index, where the cell lands from at.
	cells [][3]int32
}

// allLayers as a layer to place is the whole box.
const allLayers = -1

// NewPlacement resolves the palette of t, turned, for a load with its lowest corner at at;
// upgrader reads the block states of older saves.
func NewPlacement(blocks *registry.Blocks, upgrader *chunk.Upgrader, t *mcdb.StructureTemplate, at cube.Pos, load Load) *Placement {
	pl := &Placement{blocks: blocks, t: t, at: at, size: load.Turn.PlacedSize(t.Size), load: load}
	pl.ids, pl.ok = make([]uint32, len(t.Palette)), make([]bool, len(t.Palette))
	for i, e := range t.Palette {
		pl.ids[i], pl.ok[i] = turnedBlock(blocks, upgrader, e, load.Turn)
	}
	pl.cells = make([][3]int32, t.Cells())
	for x := range t.Size[0] {
		for y := range t.Size[1] {
			for z := range t.Size[2] {
				px, py, pz := load.Turn.Cell(t.Size, x, y, z)
				pl.cells[t.Index(x, y, z)] = [3]int32{px, py, pz}
			}
		}
	}
	return pl
}

// Template is the structure placed.
func (pl *Placement) Template() *mcdb.StructureTemplate { return pl.t }

// Box is the placed box's lowest and highest blocks.
func (pl *Placement) Box() (lo, hi cube.Pos) { return box(pl.at, pl.size) }

// PaletteBlock is the block of a palette entry (PaletteEntry); false for one the registry does not know, even after
// upgrading an older save.
func PaletteBlock(blocks *registry.Blocks, upgrader *chunk.Upgrader, e map[string]any) (uint32, bool) {
	id, err := chunk.BlockPaletteEncoding{Blocks: blocks, Upgrader: upgrader}.DecodeBlockState(e)
	return id, err == nil
}

// turnedBlock is a palette entry's block after the turn; false for one the registry does not
// know, even after upgrading an older save.
func turnedBlock(blocks *registry.Blocks, upgrader *chunk.Upgrader, e map[string]any, turn Turn) (uint32, bool) {
	id, ok := PaletteBlock(blocks, upgrader, e)
	if !ok || turn == (Turn{}) {
		return id, ok
	}
	name := blocks.Name(id)
	states := maps.Clone(blocks.States(id))
	turn.States(states)
	if next, ok := blocks.StateID(name, states); ok {
		return next, true
	}
	return id, true
}

// Place places every cell chunk by chunk and returns the cells it set, whose neighbours the caller
// then tells: BDS sets every cell first and tells the neighbours afterwards, in one pass, so support
// and connection checks see the whole structure. Runs: owner of r, which holds every chunk of
// the box.
func (pl *Placement) Place(r *world.Region, site Site) []cube.Pos {
	return pl.placeLayer(r, site, allLayers)
}

// placeLayer is Place for the cells of one placed y layer. Runs: owner of r, which holds every
// chunk of the box.
func (pl *Placement) placeLayer(r *world.Region, site Site, layer int32) (placed []cube.Pos) {
	lo, hi := pl.Box()
	EachChunk(r, lo, hi, 0, func(o *world.Region, cx, cz int32) {
		placed = append(placed, pl.placeChunk(o, site, cx, cz, layer)...)
	}, func(*world.Region) {})
	return placed
}

// placeChunk places the cells landing in one chunk, in template cell order; layer, when not
// allLayers, keeps to the cells of that placed y layer. It returns the cells it set. Runs: owner of the chunk.
func (pl *Placement) placeChunk(r *world.Region, site Site, cx, cz, layer int32) []cube.Pos {
	if !pl.load.IncludeBlocks || pl.t.Blockless() {
		return nil
	}
	var placed []cube.Pos
	for i := range pl.cells {
		if pos, ok := pl.cellIn(int32(i), cx, cz, layer); ok && pl.placeCell(r, site, int32(i), pos) { //nolint:gosec // a structure's cells fit int32
			placed = append(placed, pos)
		}
	}
	return placed
}

// cellAt is where cell i lands.
func (pl *Placement) cellAt(i int32) cube.Pos {
	c := pl.cells[i]
	return pl.at.Add(cube.Pos{int(c[0]), int(c[1]), int(c[2])})
}

// cellIn reports where cell i lands when it is in chunk cx, cz (and on layer, unless allLayers)
// and integrity keeps it.
func (pl *Placement) cellIn(i, cx, cz, layer int32) (cube.Pos, bool) {
	pos := pl.cellAt(i)
	if int32(pos[0]>>4) != cx || int32(pos[2]>>4) != cz || (layer != allLayers && pl.cells[i][1] != layer) { //nolint:gosec // inside the world's edge
		return pos, false
	}
	return pos, Keeps(pl.load.Integrity, pl.load.Seed, i)
}

// placeCell sets one cell as BDS places it, false when it left the world as it was: a void
// cell, or a block the registry does not know. A load writes over any block, those the world
// keeps too (world.Region.Forced). Runs: owner of the chunk.
func (pl *Placement) placeCell(r *world.Region, site Site, i int32, pos cube.Pos) (set bool) {
	r.Forced(func() { set = pl.setCell(r, site, i, pos) })
	return set
}

// setCell is placeCell. Runs: owner of the chunk.
func (pl *Placement) setCell(r *world.Region, site Site, i int32, pos cube.Pos) bool {
	t := pl.t
	b0, ok := pl.block(t.Layers[0], i)
	if !ok {
		return false
	}
	air := pl.blocks.Air()
	b1, has1 := pl.block(t.Layers[1], i)
	if old, ok := r.Block(pos, 0); ok && !pl.load.Waterlogged {
		site.Replace(r, pos, old, b0)
	}
	if pl.load.Waterlogged {
		// The water already there stays: air leaves it, blocks that hold water keep it.
		if cur, _ := r.Block(pos, 0); b0 != air || pl.blocks.Properties(cur).Material != registry.MaterialWater {
			r.SetBlock(pos, 0, b0)
		}
	} else {
		r.SetBlock(pos, 1, air)
		if has1 {
			// The water goes first: a sea pickle set without it is dead.
			r.SetBlock(pos, 1, b1)
		}
		site.Set(r, pos, b0)
		if !has1 {
			r.SetBlock(pos, 1, air)
		}
	}
	if has1 {
		r.SetBlock(pos, 1, b1)
	}
	data := t.PositionData[i]
	if saved, ok := data[nbtkey.BlockEntityData].(map[string]any); ok {
		saved = maps.Clone(saved)
		saved[nbtkey.X], saved[nbtkey.Y], saved[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
		pl.turnPair(saved)
		site.SetBlockEntity(r, pos, saved, pl.load.Turn)
	}
	if list, ok := data[nbtkey.TickQueueData].([]any); ok {
		for _, e := range list {
			if m, ok := e.(map[string]any); ok {
				delay, _ := m[nbtkey.TickDelay].(int32)
				r.ScheduleTick(pos, b0, delay, 0)
			}
		}
	}
	return true
}

// turnPair moves the partner position of a saved chest half to where the partner is placed,
// so a double chest stays one.
func (pl *Placement) turnPair(saved map[string]any) {
	x, okX := saved[nbtkey.PairX].(int32)
	z, okZ := saved[nbtkey.PairZ].(int32)
	if !okX || !okZ {
		return
	}
	x, _, z = pl.load.Turn.Cell(pl.t.Size, x-pl.t.Origin[0], 0, z-pl.t.Origin[2])
	saved[nbtkey.PairX], saved[nbtkey.PairZ] = int32(pl.at[0])+x, int32(pl.at[2])+z //nolint:gosec // block coordinates fit int32
}

// block is the turned block a layer has at cell i; false for void or an unknown block.
func (pl *Placement) block(layer []int32, i int32) (uint32, bool) {
	if int(i) >= len(layer) {
		return 0, false
	}
	p := layer[i]
	if p < 0 || int(p) >= len(pl.ids) || !pl.ok[p] {
		return 0, false
	}
	return pl.ids[p], true
}

// Entity is where a saved entity of the structure lands and the values of its data that turn and
// move with it; false for one without a position.
func (pl *Placement) Entity(saved map[string]any) (to mgl32.Vec3, moved map[string]any, ok bool) {
	pos, ok := nbtnum.OnlyFloats(saved[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return to, nil, false
	}
	origin := mgl32.Vec3{float32(pl.t.Origin[0]), float32(pl.t.Origin[1]), float32(pl.t.Origin[2])}
	at, turn := world.BlockCorner(pl.at), pl.load.Turn
	var yaw, pitch float32
	if rot, ok := nbtnum.OnlyFloats(saved[nbtkey.Rotation]); ok && len(rot) == 2 {
		yaw, pitch = rot[0], rot[1]
	}
	e, yaw := turn.Entity(pl.t.Size, mgl32.Vec3{pos[0], pos[1], pos[2]}.Sub(origin), yaw)
	to = at.Add(e)
	moved = map[string]any{
		nbtkey.Pos:      []float32{to[0], to[1], to[2]},
		nbtkey.Rotation: []float32{yaw, turn.Pitch(pitch)},
	}
	if v, ok := nbtnum.OnlyFloats(saved[nbtkey.HomePos]); ok && len(v) == 3 {
		// A mob's home goes with it, turned as a position and only then floored, as BDS.
		h, _ := turn.Entity(pl.t.Size, mgl32.Vec3{v[0], v[1], v[2]}.Sub(origin), 0)
		h = world.BlockCorner(world.BlockAt(at.Add(h)))
		moved[nbtkey.HomePos] = []float32{h[0], h[1], h[2]}
	}
	if v, ok := nbtnum.OnlyFloats(saved[nbtkey.Motion]); ok && len(v) == 3 {
		v := turn.Motion(mgl32.Vec3{v[0], v[1], v[2]})
		moved[nbtkey.Motion] = []float32{v[0], v[1], v[2]}
	}
	return to, moved, true
}
