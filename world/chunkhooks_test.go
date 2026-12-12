package world

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
)

// hookLog keeps what the chunk hooks heard, in order.
type hookLog struct {
	mu    sync.Mutex
	heard []string
}

func (l *hookLog) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.heard = append(l.heard, s)
}

func (l *hookLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.heard)
}

// A chunk loaded only for some work is heard loading once it is set up, made new or read from
// the store, and heard unloading once the work is done, before it is saved: a block set then
// is in the store when it loads again.
func TestChunkHooks(t *testing.T) {
	reg := vanillaRegistry(t)
	d, db := openDim(t, reg, t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	stone, _ := reg.Blocks.Block(blockname.Stone)
	pos := mcdb.ChunkPos{20, 20}
	corner := cube.Pos{320, -55, 320}
	var log hookLog
	d.SetChunkHooks(&ChunkHooks{
		Loaded: func(r *Region, at mcdb.ChunkPos, generated bool) {
			if at == pos {
				_, there := r.Block(corner, 0)
				log.add(fmt.Sprintf("load new=%v there=%v", generated, there))
			}
		},
		Unloading: func(r *Region, at mcdb.ChunkPos) {
			if at == pos {
				log.add("unload")
				r.SetBlock(corner, 0, stone)
			}
		},
	})
	runAt(t, d, pos, func(*Region) {})
	waitFor(t, "the chunk to unload", func() bool { return len(log.list()) >= 2 })
	if got := log.list(); !slices.Equal(got, []string{"load new=true there=true", "unload"}) {
		t.Errorf("heard %v", got)
	}
	runAt(t, d, pos, func(r *Region) {
		if b, _ := r.Block(corner, 0); b != stone {
			t.Errorf("the block set as the chunk unloaded is %s", reg.Blocks.Name(b))
		}
	})
	waitFor(t, "the chunk to unload again", func() bool { return len(log.list()) >= 4 })
	if got := log.list(); !slices.Equal(got[2:], []string{"load new=false there=true", "unload"}) {
		t.Errorf("heard %v", got)
	}
}
