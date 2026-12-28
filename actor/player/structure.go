package player

import (
	"cmp"
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"
)

// Saving and placing structures as BDS 1.26.70 does, for structure blocks and /structure.
// A box can reach into chunks another region owns: each chunk's part runs on its owner
// (through Dimension.RunAt when it is not the caller's), and the work finishes on the region
// that ran the last part. When the caller's region holds every chunk, everything runs at once.

// Errors a structure save or load reports, each one of BDS's /structure messages.
var (
	// ErrStructureEmpty is a save of nothing (BDS's empty.save) or a load with blocks and
	// entities both off (empty.load).
	ErrStructureEmpty = errors.New("structure: nothing to save or load")
	// ErrStructureSize is a box with a side under 1 block (size.tooSmall).
	ErrStructureSize = errors.New("structure: box too small")
	// ErrStructureTooBig is a box past the size limits (size.tooBig).
	ErrStructureTooBig = errors.New("structure: box too big")
	// ErrStructureOutside is a box reaching past the dimension's heights or the world's
	// edge.
	ErrStructureOutside = errors.New("structure: box outside the world")
)

// structureWorldEdge is how far from 0 a structure's box may reach on x and z, as BDS.
const structureWorldEdge = command.MaxCoord

// captureOptions are what a save takes from the world.
type captureOptions struct {
	// blocks takes the blocks, their block entities and waiting ticks; off leaves every
	// cell void.
	blocks bool
	// entities takes the saved entities standing in the box.
	entities bool
}

// StructureSave is what SaveStructureFrom takes from the world, as /structure save's flags.
type StructureSave struct {
	// IncludeEntities saves the entities standing in the box.
	IncludeEntities bool
	// IncludeBlocks saves the blocks; without it every cell is left void.
	IncludeBlocks bool
	// Disk keeps the structure in the world as well as in memory.
	Disk bool
}

// structureBoxError checks a box as BDS does before saving: every side at least 1, x and z
// within the size limit, y within the dimension's heights, and x and z within the world.
func (s *Host) structureBoxError(r *world.Region, at cube.Pos, size [3]int32) error {
	if size[0] < 1 || size[1] < 1 || size[2] < 1 {
		return ErrStructureSize
	}
	if limit := s.StructureLimits().MaxSize; limit > 0 && (size[0] > limit || size[2] > limit) {
		return ErrStructureTooBig
	}
	rg := r.Dimension().Range()
	hi := at.Add(cube.Pos{int(size[0]) - 1, int(size[1]) - 1, int(size[2]) - 1})
	if at[1] < rg[0] || hi[1] > rg[1] {
		return ErrStructureOutside
	}
	for _, v := range [...]int{at[0], at[2], hi[0], hi[2]} {
		if v < -structureWorldEdge || v > structureWorldEdge {
			return ErrStructureOutside
		}
	}
	return nil
}

// structureBoxValid reports whether a box may be saved (structureBoxError finds nothing).
func (s *Host) structureBoxValid(r *world.Region, at cube.Pos, size [3]int32) bool {
	return s.structureBoxError(r, at, size) == nil
}

// SaveStructureFrom saves the box from at of size under a name, as /structure save: done
// gets the error, or nil once it is kept (at once when r holds the whole box, else after the
// other regions did their part). Runs: owner of r.
func (s *Host) SaveStructureFrom(r *world.Region, name string, at cube.Pos, size [3]int32, o StructureSave, done func(error)) {
	if err := s.structureBoxError(r, at, size); err != nil {
		done(err)
		return
	}
	s.captureStructure(r, at, size, captureOptions{blocks: o.IncludeBlocks, entities: o.IncludeEntities}, func(t *mcdb.StructureTemplate) {
		done(s.SaveStructure(name, t, o.Disk))
	})
}

// structureCapture collects a save chunk by chunk. Parts run on the regions owning their
// chunks, maybe at once, so everything they add goes through mu.
type structureCapture struct {
	mu sync.Mutex
	// t is the structure being made; its Layers hold runtime IDs (or StructureVoid) until
	// finish turns them into palette indices.
	t *mcdb.StructureTemplate
	// entities are the saved entities with the order BDS lists them in.
	entities []capturedEntity
}

