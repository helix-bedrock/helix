package world_test

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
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
	reg := regtest.Vanilla(t)
	d := regiontest.OpenFlat(t, reg, nil)
	stone, _ := reg.Blocks.Block(blockname.Stone)
	pos := mcdb.ChunkPos{20, 20}
	corner := cube.Pos{320, -55, 320}
	var log hookLog
	d.SetChunkHooks(&world.ChunkHooks{
		Loaded: func(r *world.Region, at mcdb.ChunkPos, generated bool) {
			if at == pos {
				_, there := r.Block(corner, 0)
				log.add(fmt.Sprintf("load new=%v there=%v", generated, there))
			}
		},
		Unloading: func(r *world.Region, at mcdb.ChunkPos) {
			if at == pos {
				log.add("unload")
				r.SetBlock(corner, 0, stone)
			}
		},
	})
	regiontest.Run(d, pos, func(*world.Region) {})
	regiontest.Poll(t, "the chunk to unload", func() bool { return len(log.list()) >= 2 })
	if got := log.list(); !slices.Equal(got, []string{"load new=true there=true", "unload"}) {
		t.Errorf("heard %v", got)
	}
	regiontest.Run(d, pos, func(r *world.Region) {
		if b, _ := r.Block(corner, 0); b != stone {
			t.Errorf("the block set as the chunk unloaded is %s", reg.Blocks.Name(b))
		}
	})
	regiontest.Poll(t, "the chunk to unload again", func() bool { return len(log.list()) >= 4 })
	if got := log.list(); !slices.Equal(got[2:], []string{"load new=false there=true", "unload"}) {
		t.Errorf("heard %v", got)
	}
}
