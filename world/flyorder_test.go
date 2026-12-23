package world

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// pacedGenerator takes as long as it says for an empty chunk.
type pacedGenerator time.Duration

// Generate waits.
func (g pacedGenerator) Generate(mcdb.ChunkPos, *chunk.Chunk) error {
	time.Sleep(time.Duration(g))
	return nil
}

// TestFlyerGetsChunksAhead has a player fly over new land faster than its chunks are made. It
// must have the chunk it is in all the same: loaded in the order they were asked for, the chunks
// came when the player had passed them. After the flight the whole view must be there.
func TestFlyerGetsChunksAhead(t *testing.T) {
	const radius, steps = 8, 60
	gen := pacedGenerator(20 * time.Millisecond)
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) { c.Generator, c.Workers = gen, 1 })
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	var (
		mu    sync.Mutex
		at    mcdb.ChunkPos
		have  = map[mcdb.ChunkPos]bool{}
		under int
	)
	v := d.AddViewer(func(pk packet.Packet) {
		if lc, ok := pk.(*packet.LevelChunk); ok {
			mu.Lock()
			pos := mcdb.ChunkPos{lc.Position[0], lc.Position[1]}
			have[pos] = true
			mu.Unlock()
		}
	}, func() {})
	defer v.Close()
	whole := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return !slices.ContainsFunc(chunksInRadius(nil, at, radius), func(pos mcdb.ChunkPos) bool { return !have[pos] })
	}
	v.Move(at, radius)
	waitFor(t, "the first view", whole)
	for range steps {
		mu.Lock()
		if have[at] {
			under++
		}
		at[1]++
		pos := at
		mu.Unlock()
		v.Move(pos, radius)
		time.Sleep(60 * time.Millisecond) // some 3 chunks: 17 new ones come into view, 11 of them held
	}
	t.Logf("the chunk the player was in had come %d of %d times", under, steps)
	if under < steps/3 { // 10 when nothing is put in order, 34 to 38 as it is
		t.Errorf("the chunk the player was in had come only %d of %d times", under, steps)
	}
	waitFor(t, "the whole view after the flight", whole)
}

// TestZonesOfJoinersInTurn has players join far apart at once: the zones they wait for to be
// spawned must be made one after another, before the ring beside any of them, so that the first
// player does not wait for the last one's.
func TestZonesOfJoinersInTurn(t *testing.T) {
	const players, radius, apart = 4, 8, 100
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) {
		c.Generator, c.Workers = pacedGenerator(5*time.Millisecond), 1
	})
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	start := time.Now()
	var ready [players]time.Duration
	var wg sync.WaitGroup
	for i := range players {
		v := d.AddViewer(func(packet.Packet) {}, func() {})
		defer v.Close()
		v.Move(mcdb.ChunkPos{int32(i * apart), 0}, radius)
		wg.Go(func() {
			<-v.Ready()
			ready[i] = time.Since(start)
		})
	}
	wg.Wait()
	first, last := slices.Min(ready[:]), slices.Max(ready[:])
	t.Logf("spawned after %v", ready)
	if first > last*2/3 {
		t.Errorf("the first player waited %v, the last %v: their zones were made side by side", first, last)
	}
}

// TestPoolReorder checks that a load moves both ways among the others, while another job of its
// chunk and a load others wait for too are never put back.
func TestPoolReorder(t *testing.T) {
	p := newPool(1)
	hold, running := make(chan struct{}), make(chan struct{})
	p.do(mcdb.ChunkPos{9, 9}, prioNeeded, func() { close(running); <-hold })
	<-running
	var got []string
	add := func(x int32, name string, prio priority, load bool) {
		p.queue(mcdb.ChunkPos{x, 0}, poolJob{fn: func() { got = append(got, name) }, prio: prio, load: load})
	}
	add(1, "behind", zonePriority(maxTurn, 1), true)
	add(2, "ahead", zonePriority(maxTurn, 60), true)
	add(3, "shared", zonePriority(maxTurn, 4), true)
	add(4, "entity", prioNeeded, false)
	p.reorder([]loadOrder{
		{pos: mcdb.ChunkPos{1, 0}, prio: zonePriority(maxTurn, 50)},
		{pos: mcdb.ChunkPos{2, 0}, prio: zonePriority(maxTurn, 2)},
		{pos: mcdb.ChunkPos{3, 0}, prio: zonePriority(maxTurn, 70), atLeast: true},
		{pos: mcdb.ChunkPos{4, 0}, prio: zonePriority(maxTurn, 80)},
		{pos: mcdb.ChunkPos{5, 0}, prio: zonePriority(maxTurn, 0)}, // nothing queued
	})
	close(hold)
	p.close()
	if want := []string{"entity", "ahead", "shared", "behind"}; !slices.Equal(got, want) {
		t.Errorf("ran %v, want %v", got, want)
	}
}
