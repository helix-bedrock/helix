package world

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/internal/testwait"
)

// TestNetChunkOnDemand checks that a loaded chunk has no network form until a player sees it,
// that players share it, and that it goes with the last of them.
func TestNetChunkOnDemand(t *testing.T) {
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	pos := mcdb.ChunkPos{1, 1}
	defer d.KeepLoaded(Chunks(pos), true).Release()
	encoded := func() (has bool) {
		runtime.GC()
		runAt(t, d, pos, func(r *Region) { has = r.chunks[pos].net.Value() != nil || r.chunks[pos].encoding })
		return has
	}
	if encoded() {
		t.Fatal("a chunk nobody sees was encoded")
	}
	views := make([]*Viewer, 0, 2)
	for range 2 {
		v := d.AddViewer(func(packet.Packet) {}, func() {})
		v.Move(mcdb.ChunkPos{}, 2)
		<-v.Ready()
		views = append(views, v)
	}
	runAt(t, d, pos, func(*Region) {
		a, b := views[0].netAt(pos), views[1].netAt(pos)
		if a == nil || a != b {
			t.Errorf("two players have the forms %p and %p, want one shared", a, b)
		}
	})
	views[0].Close()
	time.Sleep(3 * TickDuration)
	if !encoded() {
		t.Fatal("the form went while a player still had the chunk")
	}
	views[1].Close()
	waitFor(t, "the form to go with its last player", func() bool { return !encoded() })
	d.cache.clear() // what it keeps alive of chunks no region holds
	waitFor(t, "every form to be forgotten", func() bool {
		runtime.GC()
		d.cache.mu.Lock()
		defer d.cache.mu.Unlock()
		return len(d.cache.byPos) == 0
	})
}

func (v *Viewer) netAt(pos mcdb.ChunkPos) *NetChunk {
	v.netMu.Lock()
	defer v.netMu.Unlock()
	return v.nets[pos].nc
}

// blockClient is what a client knows of one block: it asks for its sub chunk some time after it
// is told of the chunk, then follows the block's updates. As a client, it can do nothing with an
// update of a block whose sub chunk it does not have.
type blockClient struct {
	v    *Viewer
	pos  cube.Pos
	lag  time.Duration // from the LevelChunk to its request
	mu   sync.Mutex
	has  bool
	hash uint32
	err  error
}

func (c *blockClient) send(pk packet.Packet) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch pk := pk.(type) {
	case *packet.LevelChunk:
		if at := chunkAt(c.pos); pk.Position != (protocol.ChunkPos{at[0], at[1]}) {
			return
		}
		c.has = false
		req := &packet.SubChunkRequest{
			Position: protocol.SubChunkPos{pk.Position[0], int32(c.pos[1] >> 4), pk.Position[1]},
			Offsets:  []protocol.SubChunkOffset{{}},
		}
		time.AfterFunc(c.lag, func() { c.v.SubChunks(req) })
	case *packet.SubChunk:
		if pk.SubChunkEntries[0].Result != protocol.SubChunkResultSuccess {
			c.err = fmt.Errorf("sub chunk refused: %+v", pk)
			return
		}
		data, _ := pk.SubChunkEntries[0].RawPayload.Value()
		c.has, c.hash = true, payloadBlock(data, c.pos)
	case *packet.UpdateBlock:
		if c.has && pk.Position == (protocol.BlockPos{int32(c.pos[0]), int32(c.pos[1]), int32(c.pos[2])}) && pk.Layer == 0 {
			c.hash = pk.NewBlockRuntimeID
		}
	}
}

// payloadBlock reads the block at pos from a sub chunk as the client gets it.
func payloadBlock(b []byte, pos cube.Pos) uint32 {
	bits, b := int(b[3]>>1), b[4:]
	index := 0
	if bits > 0 {
		perWord := 32 / bits
		cell := pos[0]&15<<8 | pos[2]&15<<4 | pos[1]&15
		word := binary.LittleEndian.Uint32(b[cell/perWord*4:])
		index = int(word>>(cell%perWord*bits)) & (1<<bits - 1)
		b = b[(4096+perWord-1)/perWord*4:]
		_, n := binary.Varint(b)
		b = b[n:]
	}
	for ; index > 0; index-- {
		_, n := binary.Varint(b)
		b = b[n:]
	}
	h, _ := binary.Varint(b)
	return uint32(int32(h)) //nolint:gosec // the hash's raw bits
}

