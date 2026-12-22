package generator

import (
	"sync"
	"time"
)

// cacheIdle is how long no chunk may be generated before a generator drops its worldgen
// cache. The cache is full after one walk through new land (hundreds of MiB with the
// overworld's phase stages), and with nobody exploring it would stay so for good.
const cacheIdle = time.Minute

// idleCache holds a worldgen cache while chunks are being generated and drops it once
// none was for between cacheIdle and twice that; the next chunk makes a new one. The
// cache only saves repeated work, so a chunk comes out the same either way. Generations
// already running keep the cache they got. It is safe for use by many goroutines at once.
type idleCache[T any] struct {
	make func() *T

	mu    sync.Mutex
	c     *T
	used  bool
	timer *time.Timer
}

// get returns the cache, making it when there is none, and marks it used.
func (c *idleCache[T]) get() *T {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.used = true
	if c.c == nil {
		c.c = c.make()
		if c.timer == nil {
			c.timer = time.AfterFunc(cacheIdle, c.check)
		} else {
			c.timer.Reset(cacheIdle)
		}
	}
	return c.c
}

// check runs every cacheIdle while there is a cache: it drops a cache unused since the
// last check.
func (c *idleCache[T]) check() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.used {
		c.used = false
		c.timer.Reset(cacheIdle)
		return
	}
	c.c = nil
}
