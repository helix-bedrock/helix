package sim_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// particles are the particle effects a bot was sent with name.
func particles(b *sim.Bot, name string) []*packet.SpawnParticleEffect {
	var out []*packet.SpawnParticleEffect
	for _, pk := range b.Received(packet.IDSpawnParticleEffect) {
		if e, ok := pk.(*packet.SpawnParticleEffect); ok && e.ParticleName == name {
			out = append(out, e)
		}
	}
	return out
}

// Particles reach the players whose clients have the chunk, or one player alone; a burst
// stays within its spread; /particle shows one where the player says and answers as BDS.
func TestParticles(t *testing.T) {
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
	join := func(name string) *sim.Bot {
		t.Helper()
		b, err := sim.NewBot(ctx, w.Memory, name, 1, &lat, packet.IDSpawnParticleEffect, packet.IDCommandOutput)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	alpha, bravo := join("alpha"), join("bravo")
	eventually(t, "both players online", func() bool { return len(w.Server.Players()) == 2 })
	at := alpha.Feet().Add(mgl32.Vec3{1, 1, 1})

	// Everyone near sees one shown in the world; nobody sees one far away.
	far := at.Add(mgl32.Vec3{4000, 0, 4000})
	if err := w.Do(ctx, sim.ChunkOf(far), func(r *world.Region) { r.SpawnParticle(particle.Heart, far) }); err != nil {
		t.Fatal(err)
	}
	if err := w.Do(ctx, sim.ChunkOf(at), func(r *world.Region) { r.SpawnParticle(particle.Heart, at) }); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*sim.Bot{alpha, bravo} {
		eventually(t, b.Name+"'s heart", func() bool { return len(particles(b, particle.Heart)) > 0 })
		got := particles(b, particle.Heart)
		if len(got) != 1 || got[0].Position != at || got[0].Dimension != 0 || got[0].EntityUniqueID != -1 {
			t.Errorf("%s was sent %+v, want one heart at %v in the overworld", b.Name, got, at)
		}
	}

	// A burst: every particle within its spread.
	spread := mgl32.Vec3{1, 0, 2}
	if err := w.Do(ctx, sim.ChunkOf(at), func(r *world.Region) { r.SpawnParticles(particle.VillagerHappy, at, 5, spread) }); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the burst", func() bool { return len(particles(bravo, particle.VillagerHappy)) == 5 })
	moved := false
	for _, e := range particles(bravo, particle.VillagerHappy) {
		d := e.Position.Sub(at)
		moved = moved || d != (mgl32.Vec3{})
		if d[0] < -spread[0] || d[0] > spread[0] || d[1] != 0 || d[2] < -spread[2] || d[2] > spread[2] {
			t.Errorf("a burst particle at %v, %v from the centre, outside %v", e.Position, d, spread)
		}
	}

	if !moved {
		t.Error("no burst particle was moved from the centre")
	}

	// One player alone.
	pl, ok := w.Host.FindName("alpha")
	if !ok {
		t.Fatal("alpha is not online")
	}
	pl.SpawnParticle(particle.Note, at)
	pl.SpawnParticles(particle.BasicFlame, at, 3, mgl32.Vec3{})
	eventually(t, "alpha's own particles", func() bool {
		return len(particles(alpha, particle.Note)) == 1 && len(particles(alpha, particle.BasicFlame)) == 3
	})
	time.Sleep(300 * time.Millisecond)
	if n := len(particles(bravo, particle.Note)) + len(particles(bravo, particle.BasicFlame)); n != 0 {
		t.Errorf("bravo saw %d of alpha's own particles", n)
	}

	// /particle, as an operator: shown above the player for everyone near, and BDS's answer.
	done := make(chan struct{})
	pl.Run(func(p *player.Player) { p.SetPermission(player.PermissionOperator); close(done) })
	<-done
	time.Sleep(500 * time.Millisecond) // a player earns a command every 4 ticks
	if err := alpha.Send(&packet.CommandRequest{CommandLine: "/particle minecraft:endrod ~ ~2 ~"}); err != nil {
		t.Fatal(err)
	}
	want := alpha.Feet().Add(mgl32.Vec3{0, 2, 0})
	for _, b := range []*sim.Bot{alpha, bravo} {
		eventually(t, b.Name+"'s /particle", func() bool { return len(particles(b, "minecraft:endrod")) == 1 })
		if got := particles(b, "minecraft:endrod")[0].Position; got.Sub(want).Len() > 1e-3 {
			t.Errorf("%s saw /particle at %v, want %v", b.Name, got, want)
		}
	}
	eventually(t, "the command's answer", func() bool {
		for _, pk := range alpha.Received(packet.IDCommandOutput) {
			if o, ok := pk.(*packet.CommandOutput); ok && o.SuccessCount == 1 && len(o.OutputMessages) == 1 &&
				o.OutputMessages[0].Message == "commands.spawnParticleEmitter.success" &&
				slices.Equal(o.OutputMessages[0].Parameters, []string{"minecraft:endrod"}) {
				return true
			}
		}
		return false
	})
}
