package world

import (
	"errors"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/testwait"
)

// TestYieldLetsHoldsIn has two commands wait for a dimension that is held for long: both get in at the next Yield,
// and the regions stay held after it.
func TestYieldLetsHoldsIn(t *testing.T) {
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() {
		if err := errors.Join(d.Close(), db.Close()); err != nil {
			t.Error(err)
		}
	}()
	long, ok := d.Hold()
	if !ok {
		t.Fatal("closed")
	}
	done := make(chan bool, 2)
	for range cap(done) {
		go func() {
			h, ok := d.Hold()
			if ok {
				h.Release()
			}
			done <- ok
		}()
	}
	until := time.Now().Add(testwait.Limit)
	for left := cap(done); left > 0; {
		if came, open := long.Yield(); !open || !came && time.Now().After(until) {
			t.Fatal("nobody was let in")
		}
		select {
		case ok := <-done:
			if !ok {
				t.Fatal("a hold was refused")
			}
			left--
		case <-time.After(time.Millisecond):
		}
	}
	d.mu.Lock()
	held, ticking := d.held, d.ticking
	d.mu.Unlock()
	if !held || ticking != 0 {
		t.Fatalf("held %v, ticking %d after the yield", held, ticking)
	}
	long.Release()
}
