package world

import (
	"math"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// What a held dimension needs to be recorded, put back and run again (/playback, debug/playback).

// Quiet waits until the workers are done with every chunk they load, encode or save, and takes what they made, so
// nothing is under way outside the regions: then the memory of the world is all there is of it, and a tick that needs
// a chunk always finds it at the same tick.
func (h *Held) Quiet() {
	for {
		h.d.pool.quiet()
		h.Settle()
		if h.d.pool.still() && !h.joining() {
			return
		}
	}
}

// joining reports whether loaded chunks wait for a later tick to join their region (Region.drain).
func (h *Held) joining() bool {
	for _, r := range h.regions {
		if r.addsWait.Load() {
			return true
		}
	}
	return false
}

// Rewind lets restore write the memory of the dimensions back to what it was at an earlier tick, and brings what is
// not memory of the world in line: the players' clients are shown the entities and the changed chunks anew, and every
// chunk is saved again, as the store has a later state. Quiet comes before it. The players must be the ones of the
// earlier tick: crowd is what CrowdOf said then. It reports false when
// restore does, and does nothing when somebody came or left since.
func Rewind(restore func() bool, crowd Crowd, held ...*Held) bool {
	if CrowdOf(held...) != crowd {
		return false
	}
	was := map[*Chunk]uint64{}
	shown := map[*Viewer]map[mcdb.ChunkPos]*Chunk{}
	for _, h := range held {
		h.hideEntities()
		for _, r := range h.regions {
			for _, c := range r.chunks {
				was[c] = c.version
			}
			for _, v := range r.viewers {
				shown[v] = v.sent(r)
			}
		}
	}
	done := restore()
	for _, h := range held {
		h.d.cache.clear()
		for _, r := range h.regions {
			for _, c := range r.chunks {
				c.dirty, c.ticksDirty = true, true
			}
			for _, p := range r.entities {
				clear(p.known)
			}
			for _, v := range r.viewers {
				v.reshow(func(pos mcdb.ChunkPos) bool {
					c := shown[v][pos]
					return c != nil && r.chunks[pos] == c && c.version == was[c]
				})
			}
		}
	}
	return done
}

// Crowd tells whether players or regions came or went in held dimensions: it is another one after that.
type Crowd struct {
	// viewers and regions are how many there are, seen how many players there ever were.
	viewers, regions int
	seen             uint64
}

// CrowdOf returns the crowd of the held dimensions now.
func CrowdOf(held ...*Held) Crowd {
	var c Crowd
	for _, h := range held {
		h.d.mu.Lock()
		c.viewers, c.regions, c.seen = c.viewers+len(h.d.viewers), c.regions+len(h.d.regions), c.seen+h.d.viewerSeq
		h.d.mu.Unlock()
	}
	return c
}

// Show sends the clients what they are to be shown of a world that stands still after a Rewind, a part of the chunks at
// a time, so it is called at the pace of the ticks. Nothing in the world moves on: a player who came to another chunk
// gets its new zones in the next tick, as it would have without this.
func (h *Held) Show() {
	for _, r := range h.regions {
		for _, v := range r.viewers {
			r.sendQueued(v)
		}
		r.sendChunkPackets()
		r.startEncodes()
		r.updateVisibility()
		for _, v := range r.viewers {
			v.unflushed = false
			v.flush()
		}
	}
	h.Quiet()
}

// Sum is one number for where the entities of the held dimension are and how often each chunk changed: two runs
// of the same world that differ in it came out differently.
func (h *Held) Sum() uint64 {
	var sum uint64
	for _, r := range h.regions {
		for pos, c := range r.chunks { // in any order: the sums are added
			sum += mix(uint64(uint32(pos[0])), uint64(uint32(pos[1])), c.version) //nolint:gosec // only the bits count
		}
		for _, e := range r.entities {
			at := e.Position()
			sum += mix(e.conf.RuntimeID, uint64(math.Float32bits(at[0]))<<32|uint64(math.Float32bits(at[1])), uint64(math.Float32bits(at[2])))
		}
	}
	return sum
}

const (
	// fnvOffset and fnvPrime are the constants of the 64-bit FNV-1a hash.
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
)

// mix makes one well spread number of a few, FNV-1a over whole words.
func mix(words ...uint64) uint64 {
	h := uint64(fnvOffset)
	for _, w := range words {
		h = (h ^ w) * fnvPrime
		h ^= h >> 32
	}
	return h
}

// hideEntities has every client remove the entities it is shown: those put back are shown to it as new ones.
func (h *Held) hideEntities() {
	for _, r := range h.regions {
		for _, p := range r.entities {
			for _, k := range p.known {
				p.conf.Viewer.sendEntity(&packet.RemoveActor{EntityUniqueID: k.id})
			}
		}
	}
}

// sent lists the chunks of r the client has.
func (v *Viewer) sent(r *Region) map[mcdb.ChunkPos]*Chunk {
	out := make(map[mcdb.ChunkPos]*Chunk, len(v.known))
	for pos := range v.known {
		if c := r.chunks[pos]; c != nil && !v.waiting[pos] {
			out[pos] = c
		}
	}
	return out
}

// reshow has every chunk of the view sent again but those the client still has as they are.
func (v *Viewer) reshow(has func(pos mcdb.ChunkPos) bool) {
	v.netMu.Lock()
	defer v.netMu.Unlock()
	clear(v.known)
	clear(v.waiting)
	clear(v.late)
	for pos := range v.nets {
		if !has(pos) {
			delete(v.nets, pos)
		}
	}
	for _, pos := range v.view() {
		if has(pos) {
			v.known[pos] = true
		}
	}
	if v.lastRadius >= 0 {
		// Not nil: that asks for new zones, whose order is drawn anew, and the chunks would tick in another order than
		// the first time.
		v.queue = v.view()
	}
}

// view lists the chunks of the view as it was last planned.
func (v *Viewer) view() []mcdb.ChunkPos {
	return chunksInRadius(nil, v.lastCentre, max(v.lastRadius, 0))
}

// What a held dimension needs to be filmed and to have a film shown over it (/playback save, replay). A film is only
// shown to the clients: the world itself keeps every block and entity it has.

// ChunkVersion is a number that is another one after every change of the chunk at pos a client sees, false if it is not
// loaded in this region. Runs: owner.
func (r *Region) ChunkVersion(pos mcdb.ChunkPos) (uint64, bool) {
	c, ok := r.chunks[pos]
	if !ok {
		return 0, false
	}
	return c.version, true
}

// PaintBlock sends block as the one at pos on layer to every player whose client has the chunk, changing nothing in the
// world. Runs: owner.
func (r *Region) PaintBlock(pos cube.Pos, layer uint8, block uint32) {
	r.updateBlock(pos, layer, block)
}

// SpawnPackets are the packets that show e to a player who sees it for the first time, for all alike; nil if it has none.
// Do not change them. Runs: owner.
func (r *Region) SpawnPackets(e *Entity) []packet.Packet { return r.spawnPackets(e) }

// DropRemoved takes the entities of the region that were removed (Entity.Remove) out of it now, not on its next tick.
// Runs: owner.
func (r *Region) DropRemoved() { r.sweepRemoved() }

// Deliver sends the clients what was queued for them (Region.Broadcast) while the world stands still.
func (h *Held) Deliver() {
	for _, r := range h.regions {
		r.sendChunkPackets()
	}
	h.Settle() // what goes to players of other regions
	for _, r := range h.regions {
		for _, v := range r.viewers {
			v.unflushed = false
			v.flush()
		}
	}
}

// Veil has the clients that are shown e remove it, though it stays in the world: Unveil shows it to them again. Only
// while the dimension is held.
func (h *Held) Veil(e *Entity) {
	h.eachSeer(e, func(p *Entity, shown int64) {
		p.conf.Viewer.sendEntity(&packet.RemoveActor{EntityUniqueID: shown})
	})
}

// Unveil shows e again to the clients Veil took it from; nothing for one that left the world since.
func (h *Held) Unveil(e *Entity) {
	r := e.Region()
	if r == nil {
		return
	}
	h.eachSeer(e, func(p *Entity, _ int64) {
		for _, pk := range r.spawnPacketsFor(e, p) {
			p.conf.Viewer.sendEntity(pk)
		}
	})
}

// eachSeer calls fn for every player whose client is shown e, with the unique ID it is shown under.
func (h *Held) eachSeer(e *Entity, fn func(p *Entity, shown int64)) {
	for _, r := range h.regions {
		for _, p := range r.players {
			if k, ok := p.known[e]; ok {
				fn(p, k.id)
			}
		}
	}
}

// Repaint has the chunks in reports true for sent to the clients again as they are in the world, over what PaintBlock
// and PaintBlockEntity showed there. They go out with the next ticks.
func (h *Held) Repaint(in func(pos mcdb.ChunkPos) bool) {
	for _, r := range h.regions {
		for _, v := range r.viewers {
			sent := v.sent(r)
			v.reshow(func(pos mcdb.ChunkPos) bool { return sent[pos] != nil && !in(pos) })
		}
	}
}
