package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/nbtkey"
)

// A plugin's menu opened for a bot: the bot is shown a named chest above its head and the
// window at it, then the air again once it closes; a double chest shows two paired chests.
func TestMenuWindows(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDUpdateBlock, packet.IDBlockActorData, packet.IDContainerOpen, packet.IDContainerClose)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	blocks := w.Server.Registry().Blocks
	var eyes mgl32.Vec3
	on(func(p *player.Player) { eyes = p.Entity().Position() })
	stand := world.BlockAt(eyes).Add(cube.Pos{0, 2, 0})
	at := func(pos cube.Pos) protocol.BlockPos {
		return protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}
	}
	// shown is the last block the bot was shown at pos, and the block entity data.
	shown := func(pos cube.Pos) (block uint32, data map[string]any) {
		for _, pk := range alpha.Received(packet.IDUpdateBlock) {
			if u := pk.(*packet.UpdateBlock); u.Position == at(pos) && u.Layer == 0 {
				block = u.NewBlockRuntimeID
			}
		}
		for _, pk := range alpha.Received(packet.IDBlockActorData) {
			if d := pk.(*packet.BlockActorData); d.Position == at(pos) {
				data = d.NBTData
			}
		}
		return block, data
	}
	chest, ok := blocks.Block(blockname.Chest)
	if !ok {
		t.Fatal("no chest")
	}
	chestHash, airHash := blocks.Hash(chest), blocks.Hash(blocks.Air())

	shop := w.Host.NewMenu(player.MenuChest, "Shop")
	on(func(p *player.Player) {
		if !p.OpenMenu(shop) {
			t.Error("the menu not opened")
		}
	})
	eventually(t, "the window opened", func() bool { return len(alpha.Received(packet.IDContainerOpen)) == 1 })
	if o := alpha.Received(packet.IDContainerOpen)[0].(*packet.ContainerOpen); o.ContainerPosition != at(stand) || o.ContainerType != byte(protocol.ContainerTypeContainer) {
		t.Errorf("opened %+v, want a chest at %v", o, stand)
	}
	if b, data := shown(stand); b != chestHash || data[nbtkey.CustomName] != "Shop" || data[nbtkey.ID] != "Chest" {
		t.Errorf("shown %d with %v at %v", b, data, stand)
	}
	on(func(p *player.Player) { p.CloseWindow() })
	eventually(t, "the air shown again", func() bool { b, _ := shown(stand); return b == airHash })
	eventually(t, "the window closed", func() bool { return len(alpha.Received(packet.IDContainerClose)) == 1 })

	bank := w.Host.NewMenu(player.MenuDoubleChest, "Bank")
	on(func(p *player.Player) {
		if !p.OpenMenu(bank) {
			t.Error("the double chest not opened")
		}
	})
	eventually(t, "the double chest's window opened", func() bool { return len(alpha.Received(packet.IDContainerOpen)) == 2 })
	other := stand.Side(cube.FaceEast)
	if b, data := shown(stand); b != chestHash || data[nbtkey.PairLead] != uint8(1) || data[nbtkey.PairX] != int32(other[0]) || data[nbtkey.PairZ] != int32(other[2]) || data[nbtkey.CustomName] != "Bank" {
		t.Errorf("shown %d with %v at %v", b, data, stand)
	}
	if b, data := shown(other); b != chestHash || data[nbtkey.PairLead] != uint8(0) || data[nbtkey.PairX] != int32(stand[0]) {
		t.Errorf("shown %d with %v at %v", b, data, other)
	}
	on(func(p *player.Player) { p.CloseWindow() })
	eventually(t, "the air shown again at both", func() bool {
		b0, _ := shown(stand)
		b1, _ := shown(other)
		return b0 == airHash && b1 == airHash
	})
}
