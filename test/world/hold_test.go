package world_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestHold checks that no region of a held dimension ticks, that work queued before the hold has
// run by then, and that the regions tick on after it.
func TestHold(t *testing.T) {
	d := regiontest.OpenFlat(t, regtest.Vanilla(t), nil)
	far := mcdb.ChunkPos{400, 400}
	for _, at := range []mcdb.ChunkPos{{0, 0}, far} {
		regiontest.Run(d, at, func(*world.Region) {})
		defer d.KeepLoaded(world.Radius(at[0]*16+8, at[1]*16+8, 1), true).Release()
	}
	regiontest.Poll(t, "both chunks", func() bool { return regiontest.LoadedChunks(d) == 2 })
	for range 20 {
		var ran atomic.Int32
		d.RunIfLoaded(far, func(*world.Region) { ran.Add(1) })
		h, ok := d.Hold()
		if !ok || len(h.Regions()) != 2 || ran.Load() != 1 {
			t.Fatalf("hold: ok %v, queued work ran %d times", ok, ran.Load())
		}
		r, ok := h.RegionAt(far)
		if !ok || !h.Holds(r) || !r.ChunkLoaded(far) {
			t.Fatal("the held region does not have its chunk")
		}
		before := r.CurrentTick()
		time.Sleep(60 * time.Millisecond)
		if r.CurrentTick() != before {
			t.Fatal("a held region ticked")
		}
		h.Release()
	}
	regiontest.Run(d, far, func(*world.Region) {})
	h, _ := d.Hold()
	go func() { time.Sleep(20 * time.Millisecond); h.Release() }()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Hold(); ok {
		t.Fatal("a closed dimension was held")
	}
}
