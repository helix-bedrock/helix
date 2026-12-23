package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// unevenGenerator takes up to its value for an empty chunk, each a different time.
type unevenGenerator time.Duration

// Generate waits.
func (g unevenGenerator) Generate(mcdb.ChunkPos, *chunk.Chunk) error {
	time.Sleep(rand.N(time.Duration(g)))
	return nil
}

// TestEveryHeldChunkComes has players walk, fly, jump and leave, and tickets come and go, on
// the same land, while one worker is far too slow for them, so that loads are put in order
// again, dropped and asked for again all the time. When they stand still every chunk of their
// zones and of the tickets left must load and tick, and every view must be sent: a chunk left out
// stays out for as long as they stand there.
func TestEveryHeldChunkComes(t *testing.T) {
	for seed := range uint64(4) {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			everyHeldChunkComes(t, seed)
		})
	}
}

// everyHeldChunkComes is one round of TestEveryHeldChunkComes.
func everyHeldChunkComes(t *testing.T, seed uint64) {
	const (
		players, tickets  = 5, 3
		radius            = 6
		steps             = 120
		land, ticketReach = 40, 2 // chunks
	)
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) {
		c.Generator, c.Workers = unevenGenerator(8*time.Millisecond), 1
	})
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	r := rand.New(rand.NewPCG(seed, 1))
	anywhere := func() mcdb.ChunkPos { return mcdb.ChunkPos{r.Int32N(land), r.Int32N(land)} }
	join := func() *Viewer { return d.AddViewer(func(packet.Packet) {}, func() {}) }
	keep := func(at mcdb.ChunkPos) *Ticket {
		return d.KeepLoaded(Chunks(chunksInRadius(nil, at, ticketReach)...), true)
	}
	var (
		views  [players]*Viewer
		at     [players]mcdb.ChunkPos
		held   [tickets]*Ticket
		heldAt [tickets]mcdb.ChunkPos
	)
	for i := range views {
		views[i], at[i] = join(), anywhere()
	}
	for i := range held {
		heldAt[i] = anywhere()
		held[i] = keep(heldAt[i])
	}
	for range steps {
		for i := range views {
			switch n := r.IntN(100); {
			case n < 2: // leaves, and another joins
				views[i].Close()
				views[i], at[i] = join(), anywhere()
			case n < 5: // is teleported
				at[i] = anywhere()
			case n < 50: // moves on, or turns back
				at[i][r.IntN(2)] += int32(r.IntN(5) - 2) //nolint:gosec // -2 to 2
			}
			views[i].Move(at[i], radius)
		}
		if i := r.IntN(8 * tickets); i < tickets {
			held[i].Release()
			heldAt[i] = anywhere()
			held[i] = keep(heldAt[i])
		}
		time.Sleep(TickDuration / 2)
	}
	ticks := func(pos mcdb.ChunkPos) bool {
		ok := make(chan bool, 1)
		return d.RunIfLoaded(pos, func(o *Region) {
			recent, _ := o.ChunkTicked(pos)
			ok <- recent
		}) && <-ok
	}
	for i, p := range heldAt {
		for _, pos := range chunksInRadius(nil, p, ticketReach) {
			waitFor(t, "a ticket's chunk to tick", func() bool { return ticks(pos) })
		}
		defer held[i].Release()
	}
	for i, v := range views {
		defer v.Close()
		for _, pos := range chunksInRadius(nil, at[i], d.conf.SimulationDistance) {
			waitFor(t, "a zone's chunk to tick", func() bool { return ticks(pos) })
		}
		waitFor(t, "a view to be sent", func() bool {
			whole := make(chan bool, 1)
			d.postViewer(v, func(o *Region) {
				ok := true
				for _, pos := range chunksInRadius(nil, at[i], radius) {
					sent, _, here := o.ViewerChunkZone(v, pos)
					ok = ok && here && sent
				}
				whole <- ok
			})
			return <-whole
		})
	}
}
