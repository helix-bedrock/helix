// Package regiontest runs parts of tests on a dimension's regions.
package regiontest

import (
	"runtime"

	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/world"
)

// Run runs fn on the region that owns the chunk at pos and waits for it. fn may end the test
// with Fatal or FailNow: that ends the goroutine it is called on, the region's, so Run ends the
// caller's as well, and the test fails with fn's message instead of waiting for ever. Call it on
// the test's goroutine.
func Run(d *world.Dimension, pos mcdb.ChunkPos, fn func(r *world.Region)) {
	done, returned := make(chan struct{}), false
	d.RunAt(pos, func(r *world.Region) {
		defer close(done)
		fn(r)
		returned = true
	})
	<-done
	if !returned {
		runtime.Goexit()
	}
}
