package world

import (
	"sync/atomic"

	"github.com/helix-bedrock/world/mcdb"
)

// chunkLoad is one load of a chunk a region asked for, from startLoad until the chunk arrives. A
// player who flies passes chunks faster than they can be generated: a load nobody holds the
// chunk of any more when its turn comes is skipped, or the workers would make everything the
// player ever passed, in that order, before the chunks around it now.
type chunkLoad struct{ state atomic.Int32 }

const (
	// loadQueued is a load whose turn has not come.
	loadQueued int32 = iota
	// loadDropped is one queued whose chunk nothing holds now.
	loadDropped
	// loadStarted is one a worker took on: its chunk arrives.
	loadStarted
	// loadSkipped is one that was dropped when its turn came: no chunk arrives.
	loadSkipped
)

// drop has the load skipped unless it has started or keep is called before its turn. Runs: owner.
func (l *chunkLoad) drop() { l.state.CompareAndSwap(loadQueued, loadDropped) }

// keep takes a drop back, the chunk being held again: false if the load was skipped already and
// another must be asked for. Runs: owner.
func (l *chunkLoad) keep() bool {
	return l.state.CompareAndSwap(loadDropped, loadQueued) || l.state.Load() != loadSkipped
}

// start begins the load on its worker, false if it is to be skipped.
func (l *chunkLoad) start() bool {
	for {
		switch l.state.Load() {
		case loadQueued:
			if l.state.CompareAndSwap(loadQueued, loadStarted) {
				return true
			}
		case loadDropped:
			if l.state.CompareAndSwap(loadDropped, loadSkipped) {
				return false
			}
		default:
			return false // never: a load runs once
		}
	}
}

// again puts a started load back in the queue: the store cannot give the chunk yet.
func (l *chunkLoad) again() { l.state.Store(loadQueued) }

// skipLoad ends the skipped load l of the chunk at pos, on its worker. A player who only sees
// the chunk still gets it.
func (d *Dimension) skipLoad(pos mcdb.ChunkPos, l *chunkLoad) {
	if d.wanted(pos) {
		d.loadView(pos)
	}
	forgot := d.postArrival(pos, func(o *Region) {
		if o.loading[pos] == l {
			delete(o.loading, pos)
		}
		// Asked for since, while the load still looked under way (produce).
		if d.waitedFor(pos) {
			o.produce(pos, prioView)
		}
	})
	if !forgot && d.waitedFor(pos) {
		d.poolLoad(pos, prioView, nil)
	}
}
