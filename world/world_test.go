package world

import (
	"runtime"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// vanillaRegistry is the registry the package's tests share.
func vanillaRegistry(t testing.TB) *registry.Registry {
	t.Helper()
	return regtest.Vanilla(t)
}

// openDim opens the overworld of the world in dir as a flat world.
func openDim(t *testing.T, reg *registry.Registry, dir string) (*Dimension, *mcdb.DB) {
	t.Helper()
	return openDimWith(t, reg, dir, nil)
}

// openDimWith is openDim with edit applied to the configuration.
func openDimWith(t testing.TB, reg *registry.Registry, dir string, edit func(*Config)) (*Dimension, *mcdb.DB) {
	t.Helper()
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := mcdb.Overworld.Range()
	flat, err := ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	conf := DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	if edit != nil {
		edit(&conf)
	}
	d, err := New(conf)
	if err != nil {
		t.Fatal(err)
	}
	return d, db
}

// runAt runs fn on the region owning pos and waits for it. fn may end the test (Fatal).
func runAt(t testing.TB, d *Dimension, pos mcdb.ChunkPos, fn func(*Region)) {
	t.Helper()
	done, returned := make(chan struct{}), false
	d.RunAt(pos, func(r *Region) {
		defer close(done)
		fn(r)
		returned = true
	})
	select {
	case <-done:
		if !returned {
			t.FailNow()
		}
	case <-time.After(testwait.Limit):
		t.Fatalf("RunAt %v never ran", pos)
	}
}

// waitFor polls cond until it holds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(testwait.Limit)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// loadedChunks counts the chunks loaded in every region.
func loadedChunks(d *Dimension) int {
	n := 0
	for _, r := range d.Regions() {
		n += r.Chunks
	}
	return n
}

func TestNetCache(t *testing.T) {
	c := newNetCache(100)
	for i := range int32(5) {
		c.put(mcdb.ChunkPos{i}, &NetChunk{pos: mcdb.ChunkPos{i}, size: 30}, true)
	}
	runtime.GC() // only what the cache keeps alive stays
	if c.used > 100 || c.get(mcdb.ChunkPos{0}) != nil || c.get(mcdb.ChunkPos{4}) == nil {
		t.Fatalf("cache kept the wrong chunks (used %d)", c.used)
	}
}

// TestSaveWaitsForLast checks that a chunk that keeps changing while the workers are busy has one
// copy waiting to be saved, not another for each save that came due, and that its last change is
// saved once they get to it.
func TestSaveWaitsForLast(t *testing.T) {
	const changes = 20
	reg := vanillaRegistry(t)
	d, db := openDimWith(t, reg, t.TempDir(), func(c *Config) { c.Workers, c.SaveDelayTicks = 1, -1 })
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	pos := mcdb.ChunkPos{}
	ticket := d.KeepLoaded(Chunks(pos), true)
	defer ticket.Release()
	stone, _ := reg.Blocks.Block(blockname.Stone)
	last := cube.Pos{0, changes, 0}
	free, most := make(chan struct{}), int32(0)
	runAt(t, d, pos, func(r *Region) {
		busy := make(chan struct{})
		d.pool.do(mcdb.ChunkPos{99, 99}, prioNeeded, func() { close(busy); <-free })
		<-busy
		for y := 1; y <= changes; y++ {
			r.SetBlock(cube.Pos{0, y, 0}, 0, stone)
			r.saveRound()
			most = max(most, r.chunks[pos].saving.Load())
		}
	})
	close(free)
	if most != 1 {
		t.Errorf("%d copies waited after %d changes, want 1", most, changes)
	}
	waitFor(t, "the last change to be saved", func() bool {
		col, err := db.LoadColumn(pos, mcdb.Overworld)
		return err == nil && col.Chunk.Block(0, int16(last[1]), 0, 0) == stone
	})
}