// flipTicker changes a block at the end of every tick, as a fast redstone clock does.
type flipTicker struct {
	*testTicker
	pos    cube.Pos
	flip   func(r *Region, pos cube.Pos)
	paused *atomic.Bool
}

func (f *flipTicker) AfterEntities(r *Region) {
	if _, ok := r.chunkAt(f.pos); ok && !f.paused.Load() {
		f.flip(r, f.pos)
	}
}
func (*flipTicker) ChunkTicked(*Region, mcdb.ChunkPos)                       {}
func (*flipTicker) ChunkArrived(*Region, mcdb.ChunkPos)                      {}
func (*flipTicker) RegionsMerged(_, _ *Region)                               {}
func (*flipTicker) RegionSplit(_, _ *Region, _ func(pos mcdb.ChunkPos) bool) {}

// TestChangeWhileEncoding has players come and go, near and from another region, around a
// chunk that changes every tick, and one that changes at any moment and is unloaded now and
// then: every player gets both chunks, and ends with the blocks the server has.
func TestChangeWhileEncoding(t *testing.T) {
	reg := vanillaRegistry(t)
	names := []string{blockname.Stone, blockname.Dirt, blockname.Glass, blockname.GoldBlock, blockname.IronBlock}
	blocks := make([]uint32, 0, len(names))
	for _, name := range names {
		b, ok := reg.Blocks.Block(name)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		blocks = append(blocks, b)
	}
	var paused atomic.Bool
	var n atomic.Int64
	flip := func(r *Region, pos cube.Pos) { r.SetBlock(pos, 0, blocks[n.Add(1)%int64(len(blocks))]) }
	clock, loose := cube.Pos{3, -50, 5}, cube.Pos{35, -50, 7} // chunks 0 and 2
	d, db := openDimWith(t, reg, t.TempDir(), func(c *Config) {
		c.SimulationDistance, c.SectionShift, c.EntityViewRadius2 = 1, 1, 4
		c.Ticker = &flipTicker{testTicker: &testTicker{air: reg.Blocks.Air()}, pos: clock, flip: flip, paused: &paused}
	})
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	defer d.KeepLoaded(Chunks(chunkAt(clock)), true).Release()

	stop, wg := make(chan struct{}), sync.WaitGroup{}
	defer wg.Wait()
	defer close(stop)
	wg.Go(func() {
		looseAt := Chunks(chunkAt(loose))
		for i := 0; ; i++ {
			var k *Ticket
			if i%3 > 0 {
				k = d.KeepLoaded(looseAt, false)
			}
			for range 40 {
				if !paused.Load() {
					d.RunIfLoaded(chunkAt(loose), func(r *Region) { flip(r, loose) })
				}
				select {
				case <-stop:
					if k != nil {
						k.Release()
					}
					return
				case <-time.After(time.Duration(1+i%5) * time.Millisecond):
				}
			}
			if k != nil {
				k.Release()
			}
		}
	})

	rounds := 6
	if testing.Short() {
		rounds = 4
	}
	regions := 0
	for round := range rounds {
		clients := make([]*blockClient, 0, 16)
		for i := range 8 {
			centre, radius := mcdb.ChunkPos{int32(i%3) - 1, 0}, int32(4)
			if i%4 == 3 {
				centre, radius = mcdb.ChunkPos{12, 0}, 13 // another region's player
			}
			for _, pos := range []cube.Pos{clock, loose} {
				c := &blockClient{pos: pos, lag: time.Duration(i*17) * time.Millisecond}
				c.v = d.AddViewer(c.send, func() {})
				c.v.Move(centre, radius)
				clients = append(clients, c)
			}
			time.Sleep(time.Duration(i*(round%4)) * time.Millisecond)
		}
		regions = max(regions, len(d.Regions()))
		waitFor(t, "every player to get its chunk while it changes", func() bool {
			for _, c := range clients {
				c.mu.Lock()
				ok, err := c.has, c.err
				c.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				if !ok {
					return false
				}
			}
			return true
		})
		paused.Store(true)
		time.Sleep(6 * TickDuration)
		want := map[cube.Pos]uint32{}
		for _, pos := range []cube.Pos{clock, loose} {
			runAt(t, d, chunkAt(pos), func(r *Region) {
				b, _ := r.Block(pos, 0)
				want[pos] = reg.Blocks.Hash(b)
			})
		}
		time.Sleep(2 * TickDuration)
		for i, c := range clients {
			c.mu.Lock()
			if c.hash != want[c.pos] {
				t.Errorf("round %d: player %d has block %#x at %v, the server %#x", round, i, c.hash, c.pos, want[c.pos])
			}
			c.mu.Unlock()
			c.v.Close()
		}
		paused.Store(false)
	}
	if regions < 2 {
		t.Errorf("all players were in one region, want one apart")
	}
}

