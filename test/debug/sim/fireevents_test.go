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
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// firePlugin hears blocks catching fire and burning and fire going out, and refuses each kind
// while told to.
type firePlugin struct {
	helix.Plugin
	mu     sync.Mutex
	heard  []fireHeard
	refuse sync.Map
}

// fireHeard is one event heard.
type fireHeard struct {
	kind        string
	pos, source cube.Pos
	cause       player.IgniteCause
	player      string
	block       uint32
}

func (*firePlugin) Info() helix.Info {
	return helix.Info{Name: "Fire", Description: "Hears fire."}
}

// hear keeps h and reports whether its kind is refused.
func (fp *firePlugin) hear(h fireHeard) bool {
	fp.mu.Lock()
	fp.heard = append(fp.heard, h)
	fp.mu.Unlock()
	_, no := fp.refuse.Load(h.kind)
	return no
}

// set refuses kind, or lets it through.
func (fp *firePlugin) set(kind string, refuse bool) {
	if refuse {
		fp.refuse.Store(kind, true)
	} else {
		fp.refuse.Delete(kind)
	}
}

// of is what was heard of kind.
func (fp *firePlugin) of(kind string) []fireHeard {
	fp.mu.Lock()
	defer fp.mu.Unlock()
	var out []fireHeard
	for _, h := range fp.heard {
		if h.kind == kind {
			out = append(out, h)
		}
	}
	return out
}

