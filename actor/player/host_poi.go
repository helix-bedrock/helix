package player

import (
	"github.com/helix-bedrock/helix/game/poi"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// The world's points of interest (package poi) as the Host runs them: one index per dimension,
// read from the world's save when the dimensions open, kept right as blocks change and chunks
// load, and saved with the villages.

// poiDim is one dimension's points.
type poiDim struct {
	// d is the dimension.
	d *world.Dimension
	// index holds the points.
	index *poi.Index
	// is is index.Is, made once.
	is func(block uint32) bool
}

// setUpPOI makes the index of every open dimension and reads its saved points. Runs: boot, before
// the dimensions tick.
func (s *Host) setUpPOI() {
	types, err := poi.Vanilla()
	if err != nil {
		s.log.Error("types of points of interest not read", "err", err)
	}
	s.poiTypes = types
	kinds := types.ByState(s.reg.Blocks)
	for _, d := range []*world.Dimension{s.overworld, s.nether, s.end} {
		if d == nil {
			continue
		}
		x := poi.NewIndex(types, kinds, d.Range()[0])
		if st := s.levelStore(); st != nil {
			if err := x.Load(st, mcdb.Dimension(s.dimensionID(d))); err != nil {
				s.log.Error("load points of interest", "err", err)
			}
		}
		s.pois = append(s.pois, poiDim{d: d, index: x, is: x.Is})
	}
}

// poiOf is a dimension's points, nil for a dimension that is not the Host's.
func (s *Host) poiOf(d *world.Dimension) *poiDim {
	for i := range s.pois {
		if s.pois[i].d == d {
			return &s.pois[i]
		}
	}
	return nil
}

// POITypes are the types of points of interest the world keeps. Safe from any goroutine; do not
// change them while the server runs.
func (s *Host) POITypes() *poi.Types { return s.poiTypes }

// POIs are a dimension's points of interest, nil for a dimension that is not the Host's. Safe
// from any goroutine.
func (s *Host) POIs(d *world.Dimension) *poi.Index {
	if p := s.poiOf(d); p != nil {
		return p.index
	}
	return nil
}

// POIBlockRemoved keeps the points right when another type of block took the place of old at pos:
// world.Config's BlockRemoved. Runs: owner of the region.
func (s *Host) POIBlockRemoved(r *world.Region, pos cube.Pos, old uint32) {
	if p := s.poiOf(r.Dimension()); p != nil {
		if block, ok := r.Block(pos, 0); ok {
			p.index.Changed(pos, old, block)
		}
	}
}

// poiChunkLoaded has the points of a chunk that loaded into r follow its blocks. Runs: owner of
// the region.
func (s *Host) poiChunkLoaded(r *world.Region, pos mcdb.ChunkPos) {
	p := s.poiOf(r.Dimension())
	if p == nil {
		return
	}
	var found []poi.Found
	r.FindBlocks(pos, p.is, func(at cube.Pos, block uint32) { found = append(found, poi.Found{Pos: at, Block: block}) })
	p.index.SetChunk(pos, found)
}

// savePOIs writes the points that changed since the last save. Runs: anywhere.
func (s *Host) savePOIs() {
	st := s.levelStore()
	if st == nil {
		return
	}
	for _, p := range s.pois {
		if err := p.index.Save(st, mcdb.Dimension(s.dimensionID(p.d))); err != nil {
			s.log.Error("save points of interest", "err", err)
		}
	}
}