// TestChangeBeforeSubChunkRequest changes a block after the client was told of its chunk and
// before the client asks for its sub chunks: the answer has the new block. The chunk is one the
// player's region ticks, one of another region, and one only shown.
func TestChangeBeforeSubChunkRequest(t *testing.T) {
	reg := vanillaRegistry(t)
	gold, _ := reg.Blocks.Block(blockname.GoldBlock)
	d, db := openDimWith(t, reg, t.TempDir(), func(c *Config) {
		c.SimulationDistance, c.SectionShift, c.EntityViewRadius2 = 1, 1, 4
	})
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	for _, x := range []int{3, 99, 179} {
		pos := cube.Pos{x, -50, 5}
		told, answered := make(chan struct{}, 1), make(chan *packet.SubChunk, 4)
		v := d.AddViewer(func(pk packet.Packet) {
			switch pk := pk.(type) {
			case *packet.LevelChunk:
				if at := chunkAt(pos); pk.Position == (protocol.ChunkPos{at[0], at[1]}) {
					told <- struct{}{}
				}
			case *packet.SubChunk:
				answered <- pk
			}
		}, func() {})
		v.Move(mcdb.ChunkPos{}, 13)
		<-told
		k := d.KeepLoaded(Chunks(chunkAt(pos)), x == 99)
		runAt(t, d, chunkAt(pos), func(r *Region) { r.SetBlock(pos, 0, gold) })
		if x == 179 { // saved and unloaded again
			k.Release()
			waitFor(t, "the chunk to unload", func() bool { return !d.RunIfLoaded(chunkAt(pos), func(*Region) {}) })
		}
		// The sub chunk below did change with it; a chunk the client was not sent is answered too.
		v.SubChunks(&packet.SubChunkRequest{
			Position: protocol.SubChunkPos{int32(pos[0] >> 4), int32(pos[1] >> 4), 0},
			Offsets:  []protocol.SubChunkOffset{{0, 0, 0}, {1, 0, 0}, {60, 0, 0}, {0, -1, 0}},
		})
		got := map[protocol.SubChunkOffset]protocol.SubChunkEntry{}
		for len(got) < 4 {
			select {
			case pk := <-answered:
				for _, e := range pk.SubChunkEntries {
					got[e.Offset] = e
				}
			case <-time.After(testwait.Limit):
				t.Fatalf("x %d: %d of 4 sub chunks answered", x, len(got))
			}
		}
		data, _ := got[protocol.SubChunkOffset{}].RawPayload.Value()
		if h := payloadBlock(data, pos); h != reg.Blocks.Hash(gold) {
			t.Errorf("x %d: the client gets block %#x, the server has %#x", x, h, reg.Blocks.Hash(gold))
		}
		v.netMu.Lock()
		if len(v.late) > 0 {
			t.Errorf("x %d: %d requests left over", x, len(v.late))
		}
		v.netMu.Unlock()
		v.Close()
		k.Release()
	}
}

