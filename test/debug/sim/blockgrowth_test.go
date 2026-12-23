package sim_test

import (
	"context"
	"sync"
	"sync/atomic"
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
	"github.com/helix-bedrock/helix-data/statename"
)

// growthPlugin hears blocks growing, spreading, fading and getting wet, saplings growing and
// bone meal, and refuses each kind while told to.
type growthPlugin struct {
	helix.Plugin
	mu    sync.Mutex
	heard []growthHeard
	// refuse holds the kinds refused.
	refuse sync.Map
	// feature, when set, is the tree every sapling grows.
	feature atomic.Value
}

// growthHeard is one event heard.
type growthHeard struct {
	kind      string
	pos, from cube.Pos
	block     uint32
	player    string
	moisture  int
	feature   string
	square    bool
}

func (*growthPlugin) Info() helix.Info {
	return helix.Info{Name: "Growth", Description: "Hears blocks grow."}
}

// hear keeps h and reports whether its kind is refused.
func (gp *growthPlugin) hear(h growthHeard) bool {
	gp.mu.Lock()
	gp.heard = append(gp.heard, h)
	gp.mu.Unlock()
	_, no := gp.refuse.Load(h.kind)
	return no
}

// set refuses kind, or lets it through.
func (gp *growthPlugin) set(kind string, refuse bool) {
	if refuse {
		gp.refuse.Store(kind, true)
	} else {
		gp.refuse.Delete(kind)
	}
}

// of is what was heard of kind.
func (gp *growthPlugin) of(kind string) []growthHeard {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	var out []growthHeard
	for _, h := range gp.heard {
		if h.kind == kind {
			out = append(out, h)
		}
	}
	return out
}

