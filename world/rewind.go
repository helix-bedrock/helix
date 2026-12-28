package world

import (
	"math"

	"github.com/helix-bedrock/protocol/packet"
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
// earlier tick: crowd is what CrowdOf said then. It does nothing and reports false when somebody came or left since.
func Rewind(restore func(), crowd Crowd, held ...*Held) bool {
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
	unlock := lockAll(held)
	restore()
	unlock()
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
	return true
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
// a time, so it is called at the pace of the ticks. Nothing in the world moves on.
func (h *Held) Show() {
	for _, r := range h.regions {
		r.planViewers()
		for _, v := range r.viewers {
			r.updateViewer(v)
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

// Still runs fn while no goroutine of a connection reads or changes what the dimensions keep for its player, so fn
// may walk their memory.
func Still(fn func(), held ...*Held) {
	unlock := lockAll(held)
	defer unlock()
	fn()
}

// lockAll takes the locks other goroutines read the held dimensions under, and returns what gives them back.
func lockAll(held []*Held) (unlock func()) {
	var locked []interface{ Unlock() }
	lock := func(l interface {
		Lock()
		Unlock()
	}) {
		l.Lock()
		locked = append(locked, l)
	}
	for _, h := range held {
		lock(&h.d.mu)
		for _, r := range h.regions {
			for _, v := range r.viewers {
				lock(&v.mu)
				lock(&v.netMu)
			}
		}
		lock(&h.d.loadMu)
		for _, r := range h.regions {
			lock(&r.inMu)
		}
	}
	return func() {
		for i := len(locked) - 1; i >= 0; i-- {
			locked[i].Unlock()
		}
	}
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
	v.queue = nil
}

// view lists the chunks of the view as it was last planned.
func (v *Viewer) view() []mcdb.ChunkPos {
	return chunksInRadius(nil, v.lastCentre, max(v.lastRadius, 0))
}
