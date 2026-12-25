package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// spawnPointCommands runs /spawnpoint, /clearspawnpoint and /setworldspawn against the
// answers a running BDS gave.
func spawnPointCommands(t *testing.T, w *sim.World) {
	t.Helper()
	runCommandCasesIn(t, w, []commandCase{
		{"tp @s 0 100 0", ""},
		{"spawnpoint", `+spawnpoint.success.single ["Probe" "0" "100" "0"]`},
		{"spawnpoint @s ~ ~1 ~", `+spawnpoint.success.single ["Probe" "0" "101" "0"]`},
		{"spawnpoint @s 5.7 -60 5.7", `+spawnpoint.success.single ["Probe" "5" "-60" "5"]`},
		{"spawnpoint @s 20 5000 20", `+spawnpoint.success.single ["Probe" "20" "5000" "20"]`},
		{"spawnpoint nobody", `-generic.noTargetMatch`},
		{"summon cow 0 100 0", ""},
		{"spawnpoint @e", `-generic.targetNotPlayer`},
		{"clearspawnpoint @e", `-generic.targetNotPlayer`},
		{"clearspawnpoint", `+clearspawnpoint.success.single ["Probe"]`},
		{"clearspawnpoint @s", `+clearspawnpoint.success.single ["Probe"]`},
		{"clearspawnpoint nobody", `-generic.noTargetMatch`},
		{"clearspawnpoint @s extra", `-generic.syntax ["npoint @s " "extra" ""]`},
		{"execute in the_end run spawnpoint @s 1 60 1", `+spawnpoint.success.single ["Probe" "1" "60" "1"]`},
		{"setworldspawn 3.6 -60.2 3.6", `+setworldspawn.success ["3" "-61" "3"]`},
		{"setworldspawn 3 5000 3", `+setworldspawn.success ["3" "319" "3"]`},
		{"setworldspawn 3 -500 3", `+setworldspawn.success ["3" "-64" "3"]`},
		{"setblock 0 90 0 stone", ""},
		{"setworldspawn", `+setworldspawn.success ["0" "91" "0"]`},
		{"execute in nether run setworldspawn 5 50 5", `-setworldspawn.wrongDimension | -execute.failed ["setworldspawn" "Probe"]`},
	})
}

// dieAndRespawn kills the bot's player and plays the client's part of the respawn.
func dieAndRespawn(ctx context.Context, t *testing.T, w *sim.World, b *sim.Bot) {
	t.Helper()
	before, searches := len(readyAt(b)), len(respawnsAt(b, packet.RespawnStateSearchingForSpawn))
	// On its way to another dimension nothing hurts it.
	eventually(t, "the player dead", func() (dead bool) {
		onPlayer(ctx, t, w, b, func(p *player.Player) {
			p.TakeDamage(1000, player.DamageSource{Cause: player.DamageFall, IgnoreHurtTime: true})
			dead = p.Dead()
		})
		return dead
	})
	// A client is ready once it was told of the search, sent on the player's next tick: before, nobody listens.
	eventually(t, "the search for a respawn place", func() bool {
		return len(respawnsAt(b, packet.RespawnStateSearchingForSpawn)) > searches
	})
	if err := b.Send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: b.RuntimeID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the respawn place", func() bool { return len(readyAt(b)) > before })
	if err := b.Send(&packet.PlayerAction{ActionType: protocol.PlayerActionRespawn, EntityRuntimeID: b.RuntimeID}); err != nil {
		t.Fatal(err)
	}
}

