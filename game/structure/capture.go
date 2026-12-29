package structure

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Errors a structure save reports for its box, each one of BDS's /structure messages.
var (
	// ErrSize is a box with a side under 1 block (size.tooSmall).
	ErrSize = errors.New("structure: box too small")
	// ErrTooBig is a box past the size limits (size.tooBig).
	ErrTooBig = errors.New("structure: box too big")
	// ErrOutside is a box reaching past the dimension's heights or the world's edge.
	ErrOutside = errors.New("structure: box outside the world")
)

// worldEdge is how far from 0 a structure's box may reach on x and z, as BDS.
const worldEdge = command.MaxCoord

// CheckBox checks a box as BDS does before saving: every side at least 1, x and z within limit (0
// is none), y within the dimension's heights rg, and x and z within the world.
func CheckBox(rg cube.Range, limit int32, at cube.Pos, size [3]int32) error {
	if size[0] < 1 || size[1] < 1 || size[2] < 1 {
		return ErrSize
	}
	if limit > 0 && (size[0] > limit || size[2] > limit) {
		return ErrTooBig
	}
	_, hi := box(at, size)
	if at[1] < rg[0] || hi[1] > rg[1] {
		return ErrOutside
	}
	for _, v := range [...]int{at[0], at[2], hi[0], hi[2]} {
		if v < -worldEdge || v > worldEdge {
			return ErrOutside
		}
	}
	return nil
}

// box is the lowest and highest blocks of a box from at of size.
func box(at cube.Pos, size [3]int32) (lo, hi cube.Pos) {
	return at, at.Add(cube.Pos{int(size[0]) - 1, int(size[1]) - 1, int(size[2]) - 1})
}

// Save is what a save takes from the world.
type Save struct {
	// Blocks takes the blocks, their block entities and waiting ticks; off leaves every
	// cell void.
	Blocks bool
	// Entities takes the saved entities standing in the box.
	Entities bool
	// Box is the box of an entity that carries none itself (world.Entity.ActorBox), false for
	// one without. Runs: the entity's region.
	Box func(e *world.Entity) (lo, hi mgl32.Vec3, ok bool)
}

// capture collects a save chunk by chunk. Parts run on the regions owning their
// chunks, maybe at once, so everything they add goes through mu.
type capture struct {
	blocks *registry.Blocks
	what   Save
	// lo and hi are the box's lowest and highest blocks.
	lo, hi cube.Pos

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

// Capture makes a structure of the box from at of size, as BDS saves one, and hands it to
// done: at once when r holds every chunk, else on the region that took the last part. Runs:
// owner of r.
func Capture(r *world.Region, blocks *registry.Blocks, at cube.Pos, size [3]int32, what Save, done func(*mcdb.StructureTemplate)) {
	origin := [3]int32{int32(at[0]), int32(at[1]), int32(at[2])} //nolint:gosec // checked against the world's edge
	c := &capture{blocks: blocks, what: what, t: mcdb.NewStructureTemplate(size, origin)}
	c.lo, c.hi = box(at, size)
	if !what.Blocks {
		// BDS saves no cells at all then: an empty index list and an empty palette.
		c.t.Layers = [2][]int32{}
	}
	around := 0
	if what.Entities {
		around = entityReach
	}
	EachChunk(r, c.lo, c.hi, around, c.chunk, func(*world.Region) { done(c.finish()) })
}

// chunk saves the part of the box in one chunk; of a chunk beside the box, only the entities
// reaching into it. Runs: owner of the chunk.
func (c *capture) chunk(r *world.Region, cx, cz int32) {
	blocks, lo, hi := c.blocks, c.lo, c.hi
	air := blocks.Air()
	void, hasVoid := blocks.Block(blockname.StructureVoid)
	x0, x1 := max(lo[0], int(cx)<<4), min(hi[0], int(cx)<<4+15)
	z0, z1 := max(lo[2], int(cz)<<4), min(hi[2], int(cz)<<4+15)
	var ticks []int32
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.t
	if c.what.Blocks {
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
	if !c.what.Entities {
		return
	}
	minV, maxV := world.BlockCorner(lo), world.BlockCorner(hi.Add(cube.Pos{1, 1, 1}))
	seq := 0
	for _, e := range r.AppendEntitiesIn(nil, float32(x0)-entityReach, float32(z0)-entityReach, float32(x1+1)+entityReach, float32(z1+1)+entityReach) {
		if e.Chunk() != (mcdb.ChunkPos{cx, cz}) || !c.what.takes(e, minV, maxV) {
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

// entityReach is how far outside a saved box an entity's chunk is searched: an
// entity is saved when its box reaches into the saved one, so its position may be outside.
const entityReach = 4

// takes reports whether a save takes the entity, as BDS: its box overlaps the
// saved box lo to hi, edges touching not counted. An entity without a box counts by its
// position.
func (s Save) takes(e *world.Entity, lo, hi mgl32.Vec3) bool {
	elo, ehi, ok := e.ActorBox()
	if !ok {
		elo, ehi, ok = s.Box(e)
	}
	if !ok {
		elo = e.Position()
		return elo[0] >= lo[0] && elo[0] < hi[0] && elo[1] >= lo[1] && elo[1] < hi[1] && elo[2] >= lo[2] && elo[2] < hi[2]
	}
	return elo[0] < hi[0] && ehi[0] > lo[0] && elo[1] < hi[1] && ehi[1] > lo[1] && elo[2] < hi[2] && ehi[2] > lo[2]
}

// finish turns the collected runtime IDs into the palette, in cell order (a cell's
// block, then its second-layer block), as BDS builds it, and puts the entities in order.
func (c *capture) finish() *mcdb.StructureTemplate {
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
				t.Palette = append(t.Palette, PaletteEntry(c.blocks, uint32(id)))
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

// PaletteEntry is a block as a structure's palette lists it: name, states and the block
// version.
func PaletteEntry(blocks *registry.Blocks, id uint32) map[string]any {
	return map[string]any{nbtkey.BlockName: blocks.Name(id), nbtkey.States: maps.Clone(blocks.States(id)), nbtkey.Version: blocks.Version(id)}
}

// withUniqueID is a saved entity's data with its unique ID in it, which a chunk keeps beside the
// data for some types.
func withUniqueID(saved chunk.Entity) map[string]any {
	if _, ok := saved.Data[nbtkey.UniqueID].(int64); ok {
		return saved.Data
	}
	data := maps.Clone(saved.Data)
	data[nbtkey.UniqueID] = saved.ID
	return data
}

// EachChunk runs part for every chunk column the box lo..hi touches, on the region
// owning it: at once for chunks r holds, through RunAt for the others. done runs once, after
// every part, on the region that ran the last. The chunks beside the box and up to around blocks
// from it get their part too, but only when loaded. Runs: owner of r.
func EachChunk(r *world.Region, lo, hi cube.Pos, around int, part func(o *world.Region, cx, cz int32), done func(o *world.Region)) {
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
