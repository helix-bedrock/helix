package sim_test

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestExecute runs /execute as an operator: into the End and back, as every player at its
// own place, positioned, aligned, anchored at the eyes with ^, conditions on blocks and
// entities, and a chain of several subcommands.
func TestExecute(t *testing.T) {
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
	join := func(name string) *sim.Bot {
		t.Helper()
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, packet.IDCommandOutput)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha := join("alpha")
	join("bravo")
	eventually(t, "both players online", func() bool { return len(w.Server.Players()) == 2 })
	pa, _ := w.Host.FindName("alpha")
	pb, _ := w.Host.FindName("bravo")
	done := make(chan struct{})
	pa.Run(func(p *player.Player) { p.SetPermission(player.PermissionOperator); close(done) })
	<-done

	// run sends a command as alpha and waits for its answer: the messages' keys and the
	// success count.
	sent := 0
	run := func(line string) ([]protocol.CommandOutputMessage, uint32) {
		t.Helper()
		time.Sleep(250 * time.Millisecond) // a player earns a command every 4 ticks
		if err := alpha.Send(&packet.CommandRequest{CommandLine: line}); err != nil {
			t.Fatal(err)
		}
		sent++
		var o *packet.CommandOutput
		eventually(t, "the answer to "+line, func() bool {
			got := alpha.Received(packet.IDCommandOutput)
			if len(got) < sent {
				return false
			}
			o, _ = got[sent-1].(*packet.CommandOutput)
			return o != nil
		})
		return o.OutputMessages, o.SuccessCount
	}
	keys := func(m []protocol.CommandOutputMessage) []string {
		out := make([]string, 0, len(m))
		for _, msg := range m {
			out = append(out, msg.Message)
		}
		return out
	}
	near := func(a, b mgl32.Vec3) bool { return a.Sub(b).Len() < 1e-3 }
	dimOf := func(p *player.Player) mcdb.Dimension {
		if r := p.State().Region; r != nil {
			return r.Dimension().ID()
		}
		return -1
	}

	// /execute in the_end run tp ~ ~ ~ moves alpha to the End, same coordinates; back again.
	start := pa.State().Position
	if _, n := run("/execute in the_end run tp ~ ~ ~"); n != 1 {
		t.Errorf("into the End: %d successes", n)
	}
	eventually(t, "alpha in the End", func() bool { return dimOf(pa) == mcdb.End })
	if got := pa.State().Position; !near(got, start) {
		t.Errorf("in the End at %v, want %v", got, start)
	}
	run("/execute in overworld run tp ~ ~ ~")
	eventually(t, "alpha back in the overworld", func() bool { return dimOf(pa) == mcdb.Overworld })
	// One answer counts the players of one region: alpha's new one first merges with bravo's.
	eventually(t, "both in one region", func() bool { return pa.State().Region == pb.State().Region })

	// as @a at @s: each player moved from its own place.
	a0, b0 := pa.State().Position, pb.State().Position
	if m, n := run("/execute as @a at @s run tp ~3 ~ ~"); n != 2 {
		t.Errorf("as @a at @s: %d successes, %v", n, keys(m))
	}
	eventually(t, "both moved 3 east", func() bool {
		return near(pa.State().Position, a0.Add(mgl32.Vec3{3, 0, 0})) && near(pb.State().Position, b0.Add(mgl32.Vec3{3, 0, 0}))
	})

	// positioned with ~, then align xyz.
	a0 = pa.State().Position
	run("/execute positioned ~0.5 ~ ~-2.25 run tp ~ ~ ~")
	eventually(t, "positioned", func() bool { return near(pa.State().Position, a0.Add(mgl32.Vec3{0.5, 0, -2.25})) })
	a0 = pa.State().Position
	run("/execute align xyz run tp ~ ~ ~")
	floor := mgl32.Vec3{float32(math.Floor(float64(a0[0]))), float32(math.Floor(float64(a0[1]))), float32(math.Floor(float64(a0[2])))}
	eventually(t, "aligned", func() bool { return near(pa.State().Position, floor) })

	// anchored eyes, then ^ ^ ^: the feet go to where the eyes were.
	a0 = pa.State().Position
	run("/execute anchored eyes run tp ^ ^ ^")
	eventually(t, "anchored eyes", func() bool { return near(pa.State().Position, a0.Add(mgl32.Vec3{0, player.StandEyeHeight, 0})) })

	// if block / unless block, on the block under alpha.
	feet := pa.State().Position
	under := cube.Pos{int(math.Floor(float64(feet[0]))), int(math.Floor(float64(feet[1]))) - 1, int(math.Floor(float64(feet[2])))}
	stone, ok := w.Server.Registry().Blocks.Block("minecraft:stone")
	if !ok {
		t.Fatal("no stone")
	}
	if err := w.Do(ctx, sim.ChunkOf(feet), func(r *world.Region) { r.SetBlock(under, 0, stone) }); err != nil {
		t.Fatal(err)
	}
	if m, n := run("/execute if block ~ ~-1 ~ stone"); n != 1 || !slices.Equal(keys(m), []string{"commands.execute.trueCondition"}) {
		t.Errorf("if block stone: %d %v", n, keys(m))
	}
	if m, n := run("/execute unless block ~ ~-1 ~ stone"); n != 0 || !slices.Equal(keys(m), []string{"commands.execute.falseCondition"}) ||
		!slices.Equal(m[0].Parameters, []string{"unless", "block"}) {
		t.Errorf("unless block stone: %d %+v", n, m)
	}
	if m, n := run("/execute if block ~ ~-1 ~ dirt run tp ~ ~10 ~"); n != 0 || !slices.Equal(keys(m), []string{"commands.execute.falseCondition"}) {
		t.Errorf("if block dirt mid-chain: %d %v", n, keys(m))
	}

	// if entity, as seen from the context.
	if m, n := run("/execute if entity @a[name=bravo]"); n != 1 || !slices.Equal(keys(m), []string{"commands.execute.trueCondition"}) {
		t.Errorf("if entity bravo: %d %v", n, keys(m))
	}
	if m, n := run("/execute if entity @a[name=nobody]"); n != 0 || !slices.Equal(keys(m), []string{"commands.execute.falseCondition"}) {
		t.Errorf("if entity nobody: %d %v", n, keys(m))
	}
	if m, _ := run("/execute as @a[name=nobody] run tp ~ ~ ~"); !slices.Equal(keys(m), []string{"commands.generic.noTargetMatch"}) {
		t.Errorf("as nobody: %v", keys(m))
	}

	// A chain: as bravo, at bravo, 2 west, x aligned, turned to yaw 90 (facing west), only
	// if alpha is online, then bravo moves one block forward from there.
	b0 = pb.State().Position
	if m, n := run("/execute as @a[name=bravo] at @s positioned ~-2 ~ ~ align x rotated 90 0 if entity @a[name=alpha] run tp @s ^ ^ ^1"); n != 1 {
		t.Errorf("chain: %d %v", n, keys(m))
	}
	want := mgl32.Vec3{float32(math.Floor(float64(b0[0]-2))) - 1, b0[1], b0[2]}
	eventually(t, "bravo moved by the chain", func() bool { return near(pb.State().Position, want) })

	// Errors: a bad swizzle, and a broken command after run.
	if m, _ := run("/execute align xx run tp ~ ~ ~"); !slices.Equal(keys(m), []string{"commands.execute.align.invalidInput"}) {
		t.Errorf("align xx: %v", keys(m))
	}
	if m, _ := run("/execute run tp ~ ~ ~ nope"); len(m) != 1 || m[0].Message != "commands.generic.syntax" || !slices.Equal(m[0].Parameters, []string{" tp ~ ~ ~ ", "nope", ""}) {
		t.Errorf("bad command after run: %v", keys(m))
	}
}
