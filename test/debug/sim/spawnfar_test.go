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

// farBedOffset is how far along X from the world's spawn the far bed stands: thousands of
// blocks, so its chunk is in no region of the player's, and unloaded when it dies.
const farBedOffset = 3000

// A bed in another region still respawns the player beside it: the respawn waits for the bed's
// chunk to load, as BDS does, instead of falling back to the world's spawn; a far bed that is
// gone is found so once loaded, forgotten, and the world's spawn used.
func TestSpawnPointFarRegion(t *testing.T) {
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
	b, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDRespawn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	var (
		dim   *world.Dimension
		start cube.Pos
	)
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		dim, start = p.Dimension(), world.BlockAt(p.Position())
		p.SetGameMode(player.GameModeSurvival)
	})
	// A bed high in the air on a stone floor, with room to stand on the floor beside it.
	foot := cube.Pos{start[0] + farBedOffset, 200, start[2]}
	head := foot.Side(cube.FaceSouth)
	stand := foot.Side(cube.FaceWest)
	chunk := world.ChunkPos(int32(foot[0]), int32(foot[2])) //nolint:gosec // test coordinates are small
	placed := make(chan struct{})
	dim.RunAt(chunk, func(r *world.Region) {
		defer close(placed)
		blocks := w.Server.Registry().Blocks
		bed, ok := blocks.Block(blockname.Bed)
		stone, ok2 := blocks.Block(blockname.Stone)
		if !ok || !ok2 {
			t.Error("no bed or stone")
			return
		}
		bed = blockuse.BedWithFacing(blocks, bed, 0)
		for x := -2; x <= 2; x++ {
			for z := -2; z <= 3; z++ {
				r.SetBlock(foot.Add(cube.Pos{x, -1, z}), 0, stone)
			}
		}
		r.SetBlock(foot, 0, bed)
		r.SetBlock(head, 0, blockuse.BedSet(blocks, bed, blockuse.BedHead, true))
	})
	select {
	case <-placed:
	case <-ctx.Done():
		t.Fatal("the bed was never placed")
	}
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		p.SetSpawnPoint(player.SpawnPoint{Block: head, Stand: stand})
		if own := p.Entity().Region().ID(); dim.RegionIDAt(chunk) == own {
			t.Errorf("the bed's chunk is in the player's region %d", own)
		}
		p.TakeDamage(1000, player.DamageSource{Cause: player.DamageFall, IgnoreHurtTime: true})
	})
	if err := b.Send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: b.RuntimeID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the respawn place", func() bool { return len(readyAt(b)) > 0 })
	if at := world.BlockAt(readyAt(b)[0]); abs(at[0]-stand[0]) > 2 || abs(at[2]-stand[2]) > 2 {
		t.Errorf("respawn place %v sent; want beside the bed at %v", at, head)
	}
	if err := b.Send(&packet.PlayerAction{ActionType: protocol.PlayerActionRespawn, EntityRuntimeID: b.RuntimeID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "alpha back beside the far bed", func() bool {
		near := false
		onPlayer(ctx, t, w, b, func(p *player.Player) {
			at := world.BlockAt(p.Position())
			near = !p.Dead() && abs(at[0]-head[0]) <= 2 && abs(at[2]-head[2]) <= 2
		})
		return near
	})
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		if s, ok := p.SpawnPoint(); !ok || s.Block != head {
			t.Errorf("respawn point %+v, %v after respawning; want the bed at %v kept", s, ok, head)
		}
		if !p.Teleport(nil, mgl32.Vec3{float32(start[0]) + 0.5, float32(start[1]), float32(start[2]) + 0.5}, world.Rotation{}) {
			t.Error("teleport back refused")
		}
	})

	// The bed broken while the player is back home: the respawn loads it, finds it gone,
	// forgets it and falls back to the world's spawn.
	eventually(t, "alpha home", func() bool {
		home := false
		onPlayer(ctx, t, w, b, func(p *player.Player) { home = abs(world.BlockAt(p.Position())[0]-start[0]) <= 2 })
		return home
	})
	dim.RunAt(chunk, func(r *world.Region) {
		air := w.Server.Registry().Blocks.Air()
		r.SetBlock(foot, 0, air)
		r.SetBlock(head, 0, air)
	})
	sent := len(readyAt(b))
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		p.TakeDamage(1000, player.DamageSource{Cause: player.DamageFall, IgnoreHurtTime: true})
	})
	if err := b.Send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: b.RuntimeID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the second respawn place", func() bool { return len(readyAt(b)) > sent })
	if at := world.BlockAt(readyAt(b)[sent]); abs(at[0]-start[0]) > farBedOffset/2 {
		t.Errorf("respawn place %v sent for a broken bed; want near the world's spawn %v", at, start)
	}
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		if s, ok := p.SpawnPoint(); ok {
			t.Errorf("respawn point %+v kept after its bed broke", s)
		}
	})
}
