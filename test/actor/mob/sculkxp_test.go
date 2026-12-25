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

// TestRewardsAreRounded checks that a reward is rounded to the nearest whole number, as on BDS: a cow's
// Math.Random(1,3) gives 1, 2 and 3, and 2 as often as the others together. Each expression is rounded for itself.
func TestRewardsAreRounded(t *testing.T) {
	m, in := mob.InsideMob(inside.Open(), mob.Bare{})
	*in.States = &state.Set{ExperienceReward: &state.ExperienceRewardConfig{OnDeath: []string{"Math.Random(1,3)"}}}
	const rolls = 4000
	seen := map[int32]int{}
	for range rolls {
		seen[m.DeathExperience()]++
	}
	for xp, want := range map[int32]int{1: rolls / 4, 2: rolls / 2, 3: rolls / 4} {
		if got := seen[xp]; got < want*8/10 || got > want*12/10 {
			t.Errorf("%d experience %d times in %d, want about %d", xp, got, rolls, want)
		}
	}
	*in.States = &state.Set{ExperienceReward: &state.ExperienceRewardConfig{OnDeath: []string{"1.5", "0.4", "0.4"}}}
	if got := m.DeathExperience(); got != 2 {
		t.Errorf("1.5, 0.4 and 0.4 gave %d, want 2", got)
	}
}