// capturedEntity is one saved entity and where it goes in the list.
type capturedEntity struct {
	// chunk and seq order entities by chunk (x, then z), then as the chunk lists them.
	chunk [2]int32
	seq   int
	data  map[string]any
}

// captureStructure makes a structure of the box from at of size, as BDS saves one, and
// hands it to done: at once when r holds every chunk, else on the region that took the last
// part. Runs: owner of r.
func (s *Host) captureStructure(r *world.Region, at cube.Pos, size [3]int32, o captureOptions, done func(*mcdb.StructureTemplate)) {
	origin := [3]int32{int32(at[0]), int32(at[1]), int32(at[2])} //nolint:gosec // checked against the world's edge
	c := &structureCapture{t: mcdb.NewStructureTemplate(size, origin)}
	if !o.blocks {
		// BDS saves no cells at all then: an empty index list and an empty palette.
		c.t.Layers = [2][]int32{}
	}
	hi := at.Add(cube.Pos{int(size[0]) - 1, int(size[1]) - 1, int(size[2]) - 1})
	around := 0
	if o.entities {
		around = structureEntityReach
	}
	eachStructureChunk(r, at, hi, around, func(o2 *world.Region, cx, cz int32) {
		s.captureChunk(o2, c, at, hi, cx, cz, o)
	}, func(*world.Region) {
		done(s.finishCapture(c))
	})
}

// captureChunk saves the part of the box in one chunk; of a chunk beside the box, only the
// entities reaching into it. Runs: owner of the chunk.
func (s *Host) captureChunk(r *world.Region, c *structureCapture, lo, hi cube.Pos, cx, cz int32, o captureOptions) {
	blocks := s.reg.Blocks
	air := blocks.Air()
	void, hasVoid := blocks.Block(blockname.StructureVoid)
	x0, x1 := max(lo[0], int(cx)<<4), min(hi[0], int(cx)<<4+15)
	z0, z1 := max(lo[2], int(cz)<<4), min(hi[2], int(cz)<<4+15)
	var ticks []int32
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.t
	if o.blocks {
		for x := x0; x <= x1; x++ {
			for y := lo[1]; y <= hi[1]; y++ {
				for z := z0; z <= z1; z++ {
					pos := cube.Pos{x, y, z}
					i := t.Index(int32(x-lo[0]), int32(y-lo[1]), int32(z-lo[2])) //nolint:gosec // inside the box
					b0, ok := r.Block(pos, 0)
					if !ok || (hasVoid && blocks.Name(b0) == blocks.Name(void)) {
						continue
					}
					t.Layers[0][i] = int32(b0) //nolint:gosec // runtime IDs fit int32
					if b1, _ := r.Block(pos, 1); b1 != air {
						t.Layers[1][i] = int32(b1) //nolint:gosec // runtime IDs fit int32
					}
					var data map[string]any
					if be, ok := r.BlockEntity(pos); ok {
						data = map[string]any{nbtkey.BlockEntityData: maps.Clone(be.SaveData(pos))}
					}
					if ticks = r.AppendTickDelays(ticks[:0], pos); len(ticks) > 0 {
						if data == nil {
							data = map[string]any{}
						}
						list := make([]any, len(ticks))
						for k, d := range ticks {
							list[k] = map[string]any{nbtkey.TickDelay: d}
						}
						data[nbtkey.TickQueueData] = list
					}
					if data != nil {
						t.PositionData[i] = data
					}
				}
			}
		}
	}
	if !o.entities {
		return
	}
	minV, maxV := blockVec(lo), blockVec(hi.Add(cube.Pos{1, 1, 1}))
	seq := 0
	for _, e := range r.AppendEntitiesIn(nil, float32(x0)-structureEntityReach, float32(z0)-structureEntityReach, float32(x1+1)+structureEntityReach, float32(z1+1)+structureEntityReach) {
		if e.Chunk() != (mcdb.ChunkPos{cx, cz}) || !entityInStructure(e, minV, maxV) {
			continue
		}
		saved, ok := e.Saved()
		if !ok {
			continue
		}
		c.entities = append(c.entities, capturedEntity{chunk: [2]int32{cx, cz}, seq: seq, data: withUniqueID(saved)})
		seq++
	}
}