func (gp *growthPlugin) Setup(s *helix.Setup) error {
	if err := player.OnBlockGrow(s.Player, func(e *player.BlockGrowEvent) {
		if gp.hear(growthHeard{kind: "grow", pos: e.Pos, from: e.From, block: e.Block}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnBlockSpread(s.Player, func(e *player.BlockSpreadEvent) {
		if gp.hear(growthHeard{kind: "spread", pos: e.Pos, from: e.From, block: e.Block}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnBlockFade(s.Player, func(e *player.BlockFadeEvent) {
		if gp.hear(growthHeard{kind: "fade", pos: e.Pos, block: e.Block}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnMoistureChange(s.Player, func(e *player.MoistureChangeEvent) {
		if gp.hear(growthHeard{kind: "moisture", pos: e.Pos, block: e.Block, moisture: e.Moisture}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnStructureGrow(s.Player, func(e *player.StructureGrowEvent) {
		if gp.hear(growthHeard{kind: "tree", pos: e.Pos, block: e.Sapling, feature: e.Feature, square: e.Square}) {
			e.Cancel()
		}
		if f, ok := gp.feature.Load().(string); ok && f != "" {
			e.Feature = f
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnBlockFertilize(s.Player, func(e *player.BlockFertilizeEvent) {
		h := growthHeard{kind: "fertilize", pos: e.Pos, block: e.Block}
		if e.Player != nil {
			h.player = e.Player.Name()
		}
		if gp.hear(h) {
			e.Cancel()
		}
	}, player.Normal)
}

// A plugin hears, refuses and lets through bone meal and the wheat it grows, a cactus growing,
// farmland getting wet and drying out to dirt, grass spreading, and a sapling growing (into
// another tree than its own).
func TestBlockGrowthEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	gp := &growthPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{gp}}, 0)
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
		// Day: plants need the light.
		p.Host().SetTime(1000)
	})
	alpha.MoveTo(stood)
	feet := world.BlockAt(stood.Add(mgl32.Vec3{0, 0.5, 0}))

	state := func(name string, props map[string]any) uint32 {
		t.Helper()
		id, ok := blocks.StateID(name, props)
		if !ok {
			t.Fatalf("no %s %v", name, props)
		}
		return id
	}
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
	// tick random-ticks pos until until holds, at most tries times; true if it held.
	tick := func(pos cube.Pos, tries int, until func() bool) bool {
		t.Helper()
		held := false
		on(func(p *player.Player) {
			r := p.Entity().Region()
			for range tries {
				b, _ := r.Block(pos, 0)
				w.Server.Farm().RandomTick(r, pos, b, 0)
				if until() {
					held = true
					return
				}
			}
		})
		return held
	}
	heardMore := func(kind string, than int) func() bool {
		return func() bool { return len(gp.of(kind)) > than }
	}
	last := func(kind string) growthHeard {
		t.Helper()
		h := gp.of(kind)
		if len(h) == 0 {
			t.Fatalf("no %s heard", kind)
		}
		return h[len(h)-1]
	}
	growth := func(b uint32) int32 {
		g, _ := blocks.States(b)[statename.Growth].(int32)
		return g
	}
	air := blocks.Air()

	// Bone meal on wheat: refused, then its growth refused (no bone meal used either time), then
	// both let through.
	meal, ok := items.ByName(itemname.BoneMeal)
	if !ok {
		t.Fatal("no bone meal")
	}
	on(func(p *player.Player) {
		p.Inventory().SetItem(0, player.ItemStack{Name: itemname.BoneMeal, Count: 5})
	})
	held := func() uint8 {
		var n uint8
		on(func(p *player.Player) { n = p.Inventory().Item(0).Count })
		return n
	}
	useOn := func(pos cube.Pos) {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}, BlockFace: int32(cube.FaceUp),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 1, 0.5},
			HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(meal.ID)}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	wheatAt := feet.Add(cube.Pos{3, 0, 0})
	wheat0 := state(blockname.Wheat, map[string]any{statename.Growth: int32(0)})
	set(state(blockname.Farmland, map[string]any{statename.MoisturizedAmount: int32(7)}), wheatAt.Side(cube.FaceDown))
	set(wheat0, wheatAt)
	gp.set("fertilize", true)
	useOn(wheatAt)
	eventually(t, "the bone meal heard", heardMore("fertilize", 0))
	if h := last("fertilize"); h.player != "alpha" || h.pos != wheatAt || h.block != wheat0 {
		t.Errorf("bone meal heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if b, n := at(wheatAt), held(); b != wheat0 || n != 5 {
		t.Errorf("refused bone meal: wheat %s %d, %d bone meal left", blocks.Name(b), growth(b), n)
	}
	gp.set("fertilize", false)
	gp.set("grow", true)
	useOn(wheatAt)
	eventually(t, "the wheat's growth heard", heardMore("grow", 0))
	if h := last("grow"); h.pos != wheatAt || h.from != wheatAt || blocks.Name(h.block) != blockname.Wheat || growth(h.block) < 2 {
		t.Errorf("the wheat's growth heard as %+v (growth %d)", h, growth(h.block))
	}
	time.Sleep(300 * time.Millisecond)
	if b, n := at(wheatAt), held(); b != wheat0 || n != 5 {
		t.Errorf("refused growth: wheat %s %d, %d bone meal left", blocks.Name(b), growth(b), n)
	}
	gp.set("grow", false)
	useOn(wheatAt)
	eventually(t, "the wheat grown", func() bool { return growth(at(wheatAt)) >= 2 })
	eventually(t, "one bone meal used", func() bool { return held() == 4 })
	if h := last("grow"); h.block != at(wheatAt) {
		t.Errorf("the wheat grew to growth %d, heard %d", growth(at(wheatAt)), growth(h.block))
	}

	// A full-grown cactus grows a block on top: refused, then let through.
	cactusAt := feet.Add(cube.Pos{-3, 0, 0})
	cactus15 := state(blockname.Cactus, map[string]any{statename.Age: int32(15)})
	cactus0 := state(blockname.Cactus, map[string]any{statename.Age: int32(0)})
	set(block(blockname.Sand), cactusAt.Side(cube.FaceDown))
	set(cactus15, cactusAt)
	set(air, cactusAt.Side(cube.FaceUp))
	gp.set("grow", true)
	heard := len(gp.of("grow"))
	if !tick(cactusAt, 1, heardMore("grow", heard)) {
		t.Fatal("the cactus's growth not heard")
	}
	if h := last("grow"); h.pos != cactusAt.Side(cube.FaceUp) || h.from != cactusAt || h.block != cactus0 {
		t.Errorf("the cactus's growth heard as %+v", h)
	}
	if at(cactusAt.Side(cube.FaceUp)) != air || at(cactusAt) != cactus15 {
		t.Error("a refused cactus grew")
	}
	gp.set("grow", false)
	tick(cactusAt, 1, func() bool { return true })
	if at(cactusAt.Side(cube.FaceUp)) != cactus0 || at(cactusAt) != cactus0 {
		t.Errorf("the cactus is %s over %s", blocks.Name(at(cactusAt.Side(cube.FaceUp))), blocks.Name(at(cactusAt)))
	}

	// Dry farmland by water gets wet: refused, then let through.
	farmland := func(m int32) uint32 { return state(blockname.Farmland, map[string]any{statename.MoisturizedAmount: m}) }
	wetAt := feet.Add(cube.Pos{0, -1, 3})
	set(farmland(0), wetAt)
	set(air, wetAt.Side(cube.FaceUp))
	set(block(blockname.Water), wetAt.Add(cube.Pos{1, 0, 0}))
	gp.set("moisture", true)
	if !tick(wetAt, 1, heardMore("moisture", 0)) {
		t.Fatal("the farmland's moisture not heard")
	}
	if h := last("moisture"); h.pos != wetAt || h.moisture != 7 || h.block != farmland(7) {
		t.Errorf("the farmland's moisture heard as %+v", h)
	}
	if at(wetAt) != farmland(0) {
		t.Error("refused, the farmland got wet")
	}
	gp.set("moisture", false)
	tick(wetAt, 1, func() bool { return true })
	if at(wetAt) != farmland(7) {
		t.Errorf("the farmland is %v", blocks.States(at(wetAt)))
	}

	// Dry farmland far from water turns to dirt: refused, then let through.
	dryAt := feet.Add(cube.Pos{0, -1, -3})
	set(farmland(0), dryAt)
	set(air, dryAt.Side(cube.FaceUp))
	gp.set("fade", true)
	if !tick(dryAt, 1, heardMore("fade", 0)) {
		t.Fatal("the farmland's fade not heard")
	}
	if h := last("fade"); h.pos != dryAt || h.block != block(blockname.Dirt) {
		t.Errorf("the farmland's fade heard as %+v", h)
	}
	if at(dryAt) != farmland(0) {
		t.Error("refused, the farmland turned to dirt")
	}
	gp.set("fade", false)
	tick(dryAt, 1, func() bool { return true })
	if at(dryAt) != block(blockname.Dirt) {
		t.Errorf("the farmland is %s", blocks.Name(at(dryAt)))
	}

	// A grass block in a ring of dirt spreads: refused, the dirt stays; then let through.
	grassAt := feet.Add(cube.Pos{3, -1, 3})
	dirt, grass := block(blockname.Dirt), block(blockname.GrassBlock)
	var ring []cube.Pos
	for dx := -1; dx <= 1; dx++ {
		for dz := -1; dz <= 1; dz++ {
			if dx != 0 || dz != 0 {
				ring = append(ring, grassAt.Add(cube.Pos{dx, 0, dz}))
			}
		}
	}
	set(dirt, ring...)
	set(grass, grassAt)
	for _, p := range append(ring, grassAt) {
		set(air, p.Side(cube.FaceUp))
	}
	gp.set("spread", true)
	if !tick(grassAt, 500, heardMore("spread", 0)) {
		t.Fatal("no spread heard")
	}
	if h := last("spread"); h.from != grassAt || h.block != grass || at(h.pos) != dirt {
		t.Errorf("the spread heard as %+v", h)
	}
	for _, p := range ring {
		if at(p) != dirt {
			t.Fatalf("refused, grass spread to %v", p)
		}
	}
	gp.set("spread", false)
	before := len(gp.of("spread"))
	if !tick(grassAt, 500, heardMore("spread", before)) {
		t.Fatal("no spread heard when let through")
	}
	if h := last("spread"); at(h.pos) != grass {
		t.Errorf("grass did not spread to %v", h.pos)
	}

	// A sapling grows: refused, it stays; then let through, made to grow a birch.
	saplingAt := feet.Add(cube.Pos{-3, 0, -3})
	sapling := state(blockname.OakSapling, map[string]any{statename.AgeBit: uint8(1)})
	set(dirt, saplingAt.Side(cube.FaceDown))
	set(sapling, saplingAt)
	gp.set("tree", true)
	if !tick(saplingAt, 500, heardMore("tree", 0)) {
		t.Fatal("no tree heard")
	}
	if h := last("tree"); h.pos != saplingAt || h.block != sapling || h.square || h.feature == "" {
		t.Errorf("the tree heard as %+v", h)
	}
	if at(saplingAt) != sapling {
		t.Error("refused, the sapling grew")
	}
	gp.set("tree", false)
	gp.feature.Store("minecraft:birch_tree_feature")
	// The world builds what grows trees in the background: until it has, saplings stay.
	eventually(t, "the sapling grown into a birch", func() bool {
		tick(saplingAt, 50, heardMore("tree", len(gp.of("tree"))))
		return blocks.Name(at(saplingAt)) == blockname.BirchLog
	})

	// A poplar sapling and a planted propagule grow into their own trees: a propagule's stands on
	// roots, so the propagule itself is gone.
	gp.feature.Store("")
	for i, c := range []struct {
		sapling uint32
		grown   func(now string) bool
	}{
		{state(blockname.PoplarSapling, map[string]any{statename.AgeBit: uint8(1)}), func(now string) bool { return now == blockname.PoplarLog }},
		{state(blockname.MangrovePropagule, map[string]any{statename.PropaguleStage: int32(0), statename.Hanging: uint8(0)}), func(now string) bool { return now != blockname.MangrovePropagule }},
	} {
		plantAt := feet.Add(cube.Pos{0, 40 + 40*i, 0})
		// Ground around it too: a mangrove's roots come down beside the propagule.
		var ground []cube.Pos
		for x := -6; x <= 6; x++ {
			for z := -6; z <= 6; z++ {
				ground = append(ground, plantAt.Add(cube.Pos{x, -1, z}))
			}
		}
		set(dirt, ground...)
		set(c.sapling, plantAt)
		eventually(t, blocks.Name(c.sapling)+" grown", func() bool {
			tick(plantAt, 50, heardMore("tree", len(gp.of("tree"))))
			return c.grown(blocks.Name(at(plantAt)))
		})
	}
}
