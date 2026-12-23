package mob_test

import (
	"testing"

	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
)

// TestDeathExperienceAsPlayerKill checks a catalyst's reckoning counts the death as a player
// kill whatever killed the mob, and puts the last-hit-by-player time back.
func TestDeathExperienceAsPlayerKill(t *testing.T) {
	m, in := mob.InsideMob(inside.Open(), mob.Bare{})
	*in.States = &state.Set{ExperienceReward: &state.ExperienceRewardConfig{
		OnDeath: []string{"query.last_hit_by_player ? 5 : 0"},
	}}
	if got := m.DeathExperience(); got != 0 {
		t.Fatalf("no player hit gave %d", got)
	}
	if got := m.DeathExperienceAsPlayerKill(); got != 5 {
		t.Fatalf("as player kill gave %d, want 5", got)
	}
	if *in.PlayerHitTime != 0 {
		t.Fatalf("last hit time left at %d", *in.PlayerHitTime)
	}
}