// structureEntityReach is how far outside a saved box an entity's chunk is searched: an
// entity is saved when its box reaches into the saved one, so its position may be outside.
const structureEntityReach = 4

// entityInStructure reports whether a save takes the entity, as BDS: its box overlaps the
// saved box lo to hi, edges touching not counted. An entity without a box counts by its
// position.
func entityInStructure(e *world.Entity, lo, hi mgl32.Vec3) bool {
	elo, ehi, ok := e.ActorBox()
	if !ok {
		elo, ehi, _, _, ok = hitboxOf(e)
	}
	if !ok {
		elo = e.Position()
		return elo[0] >= lo[0] && elo[0] < hi[0] && elo[1] >= lo[1] && elo[1] < hi[1] && elo[2] >= lo[2] && elo[2] < hi[2]
	}
	return elo[0] < hi[0] && ehi[0] > lo[0] && elo[1] < hi[1] && ehi[1] > lo[1] && elo[2] < hi[2] && ehi[2] > lo[2]
}

// finishCapture turns the collected runtime IDs into the palette, in cell order (a cell's
// block, then its second-layer block), as BDS builds it, and puts the entities in order.
func (s *Host) finishCapture(c *structureCapture) *mcdb.StructureTemplate {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.t
	index := map[int32]int32{}
	for i := range t.Layers[0] {
		for l := range t.Layers {
			id := t.Layers[l][i]
			if id == mcdb.StructureVoid {
				continue
			}
			p, ok := index[id]
			if !ok {
				p = int32(len(t.Palette)) //nolint:gosec // a palette is far below 2^31
				index[id] = p
				t.Palette = append(t.Palette, s.paletteEntry(uint32(id)))
			}
			t.Layers[l][i] = p
		}
	}
	slices.SortFunc(c.entities, func(a, b capturedEntity) int {
		return cmp.Or(cmp.Compare(a.chunk[0], b.chunk[0]), cmp.Compare(a.chunk[1], b.chunk[1]), cmp.Compare(a.seq, b.seq))
	})
	t.Entities = make([]map[string]any, len(c.entities))
	for i, e := range c.entities {
		t.Entities[i] = e.data
	}
	return t
}

// paletteEntry is a block as a structure's palette lists it: name, states and the block
// version.
func (s *Host) paletteEntry(id uint32) map[string]any {
	blocks := s.reg.Blocks
	return map[string]any{nbtkey.BlockName: blocks.Name(id), nbtkey.States: maps.Clone(blocks.States(id)), nbtkey.Version: blocks.Version(id)}
}

// eachStructureChunk runs part for every chunk column the box lo..hi touches, on the region
// owning it: at once for chunks r holds, through RunAt for the others. done runs once, after
// every part, on the region that ran the last. The chunks beside the box and up to around blocks
// from it get their part too, but only when loaded. Runs: owner of r.
func eachStructureChunk(r *world.Region, lo, hi cube.Pos, around int, part func(o *world.Region, cx, cz int32), done func(o *world.Region)) {
	cx0, cx1 := int32(lo[0]>>4), int32(hi[0]>>4) //nolint:gosec // inside the world's edge
	cz0, cz1 := int32(lo[2]>>4), int32(hi[2]>>4) //nolint:gosec // inside the world's edge
	inBox := func(cx, cz int32) bool { return cx >= cx0 && cx <= cx1 && cz >= cz0 && cz <= cz1 }
	ax0, ax1 := int32((lo[0]-around)>>4), int32((hi[0]+around)>>4) //nolint:gosec // near the world's edge
	az0, az1 := int32((lo[2]-around)>>4), int32((hi[2]+around)>>4) //nolint:gosec // near the world's edge
	var left atomic.Int64
	left.Store(int64(ax1-ax0+1)*int64(az1-az0+1) + 1)
	finish := func(o *world.Region) {
		if left.Add(-1) == 0 {
			done(o)
		}
	}
	for cx := ax0; cx <= ax1; cx++ {
		for cz := az0; cz <= az1; cz++ {
			at := mcdb.ChunkPos{cx, cz}
			if r.ChunkLoaded(at) {
				part(r, cx, cz)
				finish(r)
				continue
			}
			run := func(o *world.Region) {
				part(o, cx, cz)
				finish(o)
			}
			switch {
			case inBox(cx, cz):
				r.Dimension().RunAt(at, run)
			case !r.Owns(at) && r.Dimension().RunIfLoaded(at, run):
				// Runs there.
			default:
				finish(r)
			}
		}
	}
	// The caller's own count goes last, so done never runs before every part was handed out.
	finish(r)
}

