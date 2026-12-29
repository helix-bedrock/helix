package world

import (
	"errors"
	"time"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Chunks load in stages. A chunk a region holds (a simulation zone, a ticket,
// RunAt) loads whole: blocks, entities, block entities made live, tick queues
// and light (Dimension.load). A chunk players are only shown, which is most of
// a view, loads only what its network form needs: blocks, biomes and each
// block entity's network data (loadView). Its entities are never decoded and
// its block entities never made live, and a big field the client never sees,
// such as the Items of a chest full of books, is not even read from a store
// that keeps such fields apart (TerrainLoader, BlockEntityViewer). Helix's
// own: BDS loads every chunk it sends whole.

// TerrainLoader is a WorldStore that reads a column's terrain alone: blocks,
// biomes and height map, without entities, tick queues or block entities.
// world/hxdb is one.
type TerrainLoader interface {
	LoadTerrain(pos mcdb.ChunkPos, dim mcdb.Dimension) (*chunk.Column, error)
}

// BlockEntityViewer is a WorldStore that gives a chunk's block entities
// without the fields skip names, never reading those it keeps apart.
// world/hxdb is one.
type BlockEntityViewer interface {
	EachBlockEntityView(chunkPos mcdb.ChunkPos, dim mcdb.Dimension, skip func(name string) bool, fn func(pos cube.Pos, raw []byte) error) error
}

// loadView runs on a worker: it reads or generates the chunk at pos as far as
// its network form needs and gives it to the players waiting. The chunk does
// not join a region; one that is held is loaded whole by load.
func (d *Dimension) loadView(pos mcdb.ChunkPos) {
	if u := d.unsavedAt(pos); u != nil {
		d.publish(pos, encodeNetChunk(pos, d.conf.Dim, u.save.col.Chunk, d.netBorderOf(u.save.col.Extra[borderTag]), encodeNetEntities(u.network), d.light), true)
		return
	}
	made := d.saves.beginNew(tiedPos{d.conf.Dim, pos})
	defer d.saves.endNew(made)
	col, err := d.loadTerrain(pos)
	if errors.Is(err, mcdb.ErrUnsaved) {
		time.AfterFunc(unsavedLoadRetry, func() { d.poolLoad(pos, prioView, nil) })
		return
	}
	if err != nil {
		if !errors.Is(err, mcdb.ErrNotFound) {
			d.log.Error("load chunk", "pos", pos, "err", err)
		}
		// Stores write the ticks down before they return: the list goes back with this worker.
		lent := lendTickList()
		col = &chunk.Column{Chunk: chunk.New(d.conf.Blocks, d.r), ScheduledBlocks: lent, Finalisation: chunk.FinalisationNeedsPopulation}
		defer func() { returnTickList(lent, col.ScheduledBlocks) }()
		if genErr := d.generate(pos, col); genErr != nil {
			d.log.Error("generate chunk", "pos", pos, "err", genErr)
		} else if errors.Is(err, mcdb.ErrNotFound) && !d.conf.DiscardGenerated && !d.saves.paused.Load() {
			// Saved as made, as BDS saves every chunk it generates: coming back reads it
			// instead of generating it again, and it stays as it was first seen.
			stored, err := made.store(func() error { return d.conf.Store.StoreColumn(pos, d.conf.Dim, col) })
			if err != nil {
				d.log.Error("save chunk", "pos", pos, "err", err)
			}
			if !stored {
				// A region had it, and what it is there is what the players must see.
				d.dropMobs(pos)
				if !d.postAt(pos, func(o *Region) { o.produce(pos, prioView) }) {
					d.poolLoad(pos, prioView, nil)
				}
				return
			}
		}
		// Its structure mobs are left to the chunk's first tick, which works them out
		// again (MobRestorer), so a chunk only seen keeps nothing in the generator.
		d.dropMobs(pos)
	} else {
		col.Chunk.ReplaceBiomes(d.resolveBiome)
	}
	if err == nil || !d.conf.DiscardGenerated {
		d.made.add(pos)
	}
	d.chunkSeen(pos, col.Chunk)
	entities := make([]chunk.BlockEntity, 0, len(col.BlockEntities))
	for _, be := range col.BlockEntities {
		entities = append(entities, chunk.BlockEntity{Pos: be.Pos, Data: SavedNetworkData(be.Data)})
	}
	if err == nil {
		if entities, err = d.viewBlockEntities(pos, entities); err != nil {
			d.log.Error("load chunk block entities", "pos", pos, "err", err)
		}
	}
	d.publish(pos, encodeNetChunk(pos, d.conf.Dim, col.Chunk, d.netBorderOf(col.Extra[borderTag]), encodeNetEntities(entities), d.light), true)
}

// loadTerrain reads the chunk's terrain, from the store's terrain call if it
// has one.
func (d *Dimension) loadTerrain(pos mcdb.ChunkPos) (*chunk.Column, error) {
	if tl, ok := d.conf.Store.(TerrainLoader); ok {
		return tl.LoadTerrain(pos, d.conf.Dim)
	}
	col, err := d.conf.Store.LoadColumn(pos, d.conf.Dim)
	if err != nil {
		return nil, err
	}
	col.Entities, col.ScheduledBlocks, col.RandomTicks = nil, nil, nil
	switch d.conf.Store.(type) {
	case BlockEntityViewer, mcdb.BlockEntityLoader:
		// viewBlockEntities reads them.
		col.BlockEntities = nil
	}
	return col, nil
}

// viewBlockEntities appends the network data of the chunk's stored block
// entities to network.
func (d *Dimension) viewBlockEntities(pos mcdb.ChunkPos, network []chunk.BlockEntity) ([]chunk.BlockEntity, error) {
	add := func(at cube.Pos, raw []byte) error {
		network = append(network, chunk.BlockEntity{Pos: at, Data: rawNetworkData(raw)})
		return nil
	}
	switch s := d.conf.Store.(type) {
	case BlockEntityViewer:
		first := len(network)
		if err := s.EachBlockEntityView(pos, d.conf.Dim, networkHiddenTag, add); err != nil {
			return network, err
		}
		l, ok := d.conf.Store.(mcdb.BlockEntityLoader)
		if !ok {
			return network, nil
		}
		// The view leaves out what a few types show: those are read whole.
		for i := first; i < len(network); i++ {
			be := &network[i]
			if !showsHidden(be.Data) {
				continue
			}
			whole, err := l.LoadBlockEntity(pos, d.conf.Dim, be.Pos)
			if err != nil {
				return network, err
			}
			be.Data = clientData(whole)
		}
		return network, nil
	case mcdb.BlockEntityLoader:
		return network, s.EachBlockEntity(pos, d.conf.Dim, add)
	}
	return network, nil
}