// TestChunkGoesWhenAllAsked checks that the network form of a chunk is let go once its player has
// asked for every sub chunk, that one who asks again gets the blocks of now, and that a chunk in
// the player's own region and one only shown both do.
func TestChunkGoesWhenAllAsked(t *testing.T) {
	reg := vanillaRegistry(t)
	gold, _ := reg.Blocks.Block(blockname.GoldBlock)
	d, db := openDimWith(t, reg, t.TempDir(), func(c *Config) { c.SimulationDistance = 1 })
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	for _, x := range []int{3, 99} {
		pos := cube.Pos{x, -50, 5}
		limits, answered := make(chan int32, 1), make(chan *packet.SubChunk, 4)
		v := d.AddViewer(func(pk packet.Packet) {
			switch pk := pk.(type) {
			case *packet.LevelChunk:
				if at := chunkAt(pos); pk.Position == (protocol.ChunkPos{at[0], at[1]}) {
					n, _ := pk.SubChunkLimit.Value()
					limits <- n
				}
			case *packet.SubChunk:
				answered <- pk
			}
		}, func() {})
		v.Move(mcdb.ChunkPos{}, 8)
		n := <-limits
		all := make([]protocol.SubChunkOffset, 0, n)
		for y := range n {
			all = append(all, protocol.SubChunkOffset{0, int8(y), 0}) //nolint:gosec // few sections
		}
		ask := func(offs []protocol.SubChunkOffset) *packet.SubChunk {
			bottom := int32(d.r[0] >> 4) //nolint:gosec // a height is small
			v.SubChunks(&packet.SubChunkRequest{Position: protocol.SubChunkPos{int32(pos[0] >> 4), bottom, 0}, Offsets: offs})
			select {
			case pk := <-answered:
				if len(pk.SubChunkEntries) != len(offs) {
					t.Fatalf("x %d: %d of %d sub chunks answered", x, len(pk.SubChunkEntries), len(offs))
				}
				return pk
			case <-time.After(testwait.Limit):
				t.Fatalf("x %d: no answer", x)
				return nil
			}
		}
		ask(all[1:])
		if v.netAt(chunkAt(pos)) == nil {
			t.Errorf("x %d: the chunk went with a sub chunk still to ask for", x)
		}
		ask(all[:1])
		if v.netAt(chunkAt(pos)) != nil {
			t.Errorf("x %d: the player still has the chunk after asking for all of it", x)
		}
		if d.cache.get(chunkAt(pos)) == nil {
			t.Errorf("x %d: the cache did not keep the chunk", x)
		}
		ask(all[:1])
		d.cache.clear()
		ask(all[:1])
		k := d.KeepLoaded(Chunks(chunkAt(pos)), true)
		runAt(t, d, chunkAt(pos), func(r *Region) { r.SetBlock(pos, 0, gold) })
		data, _ := ask(all[:1]).SubChunkEntries[0].RawPayload.Value()
		if h := payloadBlock(data, pos); h != reg.Blocks.Hash(gold) {
			t.Errorf("x %d: the client gets block %#x, the server has %#x", x, h, reg.Blocks.Hash(gold))
		}
		k.Release()
		v.Close()
	}
}

// TestAbsorbKeepsWhatWaits has a command hold the world while a chunk is asked for: the work it
// runs between two ticks leaves the chunk to be encoded, and packets to be sent, to its region's next
// tick. A region that takes that one in before then must do it, or whoever needs the chunk waits for good.
func TestAbsorbKeepsWhatWaits(t *testing.T) {
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	pos, far := mcdb.ChunkPos{3, 4}, mcdb.ChunkPos{1000, 4}
	for _, at := range []mcdb.ChunkPos{pos, far} {
		defer d.KeepLoaded(Chunks(at), false).Release()
		runAt(t, d, at, func(*Region) {})
	}
	sent := make(chan struct{}, 1)
	v := d.AddViewer(func(pk packet.Packet) {
		if pk, ok := pk.(*packet.LevelChunk); ok && pk.Position == (protocol.ChunkPos{pos[0], pos[1]}) {
			sent <- struct{}{}
		}
	}, func() {})
	defer v.Close()
	h, ok := d.Hold()
	if !ok {
		t.Fatal("the dimension is closing")
	}
	src, found := h.RegionAt(pos)
	dst, foundFar := h.RegionAt(far)
	if !found || !foundFar || src == dst {
		t.Fatal("the two chunks are not in two regions")
	}
	v.known[pos], v.waiting[pos] = true, true
	d.want(pos, v)
	h.Settle()
	src.chunkPackets = append(src.chunkPackets, chunkPacket{chunk: pos})
	src.outbox = append(src.outbox, outItem{})
	d.mu.Lock()
	d.absorbAll(dst, []*Region{src})
	d.mu.Unlock()
	if len(dst.chunkPackets) != 1 || len(dst.outbox) != 1 {
		t.Errorf("%d chunk packets and %d entity packets came along, want 1 of each", len(dst.chunkPackets), len(dst.outbox))
	}
	clear(dst.chunkPackets)
	clear(dst.outbox)
	dst.chunkPackets, dst.outbox = dst.chunkPackets[:0], dst.outbox[:0]
	h.Release()
	select {
	case <-sent:
	case <-time.After(testwait.Limit):
		t.Fatal("the player never got the chunk")
	}
}
