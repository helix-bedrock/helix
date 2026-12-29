package playback

import (
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/playback/film"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// place makes the area in the world what it is at the end of the film. What differs is put there as a structure, by the
// rules of /structure load, so blocks settle, redstone and water go on, and entities get IDs of their own.
func (w *show) place() error {
	end, err := w.film.End()
	if err != nil {
		return err
	}
	cells, err := w.lastCells()
	if err != nil {
		return err
	}
	blockEntities := make(map[cube.Pos]map[string]any, len(end.BlockEntities))
	for _, data := range end.BlockEntities {
		if at, ok := film.Place(data); ok {
			blockEntities[at] = data
		}
	}
	entities := make([]map[string]any, 0, len(end.Entities))
	for _, e := range end.Entities {
		entities = append(entities, e.Saved)
	}

	w.eachActor((*world.Entity).Remove)
	for _, r := range w.h.Regions() {
		r.DropRemoved()
	}
	host, r := w.s.r.host, w.regions[w.film.Area.Chunks()[0]]
	load := player.StructureLoad{IncludeBlocks: true, IncludeEntities: true, Integrity: 100}
	load.PlacedBy(w.by)
	if t, at, ok := w.template(cells, blockEntities); ok {
		host.LoadStructureAt(r, t, at, load)
	}
	// The entities stand where they were saved, in or over the area: a structure without blocks takes them all.
	corner := w.corner()
	t := mcdb.NewStructureTemplate([3]int32{1, 1, 1}, origin(corner))
	t.Layers, t.Entities = [2][]int32{}, entities
	host.LoadStructureAt(r, t, corner, load)
	w.h.Settle()
	return nil
}

// corner is the lowest block of the area.
func (w *show) corner() cube.Pos {
	a := w.film.Area
	return cube.Pos{int(a.ChunkX) * film.Width, int(a.Low), int(a.ChunkZ) * film.Width}
}

// origin is at as a structure keeps where it was saved.
func origin(at cube.Pos) [3]int32 {
	return [3]int32{int32(at[0]), int32(at[1]), int32(at[2])} //nolint:gosec // block coordinates fit int32
}

// lastCells are the blocks of every chunk after the last tick, as places in the film's palette.
func (w *show) lastCells() (map[mcdb.ChunkPos][]int32, error) {
	area := w.film.Area
	out := make(map[mcdb.ChunkPos][]int32, len(w.film.Chunks))
	for i := range w.film.Chunks {
		c, err := w.film.Chunk(i)
		if err != nil {
			return nil, err
		}
		cells := make([]int32, area.CellCount())
		film.Cells(c.Runs, func(i int, block int32) { cells[i] = block })
		out[mcdb.ChunkPos{c.X, c.Z}] = cells
	}
	for i := range w.film.Frames {
		fr, err := w.film.Frame(i)
		if err != nil {
			return nil, err
		}
		fr.EachSet(func(s film.Set) { out[world.ChunkPos(s.X, s.Z)][area.Index(s)] = s.Block })
	}
	return out, nil
}

// template is a structure of the blocks that differ from the world's, and of those with a block entity in either, and
// where its lowest corner goes; false if there are none. The other cells of its box are left alone.
func (w *show) template(cells map[mcdb.ChunkPos][]int32, blockEntities map[cube.Pos]map[string]any) (*mcdb.StructureTemplate, cube.Pos, bool) {
	area := w.film.Area
	differ := map[cube.Pos]bool{}
	for at := range blockEntities {
		differ[at] = true
	}
	now := make([]uint32, area.CellCount())
	for pos, last := range cells {
		r := w.regions[pos]
		readCells(r, w.air, area, pos, now)
		x0, z0 := int(pos[0])*film.Width, int(pos[1])*film.Width
		for i, block := range last {
			if b := w.blocks[block]; b.ok && b.id != now[i] {
				x, y, z, _ := area.Cell(i)
				differ[cube.Pos{x0 + int(x), int(y), z0 + int(z)}] = true
			}
		}
		lo := cube.Pos{x0, int(area.Low), z0}
		r.BlockEntitiesIn(lo, lo.Add(cube.Pos{film.Width - 1, int(area.Height) - 1, film.Width - 1}), func(at cube.Pos, _ world.BlockEntity) { differ[at] = true })
	}
	if len(differ) == 0 {
		return nil, cube.Pos{}, false
	}
	var lo, hi cube.Pos
	first := true
	for at := range differ {
		if first {
			lo, hi, first = at, at, false
		}
		for i := range at {
			lo[i], hi[i] = min(lo[i], at[i]), max(hi[i], at[i])
		}
	}
	size := origin(hi.Sub(lo))
	for i := range size {
		size[i]++
	}
	t := mcdb.NewStructureTemplate(size, origin(lo))
	t.Palette = w.film.Palette
	for at := range differ {
		in := origin(at)
		last := cells[world.ChunkPos(in[0], in[2])]
		cell := t.Index(in[0]-int32(lo[0]), in[1]-int32(lo[1]), in[2]-int32(lo[2])) //nolint:gosec // in the box
		block := last[area.Index(film.Set{X: in[0], Y: in[1], Z: in[2]})]
		if !w.blocks[block].ok {
			continue // unknown today: what is there stays
		}
		t.Layers[0][cell] = block
		if extra := last[area.Index(film.Set{X: in[0], Y: in[1], Z: in[2], Layer: 1})]; w.blocks[extra].id != w.air {
			t.Layers[1][cell] = extra
		}
		if data, ok := blockEntities[at]; ok {
			t.PositionData[cell] = map[string]any{nbtkey.BlockEntityData: data}
		}
	}
	return t, lo, true
}
