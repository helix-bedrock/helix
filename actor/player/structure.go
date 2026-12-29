package player

import (
	"errors"
	"maps"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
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
	// ErrStructureSize is a box with a side under 1 block; see structure.ErrSize.
	ErrStructureSize = structure.ErrSize
	// ErrStructureTooBig is a box past the size limits; see structure.ErrTooBig.
	ErrStructureTooBig = structure.ErrTooBig
	// ErrStructureOutside is a box reaching past the dimension's heights or the world's
	// edge; see structure.ErrOutside.
	ErrStructureOutside = structure.ErrOutside
)

// StructureSave is what SaveStructureFrom takes from the world, as /structure save's flags.
type StructureSave struct {
	// IncludeEntities saves the entities standing in the box.
	IncludeEntities bool
	// IncludeBlocks saves the blocks; without it every cell is left void.
	IncludeBlocks bool
	// Disk keeps the structure in the world as well as in memory.
	Disk bool
}

// checkStructureBox is structure.CheckBox in r's dimension, with the server's size limit.
func (s *Host) checkStructureBox(r *world.Region, at cube.Pos, size [3]int32) error {
	return structure.CheckBox(r.Dimension().Range(), s.StructureLimits().MaxSize, at, size)
}

// captureStructure is structure.Capture for this world's blocks and entities. Runs: owner of r.
func (s *Host) captureStructure(r *world.Region, at cube.Pos, size [3]int32, what structure.Save, done func(*mcdb.StructureTemplate)) {
	what.Box = func(e *world.Entity) (lo, hi mgl32.Vec3, ok bool) {
		lo, hi, _, _, ok = hitboxOf(e)
		return lo, hi, ok
	}
	structure.Capture(r, s.reg.Blocks, at, size, what, done)
}

// SaveStructureFrom saves the box from at of size under a name, as /structure save: done
// gets the error, or nil once it is kept (at once when r holds the whole box, else after the
// other regions did their part). Runs: owner of r.
func (s *Host) SaveStructureFrom(r *world.Region, name string, at cube.Pos, size [3]int32, o StructureSave, done func(error)) {
	if err := s.checkStructureBox(r, at, size); err != nil {
		done(err)
		return
	}
	s.captureStructure(r, at, size, structure.Save{Blocks: o.IncludeBlocks, Entities: o.IncludeEntities}, func(t *mcdb.StructureTemplate) {
		done(s.SaveStructure(name, t, o.Disk))
	})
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

// structurePlacement is one load being placed in a world: the cells by game/structure, whose Site
// it is, and the entities.
type structurePlacement struct {
	*structure.Placement
	s *Host
	// entities places the saved entities; owner is StructureLoad.Owner.
	entities bool
	owner    int64
}

// newPlacement readies a load.
func (s *Host) newPlacement(t *mcdb.StructureTemplate, at cube.Pos, o StructureLoad) *structurePlacement {
	return &structurePlacement{
		s: s, entities: o.IncludeEntities, owner: o.Owner,
		Placement: structure.NewPlacement(s.reg.Blocks, s.structures.upgrader(), t, at, structure.Load{
			Turn: o.turn(), IncludeBlocks: o.IncludeBlocks, Waterlogged: o.Waterlogged,
			Integrity: o.Integrity, Seed: o.Seed, AnimationMode: o.AnimationMode, AnimationTicks: o.AnimationTicks,
		}),
	}
}

// turn is the load's rotation and mirror, each kept within its four values.
func (o *StructureLoad) turn() structure.Turn {
	return structure.Turn{Rotation: o.Rotation % 4, Mirror: o.Mirror % 4}
}

// Replace takes away what the block at pos keeps. Runs: owner of the chunk.
func (pl *structurePlacement) Replace(r *world.Region, pos cube.Pos, old, next uint32) {
	pl.s.takeReplaced(r, pos, old, next)
}

// Set sets the block at pos. Runs: owner of the chunk.
func (pl *structurePlacement) Set(r *world.Region, pos cube.Pos, block uint32) {
	if f := pl.s.farm; f != nil && f.IsDoublePlant(block) {
		f.SetHalf(r, pos, block)
		return
	}
	r.SetBlock(pos, 0, block)
}

// SetBlockEntity gives the block at pos its saved block entity; a structure block's own box turns
// too. Runs: owner of the chunk.
func (pl *structurePlacement) SetBlockEntity(r *world.Region, pos cube.Pos, saved map[string]any, turn structure.Turn) {
	be, ok := pl.s.blockEntityMaker(r).Load(pos, saved)
	if !ok {
		return
	}
	sb, isStructure := be.(*StructureBlock)
	if isStructure {
		turnStructureBlock(turn, sb)
	}
	r.SetBlockEntity(pos, be)
	if isStructure {
		pl.s.setStructureType(r, pos, sb.Mode)
	}
	r.SendBlockEntity(pos)
}

// LoadStructureAt places a structure with its lowest corner at at, as /structure load and
// structure blocks do. queued is true when its area is not all loaded and ticking: the load
// then waits until it is, also over a restart, and places everything at once. An animated load
// starts on the next tick. Runs: owner of r.
func (s *Host) LoadStructureAt(r *world.Region, t *mcdb.StructureTemplate, at cube.Pos, o StructureLoad) (queued bool) {
	pl := s.newPlacement(t, at, o)
	lo, hi := pl.Box()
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

// placeAll places every cell now, then the entities. Runs: owner of r, which holds every chunk of the box.
func (pl *structurePlacement) placeAll(r *world.Region) {
	pl.settleAll(r, pl.Place(r, pl))
	pl.placeEntities(r)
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

// blockEntityMaker is the dimension's whole list of block entities, as a chunk load uses:
// circuit's (pistons, moving blocks, comparators, ...) wrap the Host's own. Runs: owner of r.
func (s *Host) blockEntityMaker(r *world.Region) world.BlockEntities {
	if m := r.Dimension().BlockEntityMaker(); m != nil {
		return m
	}
	return chestEntities{s: s}
}

// placeEntities places the saved entities, turned, each with a new unique ID, on the region
// owning the chunk it lands in. Runs: owner of r.
func (pl *structurePlacement) placeEntities(r *world.Region) {
	if !pl.entities {
		return
	}
	saved := pl.Template().Entities
	ids := newStructureIDs(pl.s, saved, pl.owner)
	for _, e := range saved {
		p, moved, ok := pl.Entity(e)
		if !ok {
			continue
		}
		data, id := ids.entity(e)
		maps.Copy(data, moved)
		cp := world.ChunkPos(int32(world.BlockAt(p)[0]), int32(world.BlockAt(p)[2])) //nolint:gosec // inside the world's edge
		load := func(o *world.Region) { pl.s.loadEntity(o, cp, chunk.Entity{ID: id, Data: data}) }
		if _, ok := r.Block(world.BlockAt(p), 0); ok {
			load(r)
			continue
		}
		r.Dimension().RunAt(cp, load)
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
