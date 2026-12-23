package sim_test

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/debug/sim"
)

// TestJoinLeaveChurn joins and drops players one after another beside one who stays, and
// checks that each one who left leaves nothing behind: the goroutine count and the live
// heap come back to what they were after the first few.
func TestJoinLeaveChurn(t *testing.T) {
	if testing.Short() {
		t.Skip("joins hundreds of players")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	stay, err := sim.NewBot(ctx, w.Memory, "stay", 1, &lat)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stay.Close() }()
	const together = 10 // how many join at the same time
	churn := func(from, n int) {
		t.Helper()
		for at := from; at < from+n; at += together {
			var come sync.WaitGroup
			for i := at; i < at+together; i++ {
				come.Go(func() {
					b, err := sim.NewBot(ctx, w.Memory, fmt.Sprintf("churn%d", i), 1, &lat)
					if err != nil {
						t.Error(err)
						return
					}
					if err := b.Close(); err != nil {
						t.Error(err)
					}
				})
			}
			come.Wait()
			if t.Failed() {
				t.FailNow()
			}
		}
		eventually(t, "everyone who left to be gone", func() bool { return w.Server.PlayerCount() == 1 })
	}
	settle := func() (goroutines int, heap uint64) {
		time.Sleep(2 * time.Second)
		var ms runtime.MemStats
		for range 3 {
			runtime.GC()
		}
		runtime.ReadMemStats(&ms)
		return runtime.NumGoroutine(), ms.HeapAlloc
	}
	churn(0, 20)
	g0, h0 := settle()
	churn(20, 200)
	g1, h1 := settle()
	t.Logf("after 20: %d goroutines, %d KB live; after 220: %d goroutines, %d KB live", g0, h0>>10, g1, h1>>10)
	if g1 > g0+5 {
		t.Errorf("goroutines %d -> %d over 200 players who left", g0, g1)
	}
	if h1 > h0+8<<20 {
		t.Errorf("live heap %d KB -> %d KB over 200 players who left", h0>>10, h1>>10)
	}
}
