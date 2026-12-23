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

// bucketPlugin hears buckets filled, emptied and catching mobs, refusing each kind while
// told to.
type bucketPlugin struct {
	helix.Plugin
	mu     sync.Mutex
	heard  []bucketHeard
	refuse sync.Map
}

// bucketHeard is one event heard.
type bucketHeard struct {
	kind, player, bucket string
	pos                  cube.Pos
	block                uint32
	mob                  *player.Mob
}

func (*bucketPlugin) Info() helix.Info {
	return helix.Info{Name: "Buckets", Description: "Hears buckets."}
}

// hear keeps h and reports whether its kind is refused.
func (bp *bucketPlugin) hear(h bucketHeard) bool {
	bp.mu.Lock()
	bp.heard = append(bp.heard, h)
	bp.mu.Unlock()
	_, no := bp.refuse.Load(h.kind)
	return no
}

// set refuses kind, or lets it through.
func (bp *bucketPlugin) set(kind string, refuse bool) {
	if refuse {
		bp.refuse.Store(kind, true)
	} else {
		bp.refuse.Delete(kind)
	}
}

// of is what was heard of kind.
func (bp *bucketPlugin) of(kind string) []bucketHeard {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	var out []bucketHeard
	for _, h := range bp.heard {
		if h.kind == kind {
			out = append(out, h)
		}
	}
	return out
}

