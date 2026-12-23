package sim_test

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
)

// chunkPlugin hears chunks load and unload, and sets a block in one as it unloads.
type chunkPlugin struct {
	helix.Plugin
	mu      sync.Mutex
	loads   []chunkHeard
	unloads []mcdb.ChunkPos
	// mark is where a block is set as its chunk unloads, markWith the block.
	mark     atomic.Pointer[cube.Pos]
	markWith atomic.Uint32
}

// chunkHeard is a chunk load heard.
type chunkHeard struct {
	pos mcdb.ChunkPos
	new bool
}

func (*chunkPlugin) Info() helix.Info {
	return helix.Info{Name: "Chunks", Description: "Hears chunks."}
}

func (cp *chunkPlugin) Setup(s *helix.Setup) error {
	if err := player.OnChunkLoad(s.Player, func(e *player.ChunkLoadEvent) {
		cp.mu.Lock()
		cp.loads = append(cp.loads, chunkHeard{pos: e.Pos, new: e.New})
		cp.mu.Unlock()
	}, player.Normal); err != nil {
		return err
	}
	return player.OnChunkUnload(s.Player, func(e *player.ChunkUnloadEvent) {
		cp.mu.Lock()
		cp.unloads = append(cp.unloads, e.Pos)
		cp.mu.Unlock()
		if at := cp.mark.Load(); at != nil && world.ChunkPos(int32(at[0]), int32(at[2])) == e.Pos {
			e.Region.SetBlock(*at, 0, cp.markWith.Load())
		}
	}, player.Normal)
}

// loadsOf is the loads heard of the chunk at pos.
func (cp *chunkPlugin) loadsOf(pos mcdb.ChunkPos) []chunkHeard {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	var out []chunkHeard
	for _, h := range cp.loads {
		if h.pos == pos {
			out = append(out, h)
		}
	}
	return out
}

// unloadsOf is how many times the chunk at pos was heard unloading.
func (cp *chunkPlugin) unloadsOf(pos mcdb.ChunkPos) int {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	n := 0
	for _, at := range cp.unloads {
		if at == pos {
			n++
		}
	}
	return n
}

// A plugin hears the chunk a player stands in load as the world starts, a chunk far away load
// new as the player goes there, unload as the player comes back (setting a block in it that
// is saved with it), and load again from the save, with the block, as the player goes there
// again.
func TestChunkEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cp := &chunkPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{cp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	blocks := w.Server.Registry().Blocks
	chunkOf := func(at mgl32.Vec3) mcdb.ChunkPos {
		return world.ChunkPos(int32(math.Floor(float64(at[0]))), int32(math.Floor(float64(at[2]))))
	}
	var stood mgl32.Vec3
	on(func(p *player.Player) { stood = p.Position() })
	alpha.MoveTo(stood)
	home := chunkOf(stood)
	eventually(t, "the home chunk's load heard", func() bool { return len(cp.loadsOf(home)) > 0 })
	if n := cp.unloadsOf(home); n != 0 {
		t.Errorf("the home chunk heard unloading %d times", n)
	}

	goTo := func(to mgl32.Vec3) {
		t.Helper()
		on(func(p *player.Player) {
			if !p.Teleport(p.Dimension(), to, world.Rotation{}) {
				t.Errorf("not teleported to %v", to)
			}
		})
		alpha.MoveTo(to)
	}
	far := stood.Add(mgl32.Vec3{1600, 0, 0})
	away := chunkOf(far)
	goTo(far)
	eventually(t, "the far chunk's load heard", func() bool { return len(cp.loadsOf(away)) == 1 })
	if !cp.loadsOf(away)[0].new {
		t.Error("the far chunk heard loading from a save the first time")
	}
	if n := cp.unloadsOf(away); n != 0 {
		t.Errorf("the far chunk heard unloading %d times while the player is there", n)
	}

	// Home again, the far chunk unloads, and the plugin sets a gold block in it as it does.
	gold, ok := blocks.Block(blockname.GoldBlock)
	if !ok {
		t.Fatal("no gold block")
	}
	mark := world.BlockAt(far.Add(mgl32.Vec3{0, 3, 0}))
	cp.markWith.Store(gold)
	cp.mark.Store(&mark)
	goTo(stood)
	eventually(t, "the far chunk's unload heard", func() bool { return cp.unloadsOf(away) == 1 })
	if n := cp.unloadsOf(home); n != 0 {
		t.Errorf("the home chunk heard unloading %d times", n)
	}

	// There again, it loads from the save, gold block and all.
	cp.mark.Store(nil)
	goTo(far)
	eventually(t, "the far chunk's second load heard", func() bool { return len(cp.loadsOf(away)) == 2 })
	if cp.loadsOf(away)[1].new {
		t.Error("the far chunk heard loading new the second time")
	}
	var b uint32
	on(func(p *player.Player) { b, _ = p.Entity().Region().Block(mark, 0) })
	if b != gold {
		t.Errorf("the block set as the chunk unloaded is %s", blocks.Name(b))
	}
}
