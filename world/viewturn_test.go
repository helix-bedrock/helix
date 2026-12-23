package world

import (
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// orderGenerator makes empty chunks, a little slower than the ticks ask for them, and notes
// their order.
type orderGenerator struct {
	mu    sync.Mutex
	order []mcdb.ChunkPos
}

// Generate notes pos.
func (g *orderGenerator) Generate(pos mcdb.ChunkPos, _ *chunk.Chunk) error {
	time.Sleep(time.Millisecond)
	g.mu.Lock()
	g.order = append(g.order, pos)
	g.mu.Unlock()
	return nil
}

// TestViewsMadeInTurn has players join far apart at once: their views must be made one after
// another, not all at the same time, or a generator that keeps the terrain around a few places
// makes it again for every chunk.
func TestViewsMadeInTurn(t *testing.T) {
	const (
		players = 8
		radius  = 8
		apart   = 100
	)
	gen := &orderGenerator{}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) { c.Generator, c.Workers = gen, 2 })
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	for i := range int32(players) {
		v := d.AddViewer(func(packet.Packet) {}, func() {})
		defer v.Close()
		v.Move(mcdb.ChunkPos{i * apart, 0}, radius)
	}
	view := len(chunksInRadius(nil, mcdb.ChunkPos{}, radius))
	seen := func() map[int32]int {
		gen.mu.Lock()
		defer gen.mu.Unlock()
		n := map[int32]int{}
		for _, pos := range gen.order {
			n[(pos[0]+apart/2)/apart]++
		}
		return n
	}
	// open is how many views were partly made: past their ticking zone, not finished.
	zone := len(chunksInRadius(nil, mcdb.ChunkPos{}, d.conf.SimulationDistance+2))
	most := 0
	waitFor(t, "every view to be made", func() bool {
		open, done := 0, 0
		for _, n := range seen() {
			switch {
			case n >= view:
				done++
			case n > zone:
				open++
			}
		}
		most = max(most, open)
		return done == players
	})
	if most > players/2 {
		t.Errorf("%d of %d views were being made at once", most, players)
	}
}
