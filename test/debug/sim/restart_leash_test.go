package sim_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// TestRestartLeash ties animals to fences over a chunk's and a region's border and starts the server again a few
// times: each lead still holds.
func TestRestartLeash(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	scene := midway{corner: cube.Pos{-10, 99, 0}, size: [3]int32{40, 6, 32}}
	fences := []cube.Pos{{-1, 100, 4}, {15, 100, 4}, {0, 100, 10}, {16, 100, 10}, {-1, 100, 18}, {15, 100, 18}, {0, 100, 24}, {16, 100, 24}}
	beside := []float32{3, 3, -3, -3, 3, 3, -3, -3}
	conf := sim.Config{Dir: t.TempDir()}
	for i := range 3 {
		w, err := sim.Start(ctx, conf, 128)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			runLines(t, w, []string{"fill -10 99 0 29 99 31 bedrock"})
			tieToFences(ctx, t, w, fences, beside)
		}
		w.Dim.Scheduler().Freeze()
		sprint(t, w.Dim.Scheduler(), 150)
		end := midwayState(ctx, t, w, scene)
		if end["minecraft:leash_knot"] != strconv.Itoa(len(fences)) || end["minecraft:item minecraft:lead*1"] != "" {
			t.Errorf("start %d: %q knots and %q leads lying about, want %d and none", i, end["minecraft:leash_knot"], end["minecraft:item minecraft:lead*1"], len(fences))
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// tieToFences puts up the fences and has a player tie a cow to each, beside blocks from it along x.
func tieToFences(ctx context.Context, t *testing.T, w *sim.World, fences []cube.Pos, beside []float32) {
	t.Helper()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	for i, at := range fences {
		stand := mgl32.Vec3{float32(at[0]) + 0.5, float32(at[1]), float32(at[2]) + 2.5}
		onPlayer(ctx, t, w, alpha, func(p *player.Player) { p.Teleport(p.Dimension(), stand, p.Entity().Rotation()) })
		alpha.MoveTo(stand)
		runLines(t, w, []string{fmt.Sprintf("setblock %d %d %d oak_fence", at[0], at[1], at[2])})
		var cow *player.Mob
		eventually(t, "the cow's place", func() bool {
			onPlayer(ctx, t, w, alpha, func(p *player.Player) {
				if p.Position().Sub(stand).Len() < 2 {
					cow, _ = w.Host.SpawnMob(p.Dimension(), entityname.Cow, mgl32.Vec3{stand[0] + beside[i], stand[1], float32(at[2]) + 0.5}, 0)
				}
			})
			return cow != nil
		})
		tied := func() (holder behavior.ID) {
			onPlayer(ctx, t, w, alpha, func(*player.Player) { holder = playertest.Mob(cow).Brain.LeashHolder() })
			return holder
		}
		var self behavior.ID
		eventually(t, "the cow in the world", func() bool {
			onPlayer(ctx, t, w, alpha, func(p *player.Player) {
				if self = behavior.ID(p.Entity().UniqueID()); cow.Entity() != nil && cow.Entity().Region() != nil {
					playertest.Mob(cow).Brain.SetLeashHolder(self)
				}
			})
			return tied() == self
		})
		if err := alpha.Send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput,
			BlockPosition: blockPos(at), BlockFace: int32(cube.FaceUp), Position: alpha.Pos,
		}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the cow tied to the fence", func() bool { h := tied(); return h != self && h != behavior.NoID })
	}
}
