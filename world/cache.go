package world

import (
	"container/list"
	"runtime"
	"sync"
	"weak"

	"github.com/helix-bedrock/world/mcdb"
)

// netCache finds the encoded chunks of a dimension that are still in memory, so players in the
// same area share one. It keeps alive only the last few used, of chunks no region holds and of
// those a player has asked all of (keep), least recently used out first within a memory budget: a
// player turning around, or one who comes after another, gets those without another load. Shared by every region of the dimension.
type netCache struct {
	mu           sync.Mutex
	budget, used int
	order        *list.List // the chunks kept alive, front is most recent; values are *NetChunk
	kept         map[mcdb.ChunkPos]*list.Element
	// byPos is every encoded chunk that is right for its position and that something, such as a
	// player who has not asked for all of it, still has. A chunk collected takes its own entry out.
	byPos map[mcdb.ChunkPos]weak.Pointer[NetChunk]
}

// newNetCache makes an empty cache keeping up to budget bytes alive.
func newNetCache(budget int) *netCache {
	return &netCache{
		budget: budget, order: list.New(), kept: map[mcdb.ChunkPos]*list.Element{},
		byPos: map[mcdb.ChunkPos]weak.Pointer[NetChunk]{},
	}
}

// get returns the encoded chunk at pos, or nil if none is in memory.
func (c *netCache) get(pos mcdb.ChunkPos) *NetChunk {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.kept[pos]; ok {
		c.order.MoveToFront(e)
	}
	return c.byPos[pos].Value()
}

// put makes nc the encoded chunk at pos, kept alive within the budget if keep is set.
func (c *netCache) put(pos mcdb.ChunkPos, nc *NetChunk, keep bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if was, ok := c.byPos[pos]; !ok || was.Value() != nc {
		c.remove(pos)
		c.byPos[pos] = weak.Make(nc)
		runtime.AddCleanup(nc, c.collected, pos)
	}
	if keep {
		c.hold(pos, nc)
	}
}

// keep holds on to nc for a while after a player has all of it, for the next one who comes here,
// unless it is out of date.
func (c *netCache) keep(nc *NetChunk) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byPos[nc.pos].Value() == nc {
		c.hold(nc.pos, nc)
	}
}

// hold keeps nc, the encoded chunk at pos, alive within the budget. With mu held.
func (c *netCache) hold(pos mcdb.ChunkPos, nc *NetChunk) {
	if e, ok := c.kept[pos]; ok {
		c.order.MoveToFront(e)
		return
	}
	if nc.size > c.budget {
		return
	}
	c.kept[pos] = c.order.PushFront(nc)
	c.used += nc.size
	for c.used > c.budget {
		if old, ok := c.order.Back().Value.(*NetChunk); ok {
			c.letGo(old.pos)
		}
	}
}

// collected takes out the entry of a chunk the garbage collector freed, unless the position
// has a newer one.
func (c *netCache) collected(pos mcdb.ChunkPos) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.byPos[pos]; ok && p.Value() == nil {
		delete(c.byPos, pos)
	}
}

// clear drops every chunk.
func (c *netCache) clear() {
	c.mu.Lock()
	c.order.Init()
	clear(c.kept)
	clear(c.byPos)
	c.used = 0
	c.mu.Unlock()
}

// drop forgets the chunk at pos: it changed.
func (c *netCache) drop(pos mcdb.ChunkPos) {
	c.mu.Lock()
	c.remove(pos)
	c.mu.Unlock()
}

// remove is drop with mu held.
func (c *netCache) remove(pos mcdb.ChunkPos) {
	c.letGo(pos)
	delete(c.byPos, pos)
}

// letGo stops keeping the chunk at pos alive; it is still found while something else has it.
// With mu held.
func (c *netCache) letGo(pos mcdb.ChunkPos) {
	e, ok := c.kept[pos]
	if !ok {
		return
	}
	if nc, ok := e.Value.(*NetChunk); ok {
		c.used -= nc.size
	}
	c.order.Remove(e)
	delete(c.kept, pos)
}
