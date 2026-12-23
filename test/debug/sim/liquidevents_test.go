package sim_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// liquidPlugin hears liquids flowing and blocks forming, and refuses each kind while told to.
type liquidPlugin struct {
	helix.Plugin
	mu     sync.Mutex
	flows  []flowHeard
	forms  []formHeard
	refuse sync.Map
}

// flowHeard is a liquid flowing heard.
type flowHeard struct {
	from, to cube.Pos
	liquid   uint32
}

// formHeard is a block forming heard.
type formHeard struct {
	pos, from cube.Pos
	block     uint32
}

func (*liquidPlugin) Info() helix.Info {
	return helix.Info{Name: "Liquids", Description: "Hears liquids."}
}

func (lp *liquidPlugin) refused(kind string) bool {
	_, no := lp.refuse.Load(kind)
	return no
}

func (lp *liquidPlugin) set(kind string, refuse bool) {
	if refuse {
		lp.refuse.Store(kind, true)
	} else {
		lp.refuse.Delete(kind)
	}
}

func (lp *liquidPlugin) Setup(s *helix.Setup) error {
	if err := player.OnBlockFromTo(s.Player, func(e *player.BlockFromToEvent) {
		lp.mu.Lock()
		lp.flows = append(lp.flows, flowHeard{from: e.From, to: e.To, liquid: e.Liquid})
		lp.mu.Unlock()
		if lp.refused("flow") {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnBlockForm(s.Player, func(e *player.BlockFormEvent) {
		lp.mu.Lock()
		lp.forms = append(lp.forms, formHeard{pos: e.Pos, from: e.From, block: e.Block})
		lp.mu.Unlock()
		if lp.refused("form") {
			e.Cancel()
		}
	}, player.Normal)
}

// flowsFrom is the flows heard from from.
func (lp *liquidPlugin) flowsFrom(from cube.Pos) []flowHeard {
	lp.mu.Lock()
	defer lp.mu.Unlock()
	var out []flowHeard
	for _, f := range lp.flows {
		if f.from == from {
			out = append(out, f)
		}
	}
	return out
}

// formsAt is the forms heard at pos.
func (lp *liquidPlugin) formsAt(pos cube.Pos) []formHeard {
	lp.mu.Lock()
	defer lp.mu.Unlock()
	var out []formHeard
	for _, f := range lp.forms {
		if f.pos == pos {
			out = append(out, f)
		}
	}
	return out
}

// abs is the size of n.
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// A plugin hears, refuses and lets through water flowing, lava turning to obsidian by water
// beside or above it, and lava flowing down into water turning it to stone.
func TestLiquidEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	lp := &liquidPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{lp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDInventorySlot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	blocks := w.Server.Registry().Blocks
	var stood mgl32.Vec3
	on(func(p *player.Player) { stood = p.Position() })
	alpha.MoveTo(stood)
	feet := world.BlockAt(stood.Add(mgl32.Vec3{0, 0.5, 0}))
	block := func(name string) uint32 {
		t.Helper()
		id, ok := blocks.Block(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		return id
	}
	air, stone, water, lava := blocks.Air(), block(blockname.Stone), block(blockname.Water), block(blockname.Lava)
	// put sets the blocks, then asks for the liquid's tick at the last.
	put := func(b uint32, at ...cube.Pos) {
		t.Helper()
		on(func(p *player.Player) {
			r := p.Entity().Region()
			for _, pos := range at {
				r.SetBlock(pos, 0, b)
			}
			r.ScheduleTick(at[len(at)-1], b, 1, 0)
		})
	}
	at := func(pos cube.Pos) uint32 {
		t.Helper()
		var b uint32
		on(func(p *player.Player) { b, _ = p.Entity().Region().Block(pos, 0) })
		return b
	}
	isWater := func(b uint32) bool {
		return blocks.Name(b) == blockname.FlowingWater || blocks.Name(b) == blockname.Water
	}

	// A water source on the ground flows to its sides: refused, it stays alone; then let
	// through.
	src := feet.Add(cube.Pos{3, 0, 0})
	put(stone, src.Side(cube.FaceDown))
	lp.set("flow", true)
	put(water, src)
	eventually(t, "the water's flow heard", func() bool { return len(lp.flowsFrom(src)) >= 4 })
	time.Sleep(500 * time.Millisecond)
	for _, f := range lp.flowsFrom(src) {
		if d := f.to.Sub(src); d[1] != 0 || abs(d[0])+abs(d[2]) != 1 {
			t.Errorf("the water flowed to %v from %v", f.to, src)
		}
		if !isWater(f.liquid) {
			t.Errorf("the water's flow heard as %s", blocks.Name(f.liquid))
		}
		if b := at(f.to); b != air {
			t.Errorf("refused, the water flowed to %v: %s", f.to, blocks.Name(b))
		}
	}
	lp.set("flow", false)
	put(water, src)
	eventually(t, "the water flowed", func() bool { return isWater(at(src.Side(cube.FaceEast))) })

	// Lava with water beside it turns to obsidian: refused, it stays lava; then let through.
	lp.set("flow", true)
	lp.set("form", true)
	pool := feet.Add(cube.Pos{-3, 0, 0})
	by := pool.Side(cube.FaceWest)
	put(stone, pool.Side(cube.FaceDown), by.Side(cube.FaceDown))
	put(water, by)
	put(lava, pool)
	eventually(t, "the obsidian heard", func() bool { return len(lp.formsAt(pool)) >= 1 })
	if f := lp.formsAt(pool)[0]; f.from != by || blocks.Name(f.block) != blockname.Obsidian {
		t.Errorf("the obsidian heard as %+v (%s)", f, blocks.Name(f.block))
	}
	if b := at(pool); b != lava {
		t.Errorf("refused, the lava is %s", blocks.Name(b))
	}
	lp.set("form", false)
	// Placed again, it looks at the water beside it again.
	put(air, pool)
	put(lava, pool)
	eventually(t, "the obsidian formed", func() bool { return blocks.Name(at(pool)) == blockname.Obsidian })

	// Lava with water right above it turns to obsidian, asked when placed and again on its
	// tick: refused both times, it stays lava; then let through.
	lp.set("form", true)
	capped := feet.Add(cube.Pos{0, 0, 3})
	put(stone, capped.Side(cube.FaceDown))
	put(water, capped.Side(cube.FaceUp))
	put(lava, capped)
	eventually(t, "the obsidian under water heard twice", func() bool { return len(lp.formsAt(capped)) >= 2 })
	for _, f := range lp.formsAt(capped) {
		if f.from != capped.Side(cube.FaceUp) || blocks.Name(f.block) != blockname.Obsidian {
			t.Errorf("the obsidian under water heard as %+v (%s)", f, blocks.Name(f.block))
		}
	}
	if b := at(capped); b != lava {
		t.Errorf("refused, the lava under water is %s", blocks.Name(b))
	}
	lp.set("form", false)
	put(lava, capped)
	eventually(t, "the obsidian under water formed", func() bool { return blocks.Name(at(capped)) == blockname.Obsidian })

	// Lava flowing down into water turns it to stone: refused, then let through.
	lp.set("form", true)
	pond := feet.Add(cube.Pos{0, -1, -3})
	put(water, pond)
	put(lava, pond.Side(cube.FaceUp))
	eventually(t, "the stone heard", func() bool { return len(lp.formsAt(pond)) >= 1 })
	if f := lp.formsAt(pond)[0]; f.from != pond.Side(cube.FaceUp) || f.block != stone {
		t.Errorf("the stone heard as %+v (%s)", f, blocks.Name(f.block))
	}
	if b := at(pond); !isWater(b) {
		t.Errorf("refused, the water is %s", blocks.Name(b))
	}
	lp.set("form", false)
	put(lava, pond.Side(cube.FaceUp))
	eventually(t, "the stone formed", func() bool { return at(pond) == stone })
}