// StructureLoad is how LoadStructureAt places a structure, as /structure load's arguments.
type StructureLoad struct {
	// Name is the name the structure is saved under. A load that has to wait is saved with the
	// world by it and takes what is saved then. Empty for a structure without one: such a load
	// waits in memory only.
	Name string
	// Rotation is quarter turns clockwise, 0 to 3; Mirror protocol.StructureMirrorNone,
	// XAxis, ZAxis or BothAxes. The mirror goes first.
	Rotation, Mirror uint8
	// IncludeEntities places the saved entities (with new unique IDs); IncludeBlocks the
	// blocks.
	IncludeEntities, IncludeBlocks bool
	// Waterlogged keeps the water already in the cells: blocks that hold water are
	// waterlogged and the structure's air leaves the water. Off, cells are replaced whole.
	Waterlogged bool
	// Integrity is the percent of cells placed, 0 to 100, picked with Seed.
	Integrity float32
	// Seed picks the cells integrity leaves out.
	Seed uint32
	// AnimationMode is 0 none, 1 layer by layer, 2 block by block; AnimationTicks is how
	// long an animated load takes, in ticks.
	AnimationMode  uint8
	AnimationTicks int32
	// Owner is the unique ID of the player the structure's owned entities (tamed animals)
	// belong to: who ran the command (PlacedBy) or last edited the structure block. Zero is
	// nobody: they stay tamed with no owner.
	Owner int64
}

// PlacedBy makes p the owner of the structure's owned entities. Runs: anywhere.
func (o *StructureLoad) PlacedBy(p *Player) { o.Owner = p.uniqueID }

// structurePlacement is one load being placed. Parts run on the regions owning their chunks,
// in parallel maybe, and only read it.
type structurePlacement struct {
	s *Host
	t *mcdb.StructureTemplate
	// at is the placed box's lowest corner; size the placed box's size.
	at   cube.Pos
	size [3]int32
	turn structure.Turn
	o    StructureLoad
	// ids are the turned block of each palette entry; ok false for one the registry lacks.
	ids []uint32
	ok  []bool
	// cells are, per template cell index, where the cell lands from at; filled by cells.
	cells [][3]int32
}

// LoadStructureAt places a structure with its lowest corner at at, as /structure load and
// structure blocks do. queued is true when its area is not all loaded and ticking: the load
// then waits until it is, also over a restart, and places everything at once. An animated load
// starts on the next tick. Runs: owner of r.
func (s *Host) LoadStructureAt(r *world.Region, t *mcdb.StructureTemplate, at cube.Pos, o StructureLoad) (queued bool) {
	pl := s.newPlacement(t, at, o)
	lo, hi := pl.box()
	ready := AreaTicking(r, lo, hi)
	l := s.waitingStructure(r.Dimension(), t, at, o)
	if ready && !l.req.Animated() {
		pl.placeAll(r)
		return false
	}
	if ready {
		l.req.Running, l.req.QueuedAt = true, r.CurrentTick()
		l.start(pl)
	}
	s.queueStructure(l)
	return !ready
}

// QueueStructureAt makes a load wait as [Host.LoadStructureAt] does, for a caller with no region in
// the dimension: it is placed once its whole area in d ticks. Runs: anywhere.
func (s *Host) QueueStructureAt(d *world.Dimension, t *mcdb.StructureTemplate, at cube.Pos, o StructureLoad) {
	s.queueStructure(s.waitingStructure(d, t, at, o))
}

