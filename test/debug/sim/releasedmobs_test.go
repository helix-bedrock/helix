package sim_test

import (
	"context"
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestReleasedMobsFreed has cows come and go with their chunks, beside an area that stays loaded
// with cows of its own: once a chunk is released nothing keeps its cows in memory.
func TestReleasedMobsFreed(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("loads and releases a crowd of cows")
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
	_, _, x1, _ := w.Area()
	for range 20 {
		w.Host.SpawnMob(w.Dim, entityname.Cow, w.RandomSpot(0), 0)
	}
	first := x1>>4 + 1
	chunks := make([]mcdb.ChunkPos, 0, 25)
	for x := first; x < first+5; x++ {
		for z := int32(-2); z < 3; z++ {
			chunks = append(chunks, mcdb.ChunkPos{x, z})
		}
	}
	const cows = 1000
	for round := range 3 {
		k := w.Dim.KeepLoaded(world.Chunks(chunks...), true)
		if round == 0 {
			_ = w.Do(ctx, chunks[len(chunks)-1], func(*world.Region) {})
			for i := range cows {
				c := chunks[i%len(chunks)]
				w.Host.SpawnMob(w.Dim, entityname.Cow, mgl32.Vec3{float32(c[0]*16) + 1 + float32(i%14), w.Surface(), float32(c[1]*16) + 1 + float32(i/14%14)}, 0)
			}
		}
		var alive []weak.Pointer[world.Entity]
		eventually(t, "the cows", func() bool {
			alive = alive[:0]
			for _, c := range chunks {
				_ = w.Do(ctx, c, func(r *world.Region) {
					for _, e := range r.AppendActorsIn(nil, float32(c[0]*16), float32(c[1]*16), float32(c[0]*16+16), float32(c[1]*16+16)) {
						alive = append(alive, weak.Make(e)) // some twice, in the chunks beside theirs too
					}
				})
			}
			return len(alive) > cows*9/10
		})
		time.Sleep(2 * time.Second)
		k.Release()
		time.Sleep(3 * time.Second)
		for range 3 {
			runtime.GC()
		}
		left := 0
		for _, p := range alive {
			// The few that walked into the area that stays are in a region still.
			if e := p.Value(); e != nil && e.Region() == nil {
				left++
			}
		}
		// A cow a neighbour thought of last may stay until that one thinks again.
		if left > cows/20 {
			t.Errorf("round %d: %d released cows still in memory", round, left)
		}
	}
}
