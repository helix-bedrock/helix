package world_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestFindBlocksInAndEachTickIn checks the box scans find only what is inside the box.
func TestFindBlocksInAndEachTickIn(t *testing.T) {
	reg := regtest.Vanilla(t)
	tt := &regiontest.TickLog{}
	d := regiontest.OpenFlat(t, reg, func(c *world.Config) { c.Ticker = tt })
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	gold, _ := reg.Blocks.Block(blockname.GoldBlock)
	in, out := cube.Pos{3, 10, 3}, cube.Pos{20, 10, 3}
	var found []cube.Pos
	var ticks []int64
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		r.SetBlock(in, 0, gold)
		r.SetBlock(out, 0, gold)
		r.ScheduleTick(in, gold, 1000, 0)
		r.ScheduleTick(out, gold, 1000, 0)
		lo, hi := cube.Pos{0, 5, 0}, cube.Pos{10, 15, 10}
		r.FindBlocksIn(lo, hi, func(b uint32) bool { return b == gold }, func(p cube.Pos, _ uint32) { found = append(found, p) })
		r.EachTickIn(lo, hi, func(_ cube.Pos, _ uint32, left int64) { ticks = append(ticks, left) })
	})
	if len(found) != 1 || found[0] != in {
		t.Fatalf("found %v, want only %v", found, in)
	}
	if len(ticks) != 1 || ticks[0] <= 0 || ticks[0] > 1000 {
		t.Fatalf("ticks %v, want one with 1-1000 left", ticks)
	}
}