// waitingStructure is a load of t at at in d, not started. Runs: anywhere.
func (s *Host) waitingStructure(d *world.Dimension, t *mcdb.StructureTemplate, at cube.Pos, o StructureLoad) *queuedStructure {
	l := &queuedStructure{req: o.request(mcdb.Dimension(s.dimensionID(d)), t, at), owner: o.Owner}
	if l.req.Name == "" {
		l.t = t
	}
	return l
}

// newPlacement resolves the palette, turned, for a load.
func (s *Host) newPlacement(t *mcdb.StructureTemplate, at cube.Pos, o StructureLoad) *structurePlacement {
	turn := structure.Turn{Rotation: o.Rotation % 4, Mirror: o.Mirror % 4}
	pl := &structurePlacement{s: s, t: t, at: at, size: turn.PlacedSize(t.Size), turn: turn, o: o}
	pl.ids, pl.ok = make([]uint32, len(t.Palette)), make([]bool, len(t.Palette))
	for i, e := range t.Palette {
		pl.ids[i], pl.ok[i] = s.turnedBlock(e, turn)
	}
	pl.cells = make([][3]int32, t.Cells())
	for x := range t.Size[0] {
		for y := range t.Size[1] {
			for z := range t.Size[2] {
				px, py, pz := turn.Cell(t.Size, x, y, z)
				pl.cells[t.Index(x, y, z)] = [3]int32{px, py, pz}
			}
		}
	}
	return pl
}

// turnedBlock is a palette entry's block after the turn; false for one the registry does not
// know, even after upgrading an older save.
func (s *Host) turnedBlock(e map[string]any, turn structure.Turn) (uint32, bool) {
	blocks := s.reg.Blocks
	id, err := chunk.BlockPaletteEncoding{Blocks: blocks, Upgrader: s.structures.upgrader()}.DecodeBlockState(e)
	if err != nil {
		return 0, false
	}
	if turn == (structure.Turn{}) {
		return id, true
	}
	name := blocks.Name(id)
	states := maps.Clone(blocks.States(id))
	turn.States(states)
	if next, ok := blocks.StateID(name, states); ok {
		return next, true
	}
	return id, true
}

// placeAll places every cell now, then the entities. BDS sets every cell first and tells the
// neighbours afterwards, in one pass, so support and connection checks see the whole
// structure. Runs: owner of r, which holds every chunk of the box.
func (pl *structurePlacement) placeAll(r *world.Region) {
	pl.settleAll(r, pl.placeLayer(r, -1))
	pl.placeEntities(r)
}

// placeLayer places the cells of one placed y layer, all of them for -1, chunk by chunk, and
// returns the cells it set. Runs: owner of r, which holds every chunk of the box.
func (pl *structurePlacement) placeLayer(r *world.Region, layer int32) (placed []cube.Pos) {
	lo, hi := pl.box()
	eachStructureChunk(r, lo, hi, 0, func(o *world.Region, cx, cz int32) {
		placed = append(placed, pl.placeChunk(o, cx, cz, layer)...)
	}, func(*world.Region) {})
	return placed
}

// settleAll settles every placed cell and tells its neighbours, once all of them are there. Half a
// door, bed or double plant that came without the other half, and a piston's arm without its
// piston, is taken away with no drop, as BDS does. Runs: owner of the cells.
func (pl *structurePlacement) settleAll(r *world.Region, placed []cube.Pos) {
	for _, pos := range placed {
		if b, ok := r.Block(pos, 0); ok && pl.s.halfAlone(r, pos, b) {
			air := pl.s.reg.Blocks.Air()
			pl.s.replaceBlockEntity(r, pos, b, air)
			r.SetBlock(pos, 0, air)
		}
		pl.s.SettleCommandBlock(r, pos)
		r.UpdateNeighbours(pos)
	}
}

// box is the placed box's lowest and highest blocks.
func (pl *structurePlacement) box() (cube.Pos, cube.Pos) {
	return pl.at, pl.at.Add(cube.Pos{int(pl.size[0]) - 1, int(pl.size[1]) - 1, int(pl.size[2]) - 1})
}