func (fp *firePlugin) Setup(s *helix.Setup) error {
	if err := player.OnBlockIgnite(s.Player, func(e *player.BlockIgniteEvent) {
		h := fireHeard{kind: "ignite", pos: e.Pos, source: e.Source, cause: e.Cause}
		if e.Player != nil {
			h.player = e.Player.Name()
		}
		if fp.hear(h) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnBlockBurn(s.Player, func(e *player.BlockBurnEvent) {
		if fp.hear(fireHeard{kind: "burn", pos: e.Pos, source: e.Fire, block: e.Block}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnBlockFade(s.Player, func(e *player.BlockFadeEvent) {
		if fp.hear(fireHeard{kind: "fade", pos: e.Pos, block: e.Block}) {
			e.Cancel()
		}
	}, player.Normal)
}

// A plugin hears, refuses and lets through flint and steel, a block burning in the fire beside
// it, fire going out, lava setting fire near it and lightning's fire.
func TestFireEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	fp := &firePlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{fp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	// Only the test's own random ticks.
	w.Server.SetRandomTickSpeed(0)
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDInventorySlot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	reg := w.Server.Registry()
	blocks, items := reg.Blocks, reg.Items
	var stood mgl32.Vec3
	on(func(p *player.Player) {
		stood = p.Position()
		p.SetGameMode(player.GameModeSurvival)
		p.Host().SetDifficulty(2)
	})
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
	set := func(b uint32, at ...cube.Pos) {
		t.Helper()
		on(func(p *player.Player) {
			for _, pos := range at {
				p.Entity().Region().SetBlock(pos, 0, b)
			}
		})
	}
	at := func(pos cube.Pos) uint32 {
		t.Helper()
		var b uint32
		on(func(p *player.Player) { b, _ = p.Entity().Region().Block(pos, 0) })
		return b
	}
	// tick runs fire's tick (random with random, lava's random tick) at pos until until
	// holds, at most tries times; true if it held.
	tick := func(pos cube.Pos, random bool, tries int, until func() bool) bool {
		t.Helper()
		held := false
		on(func(p *player.Player) {
			r := p.Entity().Region()
			for range tries {
				b, _ := r.Block(pos, 0)
				if random {
					w.Server.Fire().RandomTick(r, pos, b, 0)
				} else {
					w.Server.Fire().QueuedTick(r, pos, b)
				}
				if until() {
					held = true
					return
				}
			}
		})
		return held
	}
	heardMore := func(kind string, than int) func() bool {
		return func() bool { return len(fp.of(kind)) > than }
	}
	air, stone, planks, fire := blocks.Air(), block(blockname.Stone), block(blockname.OakPlanks), block(blockname.Fire)
	isFire := func(b uint32) bool { return blocks.Name(b) == blockname.Fire }

	// Flint and steel on the ground: refused, no fire and no wear; then let through.
	flint, ok := items.ByName(itemname.FlintAndSteel)
	if !ok {
		t.Fatal("no flint and steel")
	}
	on(func(p *player.Player) {
		p.Inventory().SetItem(0, player.ItemStack{Name: itemname.FlintAndSteel, Count: 1})
	})
	worn := func() int32 {
		var d int32
		on(func(p *player.Player) { d = p.Inventory().Item(0).Damage() })
		return d
	}
	ground := feet.Add(cube.Pos{3, -1, 0})
	set(stone, ground)
	set(air, ground.Side(cube.FaceUp))
	light := func() {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(ground[0]), int32(ground[1]), int32(ground[2])}, BlockFace: int32(cube.FaceUp),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 1, 0.5},
			HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(flint.ID)}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	fp.set("ignite", true)
	light()
	eventually(t, "the flint heard", heardMore("ignite", 0))
	if h := fp.of("ignite")[0]; h.pos != ground.Side(cube.FaceUp) || h.cause != player.IgniteFlintAndSteel || h.player != "alpha" {
		t.Errorf("the flint heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if b, d := at(ground.Side(cube.FaceUp)), worn(); b != air || d != 0 {
		t.Errorf("refused flint: %s there, worn %d", blocks.Name(b), d)
	}
	fp.set("ignite", false)
	// Its fire is kept from going out until it is looked at.
	fp.set("fade", true)
	light()
	eventually(t, "the flint's fire", func() bool { return isFire(at(ground.Side(cube.FaceUp))) })
	eventually(t, "the flint worn", func() bool { return worn() == 1 })

	// Fire on stone with nothing to burn goes out: refused, it burns on; then let through.
	lone := ground.Side(cube.FaceUp)
	faded := len(fp.of("fade"))
	if !tick(lone, false, 200, heardMore("fade", faded)) {
		t.Fatal("no fade heard")
	}
	if h := fp.of("fade")[faded]; h.pos != lone || h.block != air {
		t.Errorf("the fade heard as %+v", h)
	}
	if !isFire(at(lone)) {
		t.Error("refused, the fire went out")
	}
	fp.set("fade", false)
	faded = len(fp.of("fade"))
	tick(lone, false, 200, heardMore("fade", faded))
	if b := at(lone); b != air {
		t.Errorf("let through, the fire is %s", blocks.Name(b))
	}

	// Fire that lost the block under it goes out on its next tick: refused, it asks again on
	// the ticks after; then it goes out on its own.
	fp.set("fade", true)
	hung := feet.Add(cube.Pos{2, 2, 3})
	set(stone, hung.Side(cube.FaceDown))
	set(fire, hung)
	set(air, hung.Side(cube.FaceDown))
	fadesAt := func(pos cube.Pos) int {
		n := 0
		for _, h := range fp.of("fade") {
			if h.pos == pos {
				n++
			}
		}
		return n
	}
	eventually(t, "the hanging fire asking three times", func() bool { return fadesAt(hung) >= 3 })
	if !isFire(at(hung)) {
		t.Error("refused, the hanging fire went out")
	}
	fp.set("fade", false)
	eventually(t, "the hanging fire out", func() bool { return at(hung) == air })

	// Fire beside planks: the planks' burning refused, the fire kept from spreading or going
	// out; then let through.
	fp.set("ignite", true)
	fp.set("fade", true)
	fp.set("burn", true)
	firePos := feet.Add(cube.Pos{-3, 0, 0})
	wood := firePos.Side(cube.FaceWest)
	set(stone, firePos.Side(cube.FaceDown), wood.Side(cube.FaceDown))
	set(planks, wood)
	set(fire, firePos)
	spreads := func() []fireHeard {
		var out []fireHeard
		for _, h := range fp.of("ignite") {
			if h.cause == player.IgniteSpread {
				out = append(out, h)
			}
		}
		return out
	}
	if !tick(firePos, false, 4000, func() bool { return len(fp.of("burn")) > 0 && len(spreads()) > 0 }) {
		t.Fatalf("heard %d burns and %d spreads, want both", len(fp.of("burn")), len(spreads()))
	}
	if h := fp.of("burn")[0]; h.pos != wood || h.source != firePos || h.block != planks {
		t.Errorf("the burn heard as %+v", h)
	}
	if at(wood) != planks {
		t.Error("refused, the planks burnt")
	}
	for _, h := range spreads() {
		if h.source != firePos {
			t.Errorf("a spread heard as %+v", h)
		}
		if b := at(h.pos); b != air {
			t.Errorf("refused, fire spread to %v: %s", h.pos, blocks.Name(b))
		}
	}
	fp.set("burn", false)
	burnt := len(fp.of("burn"))
	tick(firePos, false, 2000, heardMore("burn", burnt))
	if b := at(wood); b == planks {
		t.Error("let through, the planks stayed")
	}

	// Lava beside planks sets fire in the air by them: refused, then let through.
	lava := feet.Add(cube.Pos{0, -1, -3})
	near := lava.Add(cube.Pos{1, 1, 0})
	set(block(blockname.Lava), lava)
	set(planks, near)
	set(air, lava.Side(cube.FaceUp), near.Side(cube.FaceUp), near.Side(cube.FaceNorth), near.Side(cube.FaceSouth), near.Side(cube.FaceEast))
	lit := func() []fireHeard {
		var out []fireHeard
		for _, h := range fp.of("ignite") {
			if h.cause == player.IgniteLava {
				out = append(out, h)
			}
		}
		return out
	}
	if !tick(lava, true, 2000, func() bool { return len(lit()) > 0 }) {
		t.Fatal("no lava fire heard")
	}
	h := lit()[0]
	if h.source != lava {
		t.Errorf("the lava's fire heard as %+v", h)
	}
	if b := at(h.pos); b != air {
		t.Errorf("refused, the lava lit %s", blocks.Name(b))
	}
	fp.set("ignite", false)
	n := len(lit())
	tick(lava, true, 2000, func() bool { return len(lit()) > n })
	if h := lit()[n]; !isFire(at(h.pos)) {
		t.Errorf("let through, the lava's fire is %s", blocks.Name(at(h.pos)))
	}

	// Lightning's fire refused: the bolt strikes, but sets none.
	fp.set("ignite", true)
	struck := feet.Add(cube.Pos{0, 0, 5})
	set(stone, struck.Side(cube.FaceDown))
	set(air, struck)
	on(func(p *player.Player) {
		p.Host().StrikeFor(p.Entity().Region(), mgl32.Vec3{float32(struck[0]) + 0.5, float32(struck[1]), float32(struck[2]) + 0.5}, player.LightningTrident)
	})
	eventually(t, "the lightning's fire heard", func() bool {
		for _, h := range fp.of("ignite") {
			if h.cause == player.IgniteLightning && h.pos == struck {
				return true
			}
		}
		return false
	})
	time.Sleep(300 * time.Millisecond)
	if b := at(struck); b != air {
		t.Errorf("refused, lightning lit %s", blocks.Name(b))
	}
}
