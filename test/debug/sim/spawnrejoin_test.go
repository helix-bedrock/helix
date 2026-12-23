package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// playerSpawnSent is the bot's last SetSpawnPosition of its own respawn point, false for none.
func playerSpawnSent(b *sim.Bot) (*packet.SetSpawnPosition, bool) {
	got := b.Received(packet.IDSetSpawnPosition)
	for i := len(got) - 1; i >= 0; i-- {
		if s, ok := got[i].(*packet.SetSpawnPosition); ok && s.SpawnType == packet.SpawnTypePlayer {
			return s, true
		}
	}
	return nil, false
}

// A bed's respawn point outlives leaving: the client is told it as the bed sets it and again on
// joining, and a death after the rejoin respawns the player beside the bed.
func TestSpawnPointRejoin(t *testing.T) {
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
	record := []uint32{packet.IDSetSpawnPosition, packet.IDRespawn}
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, record...)
	if err != nil {
		t.Fatal(err)
	}
	// Away from the world's spawn, so a respawn there is not mistaken for one at the bed.
	var stood cube.Pos
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		to := p.Position().Add(mgl32.Vec3{48, 0, 0})
		if !p.Teleport(p.Dimension(), to, world.Rotation{}) {
			t.Error("teleport refused")
		}
		stood = world.BlockAt(to)
	})
	alpha.MoveTo(mgl32.Vec3{float32(stood[0]) + 0.5, float32(stood[1]), float32(stood[2]) + 0.5})
	foot := stood.Add(cube.Pos{2, 0, 0})
	head := foot.Side(cube.FaceSouth)
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		blocks := w.Server.Registry().Blocks
		bed, ok := blocks.Block(blockname.Bed)
		if !ok {
			t.Fatal("no bed")
		}
		bed = blockuse.BedWithFacing(blocks, bed, 0)
		r := p.Entity().Region()
		r.SetBlock(foot, 0, bed)
		r.SetBlock(head, 0, blockuse.BedSet(blocks, bed, blockuse.BedHead, true))
		p.SetGameMode(player.GameModeSurvival)
	})
	w.Server.SetTime(18000)
	if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
		ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
		BlockPosition: blockPos(head), BlockFace: int32(cube.FaceUp), Position: alpha.Pos,
	}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the bed's respawn point", func() bool {
		set := false
		onPlayer(ctx, t, w, alpha, func(p *player.Player) { s, ok := p.SpawnPoint(); set = ok && s.Block == head })
		return set
	})
	eventually(t, "the bed's respawn point sent", func() bool {
		s, ok := playerSpawnSent(alpha)
		return ok && s.SpawnPosition == blockPos(head) && s.Dimension == 0
	})
	var stand cube.Pos
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		p.StopSleeping()
		s, _ := p.SpawnPoint()
		stand = s.Stand
	})

	_ = alpha.Close()
	eventually(t, "alpha gone", func() bool { _, ok := w.Host.FindName("alpha"); return !ok })
	again, err := sim.JoinAs(ctx, w.Memory, alpha.Identity, alpha.SelfSigned, 1, &lat, record...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	eventually(t, "alpha back", func() bool { _, ok := w.Host.FindName("alpha"); return ok })
	onPlayer(ctx, t, w, again, func(p *player.Player) {
		if s, ok := p.SpawnPoint(); !ok || s.Block != head || s.Stand != stand || s.Dimension != w.Host.Overworld() || s.Forced {
			t.Errorf("respawn point %+v, %v after rejoining; want the bed at %v", s, ok, head)
		}
	})
	eventually(t, "the respawn point sent on joining", func() bool {
		s, ok := playerSpawnSent(again)
		return ok && s.Position == blockPos(stand) && s.Dimension == 0
	})

	onPlayer(ctx, t, w, again, func(p *player.Player) {
		p.TakeDamage(1000, player.DamageSource{Cause: player.DamageFall, IgnoreHurtTime: true})
	})
	if err := again.Send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: again.RuntimeID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the respawn place", func() bool { return len(readyAt(again)) > 0 })
	if err := again.Send(&packet.PlayerAction{ActionType: protocol.PlayerActionRespawn, EntityRuntimeID: again.RuntimeID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "alpha back beside the bed", func() bool {
		near := false
		onPlayer(ctx, t, w, again, func(p *player.Player) {
			at := world.BlockAt(p.Position())
			dx, dz := at[0]-head[0], at[2]-head[2]
			near = !p.Dead() && dx >= -2 && dx <= 2 && dz >= -2 && dz <= 2
		})
		return near
	})
}

// blockPos is a block's position as packets carry it.
func blockPos(p cube.Pos) protocol.BlockPos {
	return protocol.BlockPos{int32(p[0]), int32(p[1]), int32(p[2])} //nolint:gosec // test coordinates are small
}
