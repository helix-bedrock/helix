package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// TestKelpInFallingWater places kelp by a click on grass in a glass tube whose water falls
// from a source above: BDS takes falling water (depth 8 and over) as well as a source, and the
// kelp keeps a water source in its second layer, so breaking it leaves a source (the way
// players fill bubble columns).
func TestKelpInFallingWater(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	var lat sim.Latencies
	bot, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDUpdateBlock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bot.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, bot, fn) }
	blocks := w.Server.Registry().Blocks
	// set puts the named block's default state at pos and tells its neighbours.
	set := func(r *world.Region, name string, pos cube.Pos) {
		id, _ := blocks.Block(name)
		r.SetBlock(pos, 0, id)
		r.UpdateNeighbours(pos)
	}
	var pos cube.Pos
	on(func(p *player.Player) {
		r := p.Entity().Region()
		pos = world.BlockAt(p.Entity().Position()).Add(cube.Pos{3, 0, 0})
		set(r, "minecraft:grass_block", pos.Side(cube.FaceDown))
		for _, q := range []cube.Pos{pos.Side(cube.FaceNorth), pos.Side(cube.FaceSouth), pos.Side(cube.FaceEast), pos.Side(cube.FaceWest)} {
			set(r, "minecraft:glass", q)
			set(r, "minecraft:glass", q.Side(cube.FaceUp))
		}
		falling, _ := blocks.StateID("minecraft:flowing_water", map[string]any{"liquid_depth": int32(8)})
		r.SetBlock(pos, 0, falling)
		set(r, "minecraft:water", pos.Side(cube.FaceUp))
	})
	time.Sleep(500 * time.Millisecond)
	kelpItem, _ := w.Server.Registry().Items.ByName("minecraft:kelp")
	on(func(p *player.Player) {
		p.SetGameMode(player.GameModeSurvival)
		p.Inventory().SetItem(0, player.ItemStack{Name: "minecraft:kelp", Count: 5})
	})
	below := pos.Side(cube.FaceDown)
	if err := bot.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
		ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
		BlockPosition: protocol.BlockPos{int32(below[0]), int32(below[1]), int32(below[2])}, BlockFace: int32(cube.FaceUp),
		Position: bot.Pos, ClickedPosition: mgl32.Vec3{0.5, 1, 0.5},
		HeldItem: protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: int32(kelpItem.ID)}, Count: 5}},
	}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	on(func(p *player.Player) {
		r := p.Entity().Region()
		b0, _ := r.Block(pos, 0)
		b1, _ := r.Block(pos, 1)
		if blocks.Name(b0) != "minecraft:kelp" {
			t.Fatalf("got %s, want kelp", blocks.Name(b0))
		}
		if d, _ := blocks.States(b1)["liquid_depth"].(int32); blocks.Properties(b1).Material != registry.MaterialWater || d != 0 {
			t.Errorf("second layer %s %v, want a water source", blocks.Name(b1), blocks.States(b1))
		}
	})
}
