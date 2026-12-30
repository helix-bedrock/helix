package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestAnchorTakesBackFromAnyDimension checks that a charged respawn anchor brings its player back
// wherever it died, for one charge each time, and that the client is taken to the Nether before it
// is told the place. An empty anchor is given up without going to the Nether.
func TestAnchorTakesBackFromAnyDimension(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDRespawn, packet.IDChangeDimension, packet.IDText)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	over, nether, end := w.Host.Overworld(), w.Host.Nether(), w.Host.End()
	blocks := w.Server.Registry().Blocks
	at, stand := cube.Pos{0, 100, 0}, cube.Pos{2, 100, 0}
	chunk := mcdb.ChunkPos{}
	inNether := func(fn func(r *world.Region)) {
		t.Helper()
		done := make(chan struct{})
		nether.RunAt(chunk, func(r *world.Region) { fn(r); close(done) })
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("the Nether did not answer")
		}
	}
	charge := func() (n int32) {
		inNether(func(r *world.Region) {
			b, _ := r.Block(at, 0)
			n, _ = blocks.States(b)[statename.RespawnAnchorCharge].(int32)
		})
		return n
	}
	defer nether.KeepLoaded(world.Box(-32, -32, 32, 32), true).Release()
	inNether(func(r *world.Region) {
		obsidian, _ := blocks.Block(blockname.Obsidian)
		anchor, ok := blocks.StateID(blockname.RespawnAnchor, map[string]any{statename.RespawnAnchorCharge: int32(3)})
		if !ok {
			t.Error("no charged anchor")
		}
		for x := -2; x <= 4; x++ {
			for z := -2; z <= 4; z++ {
				r.SetBlock(cube.Pos{x, 99, z}, 0, obsidian)
				for y := 100; y < 104; y++ {
					r.SetBlock(cube.Pos{x, y, z}, 0, blocks.Air())
				}
			}
		}
		r.SetBlock(at, 0, anchor)
	})
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		p.SetGameMode(player.GameModeSurvival)
		p.SetSpawnPoint(player.SpawnPoint{Block: at, Stand: stand, Dimension: nether})
	})
	in := func(d *world.Dimension) func() bool {
		return func() (ok bool) {
			onPlayer(ctx, t, w, alpha, func(p *player.Player) { ok = !p.Dead() && p.Dimension() == d })
			return ok
		}
	}
	was, told := over, 0
	for i, c := range []struct {
		// from is where the player dies, at the place it dies at, and to where it comes back.
		name     string
		from, to *world.Dimension
		at       mgl32.Vec3
		// left is the anchor's charge after it, and trips the dimensions the client is told of.
		left  int32
		trips []int32
	}{
		{"the overworld", over, nether, mgl32.Vec3{0.5, 100, 0.5}, 2, []int32{1}},
		{"the End", end, nether, mgl32.Vec3{0.5, 100, 0.5}, 1, []int32{1}},
		{"the Nether", nether, nether, mgl32.Vec3{3.5, 100, 3.5}, 0, nil},
		{"the End with an empty anchor", end, over, mgl32.Vec3{0.5, 100, 0.5}, 0, []int32{0}},
	} {
		onPlayer(ctx, t, w, alpha, func(p *player.Player) {
			p.Teleport(c.from, c.at, world.Rotation{})
		})
		eventually(t, "the player in "+c.name, in(c.from))
		if c.from != was {
			// The client hears of the trip there after the server made it.
			told++
			eventually(t, "the client told of the trip to "+c.name, func() bool { return len(alpha.Received(packet.IDChangeDimension)) == told })
		}
		dieAndRespawn(ctx, t, w, alpha)
		eventually(t, "back from "+c.name, in(c.to))
		var trips []int32
		for _, pk := range alpha.Received(packet.IDChangeDimension)[told:] {
			if d, ok := pk.(*packet.ChangeDimension); ok {
				trips = append(trips, d.Dimension)
			}
		}
		if len(trips) != len(c.trips) || len(trips) > 0 && trips[0] != c.trips[0] {
			t.Errorf("%s: client taken to dimensions %v, want %v", c.name, trips, c.trips)
		}
		was, told = c.to, told+len(trips)
		if got := charge(); got != c.left {
			t.Errorf("%s: charge %d left, want %d", c.name, got, c.left)
		}
		ready := readyAt(alpha)
		if c.to == nether && world.BlockAt(ready[len(ready)-1]) != stand.Add(cube.Pos{0, 1, 0}) {
			t.Errorf("%s: ready at %v, want %v", c.name, ready[len(ready)-1], stand)
		}
		if n := len(textsOf(alpha, messagekey.TileRespawnAnchorNotValid)); (n > 0) != (i == 3) {
			t.Errorf("%s: told %d times that the anchor does not work", c.name, n)
		}
	}
	onPlayer(ctx, t, w, alpha, func(p *player.Player) {
		if sp, ok := p.SpawnPoint(); ok {
			t.Errorf("the point of an empty anchor kept: %+v", sp)
		}
	})
}
