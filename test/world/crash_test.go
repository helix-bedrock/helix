package world_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// closeInTime closes d, failing the test if that does not end.
func closeInTime(t *testing.T, d *world.Dimension) {
	t.Helper()
	closed := make(chan error, 1)
	go func() { closed <- d.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(testwait.Limit):
		t.Fatal("Close never returned")
	}
}

// TestCloseSavesAfterCrash ends a region's tick in each way it can fail, after blocks changed
// in it and in a region far away, and with work still queued: Close returns, both changes and
// the queued one are saved, and every failure is reported.
func TestCloseSavesAfterCrash(t *testing.T) {
	reg := regtest.Vanilla(t)
	stone, _ := reg.Blocks.StateID("minecraft:stone", nil)
	near, far := cube.Pos{1, -40, 1}, cube.Pos{4001, -40, 1}
	queued, last := cube.Pos{2, -40, 1}, cube.Pos{3, -40, 1}
	farChunk := world.ChunkPos(int32(far.X()), 0)
	for name, fail := range map[string]func(r *world.Region){
		"panic":  func(*world.Region) { panic("a tick that fails") },
		"goexit": func(*world.Region) { runtime.Goexit() },
		"parallel": func(r *world.Region) {
			r.Dimension().SetParallel(1, 2)
			r.Parallel(64, func(i int) {
				if i == 0 {
					panic("an item that fails")
				}
				time.Sleep(time.Millisecond)
			})
			// Item 0 ran on a helper: this goroutine fails too.
			panic("a tick that fails")
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			d, db := regiontest.OpenFlatIn(t, reg, dir, nil)
			reported := make(chan struct{}, 8)
			d.Scheduler().SetPanicHandler(func(any, []byte) { reported <- struct{}{} })
			for _, pos := range []mcdb.ChunkPos{{}, farChunk} {
				d.KeepLoaded(world.Box(pos[0]<<4, 0, pos[0]<<4, 0), true)
			}
			regiontest.Run(d, farChunk, func(r *world.Region) { r.SetBlock(far, 0, stone) })
			failing := make(chan struct{})
			regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
				r.SetBlock(near, 0, stone)
				// These four run in one turn, the next: the failure leaves two behind it.
				d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) { close(failing); fail(r) })
				d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) { r.SetBlock(queued, 0, stone) })
				d.RunAt(mcdb.ChunkPos{}, func(*world.Region) { panic("queued work that fails") })
				d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) { r.SetBlock(last, 0, stone) })
			})
			<-failing
			select {
			case <-reported:
			case <-time.After(testwait.Limit):
				t.Error("the failure was not reported")
			}
			// The other region ticks on.
			regiontest.Run(d, farChunk, func(*world.Region) {})
			closeInTime(t, d)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}

			d, db = regiontest.OpenFlatIn(t, reg, dir, nil)
			defer func() { _ = db.Close() }()
			defer closeInTime(t, d)
			for _, pos := range []cube.Pos{near, queued, last, far} {
				regiontest.Run(d, world.ChunkPos(int32(pos.X()), 0), func(r *world.Region) {
					if b, ok := r.Block(pos, 0); !ok || b != stone {
						t.Errorf("block at %v was not saved", pos)
					}
				})
			}
		})
	}
}
