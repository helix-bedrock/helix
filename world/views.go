package world

import (
	"errors"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// What counts as loaded by BDS's rules, for a system that has to do something in chunks Helix
// does not hold (edge.go says why it holds fewer): every chunk of a player's view and of a
// declared area.

// SeenTicker is a Ticker that wants to look at the chunks Helix only sends to players, which
// never reach a region.
type SeenTicker interface {
	// ChunkSeen gets the terrain of the chunk at pos as it was read or made to be sent, to be
	// read only and not kept. It runs on a worker, for several chunks at once.
	ChunkSeen(d *Dimension, pos mcdb.ChunkPos, c *chunk.Chunk)
}

// chunkSeen shows the Ticker the terrain of a chunk read to be sent. Runs: a worker.
func (d *Dimension) chunkSeen(pos mcdb.ChunkPos, c *chunk.Chunk) {
	if st, ok := d.conf.Ticker.(SeenTicker); ok {
		st.ChunkSeen(d, pos, c)
	}
}

// LookAt has a worker read the stored terrain of the chunk at pos for the Ticker's ChunkSeen,
// for a chunk no player may have been sent. One never stored is not made for it. Runs:
// anywhere.
func (d *Dimension) LookAt(pos mcdb.ChunkPos) {
	d.pool.do(pos, prioView, func() {
		if u := d.unsavedAt(pos); u != nil {
			d.chunkSeen(pos, u.save.col.Chunk)
			return
		}
		switch col, err := d.loadTerrain(pos); {
		case err == nil:
			d.chunkSeen(pos, col.Chunk)
		case !errors.Is(err, mcdb.ErrNotFound) && !errors.Is(err, mcdb.ErrUnsaved):
			d.log.Error("load chunk", "pos", pos, "err", err)
		}
	})
}

// View is a player's view zone: the chunks at most Radius chunks from Centre, as the crow
// flies.
type View struct {
	Centre mcdb.ChunkPos
	Radius int32
}

// Contains reports whether the chunk at pos is in the view.
func (v View) Contains(pos mcdb.ChunkPos) bool {
	return dist2(pos, v.Centre) <= int64(v.Radius)*int64(v.Radius)
}

// Views appends the view zone of every player of the dimension to dst, in no fixed order.
// Runs: anywhere but under a Viewer's own calls.
func (d *Dimension) Views(dst []View) []View {
	d.mu.Lock()
	defer d.mu.Unlock()
	for v := range d.viewers {
		v.mu.Lock()
		if v.placed && !v.removed {
			dst = append(dst, View{Centre: v.centre, Radius: v.radius})
		}
		v.mu.Unlock()
	}
	return dst
}

// DeclaredBoxes appends the declared areas to dst (see AreaHold): min X, min Z, max X, max Z,
// chunk coordinates, both ends included. Runs: anywhere.
func (d *Dimension) DeclaredBoxes(dst [][4]int32) [][4]int32 {
	if list := d.areas.list.Load(); list != nil {
		for i := range *list {
			dst = append(dst, (*list)[i].box)
		}
	}
	return dst
}

// Unloads counts the chunks that left the region, by unloading or with another region: while
// it stays the same, a chunk the region had is still there. Runs: owner.
func (r *Region) Unloads() uint64 { return r.chunkDrops }
