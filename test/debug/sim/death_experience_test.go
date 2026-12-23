package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// TestDeathExperience has a player die with levels. Measured on BDS 1.26.70: a death is worth 7 for each level and at
// most 100, as orbs that come as long after the death as a mob's, and the player comes back with no level. It keeps
// all of it with keepinventory.
func TestDeathExperience(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	s := startSteps(ctx, t, t.TempDir())
	defer s.close(t)
	runLines(t, s.w, []string{"gamemode survival @a", "gamerule domobspawning false"})
	respawn := func() { dieAndRespawn(ctx, t, s.w, s.bot) }
	leave := func() {
		onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) {
			p.TakeDamage(1000, player.DamageSource{Cause: player.DamageFall, IgnoreHurtTime: true})
		})
		_ = s.bot.Close()
		eventually(t, "the player gone", func() bool { _, on := s.w.Host.FindName(stepsPlayer.DisplayName); return !on })
		var err error
		if s.bot, err = sim.JoinAs(ctx, s.w.Memory, stepsPlayer, stepsPlayer.Identity, 1, &s.lat, packet.IDRespawn); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name string
		// setup and after are the commands around the case.
		setup, after []string
		level        int32
		die          func()
		// want is all the experience there is afterwards, in orbs and in the player.
		want int32
	}{
		{"level 5", nil, nil, 5, respawn, 35},
		{"level 30", nil, nil, 30, respawn, 100},
		{"no level", nil, nil, 0, respawn, 0},
		{"left on the death screen", nil, nil, 5, leave, 35},
		{"keepinventory", []string{"gamerule keepinventory true"}, []string{"gamerule keepinventory false"}, 5, respawn, 55},
	} {
		runLines(t, s.w, c.setup)
		onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) { p.SetLevel(c.level, 0) })
		c.die()
		sprint(t, s.w.Dim.Scheduler(), 2*mob.DeathTicks)
		onPlayer(ctx, t, s.w, s.bot, func(p *player.Player) {
			got := p.TotalExperience()
			for _, e := range p.Entity().Region().AppendEntities(nil) {
				if o, ok := e.Owner().(*player.XPOrb); ok {
					got += o.Value()
					e.Remove()
				}
			}
			if got != c.want {
				t.Errorf("%s: %d experience after the death, want %d", c.name, got, c.want)
			}
		})
		runLines(t, s.w, c.after)
	}
}
