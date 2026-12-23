package world

import (
	"slices"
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