// A forced respawn point outlives leaving and brings the player back in any dimension: kept at
// its height in the air, and taken as it is in the Nether even inside blocks, as measured on
// BDS. In the overworld a blocked one is lifted out of the blocks.
func TestForcedSpawnPoint(t *testing.T) {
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
	set := func(b *sim.Bot, d *world.Dimension, at cube.Pos) {
		onPlayer(ctx, t, w, b, func(p *player.Player) {
			p.SetGameMode(player.GameModeSurvival)
			p.SetSpawnPoint(player.SpawnPoint{Stand: at, Dimension: d, Forced: true})
		})
	}
	back := func(b *sim.Bot, d *world.Dimension, at cube.Pos) {
		t.Helper()
		eventually(t, "the player back at its forced point", func() bool {
			ok := false
			onPlayer(ctx, t, w, b, func(p *player.Player) {
				pos := world.BlockAt(p.Position())
				ok = !p.Dead() && p.Dimension() == d && pos[0] == at[0] && pos[2] == at[2] && pos[1] <= at[1] && pos[1] > at[1]-10
			})
			return ok
		})
	}
	over, nether := w.Host.Overworld(), w.Host.Nether()
	air := cube.Pos{40, 120, 40}
	set(alpha, over, air)
	_ = alpha.Close()
	eventually(t, "alpha gone", func() bool { _, ok := w.Host.FindName("alpha"); return !ok })
	again, err := sim.JoinAs(ctx, w.Memory, alpha.Identity, alpha.SelfSigned, 1, &lat, record...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	eventually(t, "alpha back", func() bool { _, ok := w.Host.FindName("alpha"); return ok })
	eventually(t, "the respawn point sent on joining", func() bool {
		s, ok := playerSpawnSent(again)
		return ok && s.Position == blockPos(air) && s.Dimension == 0
	})
	dieAndRespawn(ctx, t, w, again)
	if got := readyAt(again); world.BlockAt(got[len(got)-1]) != air.Add(cube.Pos{0, 1, 0}) {
		t.Errorf("respawned at %v, want in the air at %v", got[len(got)-1], air)
	}
	back(again, over, air)

	onPlayer(ctx, t, w, again, func(p *player.Player) {
		stone, _ := w.Server.Registry().Blocks.Block("minecraft:stone")
		for y := range 5 {
			p.Entity().Region().SetBlock(air.Add(cube.Pos{0, y, 0}), 0, stone)
		}
	})
	dieAndRespawn(ctx, t, w, again)
	back(again, over, air.Add(cube.Pos{0, 5, 0}))

	hot := cube.Pos{40, 60, 40}
	set(again, nether, hot)
	dieAndRespawn(ctx, t, w, again)
	back(again, nether, hot)
	set(again, over, air.Add(cube.Pos{3, 0, 0}))
	dieAndRespawn(ctx, t, w, again)
	back(again, over, air.Add(cube.Pos{3, 0, 0}))
}

// TestSummonCommand runs the forms of /summon against the answers a running BDS gave.
func TestSummonCommand(t *testing.T) {
	t.Parallel()
	const stand = `+testfor.success ["Armor Stand"]`
	runCommandCases(t, []commandCase{
		{"gamerule domobspawning false", ""}, {"tp @s 0 -60 0", ""}, {"kill @e[type=!player]", ""},
		{"summon cow Bess 5 -60 5", `+summon.success`},
		{"testfor @e[type=cow,x=5,y=-60,z=5,r=2]", until + `+testfor.success ["Bess"]`},
		{"kill @e[type=cow]", ""},
		{`summon cow "Big Bess"`, `+summon.success`},
		{"testfor @e[type=cow,x=0,y=-60,z=0,r=2]", until + `+testfor.success ["Big Bess"]`},
		{"summon cow Bess 5 -60", `-generic.syntax ["Bess 5 -60" "" ""]`},
		{"summon cow @s 5 -60 0", `-generic.syntax ["ummon cow " "@s" " 5 -60 0"]`},
		{"summon player Bess 5 -60 0", `-generic.syntax ["summon " "player" " Bess 5 -6"]`},
		{"summon armor_stand 5 -60 5 90", `+summon.success`},
		{"testfor @e[type=armor_stand,ry=95,rym=85]", until + stand},
		{"kill @e[type=armor_stand]", ""},
		{"summon armor_stand 5 -60 5 facing 5 -60 10", `+summon.success`},
		{"testfor @e[type=armor_stand,ry=5,rym=-5]", until + stand},
		{"kill @e[type=armor_stand]", ""},
		{"summon armor_stand 5 -60 0 facing @s minecraft:entity_spawned Bob", `+summon.success`},
		{"testfor @e[type=armor_stand,ry=95,rym=85]", until + `+testfor.success ["Bob"]`},
		{"kill @e[type=armor_stand]", ""},
		{"summon armor_stand 5 -60 0 90 0 minecraft:entity_spawned Bob", `+summon.success`},
		{"testfor @e[type=armor_stand,ry=95,rym=85]", until + `+testfor.success ["Bob"]`},
		{"summon armor_stand 5 -60 0 facing @e[tag=no]", `-generic.noTargetMatch | +summon.success`},
		{"summon armor_stand 5 -60 0 facing @e", `-generic.tooManyTargets | +summon.success`},
		{"summon cow Bess 5000 -60 0", `-summon.failed`},
	})
}
