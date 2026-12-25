package world

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// gateGenerator makes no chunk until open is closed, then notes their order.
type gateGenerator struct {
	orderGenerator
	open chan struct{}
}

// Generate waits for the gate and notes pos.
func (g *gateGenerator) Generate(pos mcdb.ChunkPos, c *chunk.Chunk) error {
	<-g.open
	return g.orderGenerator.Generate(pos, c)
}

// TestPassedChunksNotLoaded flies a player past a hundred places while the workers are busy: once
// they are free they must make the chunks around the player now, not those of every place passed.
// Chunks passed and held again come as usual, whether their load was skipped or not.
func TestPassedChunksNotLoaded(t *testing.T) {
	const (
		radius = 4
		places = 100
		apart  = 12
	)
	gen := &gateGenerator{open: make(chan struct{})}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) {
		c.Generator, c.Workers, c.DiscardGenerated = gen, 2, true
	})
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	for i := range int32(places) {
		v.Move(mcdb.ChunkPos{i * apart, 0}, radius)
		time.Sleep(TickDuration)
	}
	// One place passed is held again before its turn, by a ticket.
	back := mcdb.ChunkPos{10 * apart, 0}
	defer d.KeepLoaded(Chunks(back), true).Release()
	time.Sleep(3 * TickDuration)
	close(gen.open)
	<-v.Ready()
	runAt(t, d, back, func(*Region) {})
	gen.mu.Lock()
	made := slices.Clone(gen.order)
	gen.mu.Unlock()
	// The view, with the ring held around it, and what the workers had begun.
	if most := 3 * len(chunksInRadius(nil, mcdb.ChunkPos{}, radius+2)); len(made) > most {
		t.Errorf("%d chunks were made for a view of %d", len(made), len(chunksInRadius(nil, mcdb.ChunkPos{}, radius)))
	}
	// A place whose loads were skipped loads when a player comes to it.
	v.Move(mcdb.ChunkPos{50 * apart, 0}, radius)
	runAt(t, d, mcdb.ChunkPos{50 * apart, 0}, func(*Region) {})
	waitFor(t, "no load to be left over", func() bool {
		left := 0
		for i := range int32(places) {
			runAt(t, d, mcdb.ChunkPos{i * apart, 0}, func(r *Region) { left += len(r.loading) })
		}
		return left == 0
	})
}

// TestLeftChunksLeaveQueue flies a player past new land while no chunk is made: what is queued must
// be only what somebody waits for, the chunks a ticket holds and those another player on the way
// sees included, however far the flight went. Then all of that must come, and nothing else.
func TestLeftChunksLeaveQueue(t *testing.T) {
	const radius, moves = 8, 200
	gen := &gateGenerator{open: make(chan struct{})}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) {
		c.Generator, c.Workers, c.DiscardGenerated = gen, 1, true
	})
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	v, stands := d.AddViewer(func(packet.Packet) {}, func() {}), d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	defer stands.Close()
	stood, held := mcdb.ChunkPos{0, moves / 2}, mcdb.ChunkPos{0, moves / 4}
	stands.Move(stood, radius)
	defer d.KeepLoaded(Chunks(held), true).Release()
	var at mcdb.ChunkPos
	for range moves {
		at[1]++
		v.Move(at, radius)
		waitFor(t, "the move", func() bool {
			got := make(chan bool, 1)
			d.postViewer(v, func(*Region) { got <- v.lastCentre == at })
			return <-got
		})
	}
	queued := func() (n int) {
		d.pool.mu.Lock()
		defer d.pool.mu.Unlock()
		return len(d.pool.chains)
	}
	// Both views, with the ring held around a zone, the ticket, and the one the worker has begun.
	most := 2*len(chunksInRadius(nil, at, radius+2)) + 2
	t.Logf("%d chunks queued after %d moves", queued(), moves)
	if n := queued(); n > most {
		t.Errorf("%d chunks queued after %d moves, want at most %d", n, moves, most)
	}
	close(gen.open)
	<-v.Ready()
	<-stands.Ready()
	runAt(t, d, held, func(*Region) {})
	for _, one := range []struct {
		v  *Viewer
		at mcdb.ChunkPos
	}{{v, at}, {stands, stood}} {
		waitFor(t, "the view to be sent", func() bool {
			whole := make(chan bool, 1)
			d.postViewer(one.v, func(r *Region) {
				whole <- !slices.ContainsFunc(chunksInRadius(nil, one.at, radius), func(pos mcdb.ChunkPos) bool {
					sent, _, _ := r.ViewerChunkZone(one.v, pos)
					return !sent
				})
			})
			return <-whole
		})
	}
	waitFor(t, "the queue to empty", func() bool { return queued() == 0 })
	gen.mu.Lock()
	defer gen.mu.Unlock()
	if len(gen.order) > most {
		t.Errorf("%d chunks were made, want at most %d", len(gen.order), most)
	}
}

// crowdGenerator notes how many players it is told of and how wide their views are together.
type crowdGenerator struct {
	orderGenerator
	players, across atomic.Int64
}

// SetPlayers implements PlayerCounter.
func (g *crowdGenerator) SetPlayers(n, across int) {
	g.players.Store(int64(n))
	g.across.Store(int64(across))
}

// TestGeneratorKnowsPlayers checks that the generator hears of each player who comes and goes and
// of how far they see, so that it keeps nothing for a dimension everybody left.
func TestGeneratorKnowsPlayers(t *testing.T) {
	gen := new(crowdGenerator)
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) { c.Generator = gen })
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	a := d.AddViewer(func(packet.Packet) {}, func() {})
	b := d.AddViewer(func(packet.Packet) {}, func() {})
	if n := gen.players.Load(); n != 2 {
		t.Errorf("the generator counts %d players of 2", n)
	}
	for i, v := range []*Viewer{a, b} {
		v.Move(mcdb.ChunkPos{}, int32(2+i)) //nolint:gosec // two players
		<-v.Ready()
	}
	if n := gen.across.Load(); n != 5+7 {
		t.Errorf("the generator hears of views %d chunks wide, want 5 and 7", n)
	}
	a.Close()
	b.Close()
	waitFor(t, "the generator to hear that both left", func() bool { return gen.players.Load() == 0 && gen.across.Load() == 0 })
}
