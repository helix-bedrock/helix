package world

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/world/mcdb"
)

// TestHold checks that no region of a held dimension ticks, that work queued before the hold has
// run by then, and that the regions tick on after it.
func TestHold(t *testing.T) {
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	far := mcdb.ChunkPos{400, 400}
	for _, at := range []mcdb.ChunkPos{{0, 0}, far} {
		runAt(t, d, at, func(*Region) {})
		defer d.KeepLoaded(Radius(at[0]*16+8, at[1]*16+8, 1), true).Release()
	}
	waitFor(t, "both chunks", func() bool { return loadedChunks(d) == 2 })
	for range 20 {
		var ran atomic.Int32
		d.RunIfLoaded(far, func(*Region) { ran.Add(1) })
		h, ok := d.Hold()
		if !ok || len(h.Regions()) != 2 || ran.Load() != 1 {
			t.Fatalf("hold: ok %v, queued work ran %d times", ok, ran.Load())
		}
		r, ok := h.RegionAt(far)
		if !ok || !h.Holds(r) || !r.ChunkLoaded(far) {
			t.Fatal("the held region does not have its chunk")
		}
		before := r.ticks
		time.Sleep(60 * time.Millisecond)
		if r.ticks != before {
			t.Fatal("a held region ticked")
		}
		h.Release()
	}
	runAt(t, d, far, func(*Region) {})
	h, _ := d.Hold()
	go func() { time.Sleep(20 * time.Millisecond); h.Release() }()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Hold(); ok {
		t.Fatal("a closed dimension was held")
	}
}