// placeChunk places the cells landing in one chunk, in template cell order; layer, when not
// -1, keeps to the cells of that placed y layer. It returns the cells it set, whose
// neighbours the caller then tells. Runs: owner of the chunk.
func (pl *structurePlacement) placeChunk(r *world.Region, cx, cz int32, layer int32) []cube.Pos {
	if !pl.o.IncludeBlocks || pl.t.Blockless() {
		return nil
	}
	var placed []cube.Pos
	for i := range pl.cells {
		if pos, ok := pl.cellIn(int32(i), cx, cz, layer); ok && pl.placeCell(r, int32(i), pos) { //nolint:gosec // a structure's cells fit int32
			placed = append(placed, pos)
		}
	}
	return placed
}

// cellIn reports where cell i lands when it is in chunk cx, cz (and on layer, unless -1)
// and integrity keeps it.
func (pl *structurePlacement) cellIn(i, cx, cz, layer int32) (cube.Pos, bool) {
	c := pl.cells[i]
	pos := pl.at.Add(cube.Pos{int(c[0]), int(c[1]), int(c[2])})
	if int32(pos[0]>>4) != cx || int32(pos[2]>>4) != cz || (layer >= 0 && c[1] != layer) { //nolint:gosec // inside the world's edge
		return pos, false
	}
	return pos, structure.Keeps(pl.o.Integrity, pl.o.Seed, i)
}