func (bp *bucketPlugin) Setup(s *helix.Setup) error {
	if err := player.OnBucketFill(s.Player, func(e *player.BucketFillEvent) {
		if bp.hear(bucketHeard{kind: "fill", player: e.Player.Name(), pos: e.Pos, block: e.Block, bucket: e.Bucket}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	if err := player.OnBucketEmpty(s.Player, func(e *player.BucketEmptyEvent) {
		if bp.hear(bucketHeard{kind: "empty", player: e.Player.Name(), pos: e.Pos, bucket: e.Bucket}) {
			e.Cancel()
		}
	}, player.Normal); err != nil {
		return err
	}
	return player.OnBucketEntity(s.Player, func(e *player.BucketEntityEvent) {
		if bp.hear(bucketHeard{kind: "entity", player: e.Player.Name(), mob: e.Mob, bucket: e.Bucket}) {
			e.Cancel()
		}
	}, player.Normal)
}

// A plugin hears, refuses and lets through a player filling a bucket from a pit of water,
// emptying it back, catching a cod in a bucket and letting it out.
func TestBucketEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	bp := &bucketPlugin{}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{bp}}, 0)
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
	reg := w.Server.Registry()
	blocks, items := reg.Blocks, reg.Items
	var stood mgl32.Vec3
	on(func(p *player.Player) {
		stood = p.Position()
		p.SetGameMode(player.GameModeSurvival)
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
	hold := func(name string) {
		t.Helper()
		on(func(p *player.Player) { p.Inventory().SetItem(0, player.ItemStack{Name: name, Count: 1}) })
	}
	held := func() string {
		t.Helper()
		var n string
		on(func(p *player.Player) { n = p.Inventory().Item(0).Name })
		return n
	}
	netID := func(name string) int32 {
		t.Helper()
		it, ok := items.ByName(name)
		if !ok {
			t.Fatalf("no item %s", name)
		}
		return int32(it.ID)
	}
	// click uses the held item on the top of the block at pos.
	click := func(pos cube.Pos) {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}, BlockFace: int32(cube.FaceUp),
			Position: alpha.Pos, ClickedPosition: mgl32.Vec3{0.5, 1, 0.5},
			HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: netID(held())}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	heardMore := func(kind string, than int) func() bool {
		return func() bool { return len(bp.of(kind)) > than }
	}
	air, stone, water := blocks.Air(), block(blockname.Stone), block(blockname.Water)
	// A pit of water beside the player, walled and floored with stone so it stays.
	pit := feet.Add(cube.Pos{1, -1, 0})
	floor := pit.Side(cube.FaceDown)
	set(stone, floor, pit.Side(cube.FaceNorth), pit.Side(cube.FaceSouth), pit.Side(cube.FaceEast), pit.Side(cube.FaceWest))
	set(water, pit)

	// Filling a bucket from the pit: refused, the water and the empty bucket stay; then the
	// pit is emptied into it.
	bp.set("fill", true)
	hold(itemname.Bucket)
	click(pit)
	eventually(t, "the fill heard", heardMore("fill", 0))
	if h := bp.of("fill")[0]; h.player != "alpha" || h.pos != pit || h.block != water || h.bucket != itemname.WaterBucket {
		t.Errorf("the fill heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if b, it := at(pit), held(); b != water || it != itemname.Bucket {
		t.Errorf("refused, the pit holds %s and alpha %s", blocks.Name(b), it)
	}
	bp.set("fill", false)
	click(pit)
	eventually(t, "the bucket filled", func() bool { return held() == itemname.WaterBucket })
	if b := at(pit); b != air {
		t.Errorf("filled, the pit holds %s", blocks.Name(b))
	}

	// Emptying it back: refused, the pit stays dry and the bucket full; then it is poured.
	bp.set("empty", true)
	click(floor)
	eventually(t, "the empty heard", heardMore("empty", 0))
	if h := bp.of("empty")[0]; h.player != "alpha" || h.pos != pit || h.bucket != itemname.WaterBucket {
		t.Errorf("the empty heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if b, it := at(pit), held(); b != air || it != itemname.WaterBucket {
		t.Errorf("refused, the pit holds %s and alpha %s", blocks.Name(b), it)
	}
	bp.set("empty", false)
	click(floor)
	eventually(t, "the bucket emptied", func() bool { return held() == itemname.Bucket })
	if b := at(pit); b != water {
		t.Errorf("poured, the pit holds %s", blocks.Name(b))
	}

	// A cod caught in a water bucket: refused, it swims on; then it is caught.
	hold(itemname.WaterBucket)
	var cod *player.Mob
	on(func(p *player.Player) {
		var ok bool
		if cod, ok = p.Host().SpawnMob(p.Dimension(), "minecraft:cod", mgl32.Vec3{float32(pit[0]) + 0.5, float32(pit[1]), float32(pit[2]) + 0.5}, 0); !ok {
			t.Error("no cod")
		}
	})
	if cod == nil {
		t.FailNow()
	}
	eventually(t, "the cod in the world", func() bool {
		in := false
		on(func(*player.Player) { in = cod.Dimension() != nil })
		return in
	})
	catch := func() {
		t.Helper()
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
			TargetEntityRuntimeID: cod.Entity().RuntimeID(), ActionType: protocol.UseItemOnEntityActionInteract, Position: alpha.Pos,
			ClickedPosition: mgl32.Vec3{0, 0.2, 0},
			HeldItem:        protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: netID(held())}, Count: 1}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	bp.set("entity", true)
	slots := len(alpha.Received(packet.IDInventorySlot))
	catch()
	eventually(t, "the catch heard", heardMore("entity", 0))
	if h := bp.of("entity")[0]; h.player != "alpha" || h.mob != cod || h.bucket != itemname.CodBucket {
		t.Errorf("the catch heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	alive := false
	on(func(*player.Player) { alive = cod.Dimension() != nil })
	if it := held(); !alive || it != itemname.WaterBucket {
		t.Errorf("refused, the cod is there: %v, alpha holds %s", alive, it)
	}
	if len(alpha.Received(packet.IDInventorySlot)) == slots {
		t.Error("refused, alpha's hand was not sent again")
	}
	bp.set("entity", false)
	catch()
	eventually(t, "the cod caught", func() bool { return held() == itemname.CodBucket })

	// Letting it out again refused: the bucket keeps it.
	bp.set("empty", true)
	emptied := len(bp.of("empty"))
	click(floor)
	eventually(t, "the cod bucket's empty heard", heardMore("empty", emptied))
	if h := bp.of("empty")[emptied]; h.pos != pit || h.bucket != itemname.CodBucket {
		t.Errorf("the cod bucket's empty heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if it := held(); it != itemname.CodBucket {
		t.Errorf("refused, alpha holds %s", it)
	}

	// Water poured on a snow layer goes where the snow is, which breaks only once that is let
	// through.
	snow := block(blockname.SnowLayer)
	set(snow, pit)
	hold(itemname.WaterBucket)
	emptied = len(bp.of("empty"))
	click(pit)
	eventually(t, "the empty on snow heard", heardMore("empty", emptied))
	if h := bp.of("empty")[emptied]; h.pos != pit || h.bucket != itemname.WaterBucket {
		t.Errorf("the empty on snow heard as %+v", h)
	}
	time.Sleep(300 * time.Millisecond)
	if b, it := at(pit), held(); b != snow || it != itemname.WaterBucket {
		t.Errorf("refused, the pit holds %s and alpha %s", blocks.Name(b), it)
	}
	bp.set("empty", false)
	click(pit)
	eventually(t, "the bucket emptied on snow", func() bool { return held() == itemname.Bucket })
	if b := at(pit); b != water {
		t.Errorf("poured on snow, the pit holds %s", blocks.Name(b))
	}

	// Powder snow and a sulfur cube let out of their buckets: refused, nothing comes out and
	// the bucket stays full; then it empties.
	for _, c := range []struct{ bucket, block string }{
		{itemname.PowderSnowBucket, blockname.PowderSnow},
		{itemname.SulfurCubeBucket, blockname.Air},
	} {
		set(air, pit)
		hold(c.bucket)
		bp.set("empty", true)
		emptied = len(bp.of("empty"))
		click(floor)
		eventually(t, c.bucket+"'s empty heard", heardMore("empty", emptied))
		if h := bp.of("empty")[emptied]; h.player != "alpha" || h.pos != pit || h.bucket != c.bucket {
			t.Errorf("%s's empty heard as %+v", c.bucket, h)
		}
		time.Sleep(300 * time.Millisecond)
		if b, it := at(pit), held(); b != air || it != c.bucket {
			t.Errorf("refused, the pit holds %s and alpha %s", blocks.Name(b), it)
		}
		bp.set("empty", false)
		click(floor)
		eventually(t, c.bucket+" emptied", func() bool { return held() == itemname.Bucket })
		if b := at(pit); blocks.Name(b) != c.block {
			t.Errorf("%s emptied, the pit holds %s", c.bucket, blocks.Name(b))
		}
	}
}