// placeCell sets one cell as BDS places it, false when it left the world as it was: a void
// cell, or a block the registry does not know. Runs: owner of the chunk.
func (pl *structurePlacement) placeCell(r *world.Region, i int32, pos cube.Pos) bool {
	s, t := pl.s, pl.t
	b0, ok := pl.block(t.Layers[0], i)
	if !ok {
		return false
	}
	blocks := s.reg.Blocks
	air := blocks.Air()
	b1, has1 := pl.block(t.Layers[1], i)
	if old, ok := r.Block(pos, 0); ok && !pl.o.Waterlogged {
		s.takeReplaced(r, pos, old, b0)
	}
	if pl.o.Waterlogged {
		// The water already there stays: air leaves it, blocks that hold water keep it.
		if cur, _ := r.Block(pos, 0); b0 != air || !isWaterBlock(s, cur) {
			r.SetBlock(pos, 0, b0)
		}
	} else {
		r.SetBlock(pos, 1, air)
		if has1 {
			// The water goes first: a sea pickle set without it is dead.
			r.SetBlock(pos, 1, b1)
		}
		if s.farm != nil && s.farm.IsDoublePlant(b0) {
			s.farm.SetHalf(r, pos, b0)
		} else {
			r.SetBlock(pos, 0, b0)
		}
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
		if be, ok := s.blockEntityMaker(r).Load(pos, saved); ok {
			sb, isStructure := be.(*StructureBlock)
			if isStructure {
				turnStructureBlock(pl.turn, sb)
			}
			r.SetBlockEntity(pos, be)
			if isStructure {
				s.setStructureType(r, pos, sb.Mode)
			}
			r.SendBlockEntity(pos)
		}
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
func (pl *structurePlacement) turnPair(saved map[string]any) {
	x, okX := saved[nbtkey.PairX].(int32)
	z, okZ := saved[nbtkey.PairZ].(int32)
	if !okX || !okZ {
		return
	}
	x, _, z = pl.turn.Cell(pl.t.Size, x-pl.t.Origin[0], 0, z-pl.t.Origin[2])
	saved[nbtkey.PairX], saved[nbtkey.PairZ] = int32(pl.at[0])+x, int32(pl.at[2])+z //nolint:gosec // block coordinates fit int32
}

// blockEntityMaker is the dimension's whole list of block entities, as a chunk load uses:
// circuit's (pistons, moving blocks, comparators, ...) wrap the Host's own. Runs: owner of r.
func (s *Host) blockEntityMaker(r *world.Region) world.BlockEntities {
	if m := r.Dimension().BlockEntityMaker(); m != nil {
		return m
	}
	return chestEntities{s: s}
}

// block is the turned block a layer has at cell i; false for void or an unknown block.
func (pl *structurePlacement) block(layer []int32, i int32) (uint32, bool) {
	if int(i) >= len(layer) {
		return 0, false
	}
	p := layer[i]
	if p < 0 || int(p) >= len(pl.ids) || !pl.ok[p] {
		return 0, false
	}
	return pl.ids[p], true
}

// isWaterBlock reports whether b is water.
func isWaterBlock(s *Host, b uint32) bool {
	return s.reg.Blocks.Properties(b).Material == registry.MaterialWater
}

// placeEntities places the saved entities, turned, each with a new unique ID, on the region
// owning the chunk it lands in. Runs: owner of r.
func (pl *structurePlacement) placeEntities(r *world.Region) {
	if !pl.o.IncludeEntities {
		return
	}
	origin := mgl32.Vec3{float32(pl.t.Origin[0]), float32(pl.t.Origin[1]), float32(pl.t.Origin[2])}
	at := blockVec(pl.at)
	ids := newStructureIDs(pl.s, pl.t.Entities, pl.o.Owner)
	for _, saved := range pl.t.Entities {
		pos, ok := floats(saved[nbtkey.Pos])
		if !ok || len(pos) != 3 {
			continue
		}
		var yaw, pitch float32
		if rot, ok := floats(saved[nbtkey.Rotation]); ok && len(rot) == 2 {
			yaw, pitch = rot[0], rot[1]
		}
		e, yaw := pl.turn.Entity(pl.t.Size, mgl32.Vec3{pos[0], pos[1], pos[2]}.Sub(origin), yaw)
		p := at.Add(e)
		data, id := ids.entity(saved)
		data[nbtkey.Pos] = []float32{p[0], p[1], p[2]}
		data[nbtkey.Rotation] = []float32{yaw, pl.turn.Pitch(pitch)}
		if v, ok := floats(saved[nbtkey.HomePos]); ok && len(v) == 3 {
			// A mob's home goes with it, turned as a position and only then floored, as BDS.
			h, _ := pl.turn.Entity(pl.t.Size, mgl32.Vec3{v[0], v[1], v[2]}.Sub(origin), 0)
			h = blockVec(world.BlockAt(at.Add(h)))
			data[nbtkey.HomePos] = []float32{h[0], h[1], h[2]}
		}
		if v, ok := floats(saved[nbtkey.Motion]); ok && len(v) == 3 {
			v := pl.turn.Motion(mgl32.Vec3{v[0], v[1], v[2]})
			data[nbtkey.Motion] = []float32{v[0], v[1], v[2]}
		}
		cp := world.ChunkPos(int32(world.BlockAt(p)[0]), int32(world.BlockAt(p)[2])) //nolint:gosec // inside the world's edge
		load := func(o *world.Region) { pl.s.loadEntity(o, cp, chunk.Entity{ID: id, Data: data}) }
		if _, ok := r.Block(world.BlockAt(p), 0); ok {
			load(r)
			continue
		}
		r.Dimension().RunAt(cp, load)
	}
}

// animationStep is one step of an animated load: a placed y layer (cell -1) or one cell
// (layer -1), placed on its tick, counted from the load.
type animationStep struct {
	tick  int64
	layer int32
	cell  int32
}

// animationSteps lists an animated load's steps and their ticks, as BDS times them over T
// ticks: layer k of L (1-based, lowest y first) at ceil(k*T/L); block by block, cell i of N
// (1-based, in cell order, every cell taking its slot, void and left-out ones too) at
// ceil(i*T/N), a left-out or void cell placing nothing in its slot.
func (pl *structurePlacement) animationSteps() []animationStep {
	total := int64(pl.o.AnimationTicks)
	var steps []animationStep
	if pl.o.AnimationMode == protocol.AnimationModeLayers {
		layers := int64(pl.size[1])
		for k := int64(1); k <= layers; k++ {
			steps = append(steps, animationStep{tick: ceilDiv(k*total, layers), layer: int32(k - 1), cell: -1}) //nolint:gosec // a layer fits int32
		}
		return steps
	}
	n := int64(len(pl.cells))
	if pl.t.Blockless() {
		return nil
	}
	for i := range pl.cells {
		if !structure.Keeps(pl.o.Integrity, pl.o.Seed, int32(i)) || pl.t.Layers[0][i] == mcdb.StructureVoid { //nolint:gosec // cells fit int32
			continue
		}
		steps = append(steps, animationStep{tick: ceilDiv(int64(i+1)*total, n), layer: -1, cell: int32(i)}) //nolint:gosec // cells fit int32
	}
	return steps
}

// cellsAt is how many cells had their turn after a number of ticks of an animated load, whole
// layers in layer mode: what a restart goes on after.
func (pl *structurePlacement) cellsAt(tick int64) int32 {
	total, n := int64(pl.o.AnimationTicks), int64(len(pl.cells))
	if pl.o.AnimationMode == protocol.AnimationModeLayers {
		layers := int64(pl.size[1])
		return int32(tick * layers / total * (n / layers)) //nolint:gosec // cells fit int32
	}
	return int32(tick * n / total) //nolint:gosec // cells fit int32
}

// ceilDiv is a/b rounded up, for a >= 0 and b > 0.
func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

// placeStep places one step of an animated load. Runs: owner of r, which holds every chunk of
// the box.
func (pl *structurePlacement) placeStep(r *world.Region, st animationStep) {
	if st.cell < 0 {
		pl.settleAll(r, pl.placeLayer(r, st.layer))
		return
	}
	c := pl.cells[st.cell]
	pos := pl.at.Add(cube.Pos{int(c[0]), int(c[1]), int(c[2])})
	if pl.o.IncludeBlocks && pl.placeCell(r, st.cell, pos) {
		pl.settleAll(r, []cube.Pos{pos})
	}
}

// structureBlockSave is a structure block's Save mode at work: the box from the block plus
// its offset, of its size, kept under its name (in the world too with disk). Nothing happens
// without a name or with a box BDS refuses. Runs: owner of r.
func (s *Host) structureBlockSave(r *world.Region, pos cube.Pos, sb *StructureBlock, disk bool) {
	if sb.Name == "" {
		return
	}
	at := pos.Add(cube.Pos{int(sb.Offset[0]), int(sb.Offset[1]), int(sb.Offset[2])})
	name := sb.Name
	s.SaveStructureFrom(r, name, at, sb.Size, StructureSave{IncludeEntities: !sb.IgnoreEntities, IncludeBlocks: !sb.RemoveBlocks, Disk: disk}, func(err error) {
		if err != nil {
			s.log.Debug("structure block save", "name", name, "err", err)
		}
	})
}

// structureBlockLoad is a structure block's Load mode at work: its structure placed with
// the box's corner at the block plus its offset, turned, with its integrity, seed and
// animation. Nothing happens without a name or for a structure found nowhere. Runs: owner of
// r.
func (s *Host) structureBlockLoad(r *world.Region, pos cube.Pos, sb *StructureBlock) {
	if sb.Name == "" {
		return
	}
	t, err := s.Structure(sb.Name)
	if err != nil {
		return
	}
	seed := uint32(sb.Seed) //nolint:gosec // the seed's low 32 bits, as BDS
	if sb.Seed == 0 {
		seed = rand.Uint32() //nolint:gosec // integrity's pick, not a secret
	}
	at := pos.Add(cube.Pos{int(sb.Offset[0]), int(sb.Offset[1]), int(sb.Offset[2])})
	s.LoadStructureAt(r, t, at, StructureLoad{
		Name:     sb.Name,
		Rotation: sb.Rotation, Mirror: sb.Mirror,
		IncludeEntities: !sb.IgnoreEntities, IncludeBlocks: !sb.RemoveBlocks,
		Waterlogged: sb.Waterlogged, Integrity: sb.Integrity, Seed: seed,
		AnimationMode: sb.AnimationMode, AnimationTicks: int32(sb.AnimationSeconds * ticksPerSecond),
		Owner: sb.LastTouched,
	})
}

// StructureSeed is the seed a /structure seed argument names; see structure.Seed.
//
// Deprecated: use structure.Seed. Kept so plugins keep compiling until the old names go.
func StructureSeed(s string) uint32 { return structure.Seed(s) }
