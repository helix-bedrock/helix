package mob_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/zombie"
	"github.com/helix-bedrock/helix/internal/inside"
)

// The zombie family's spawn bonus: knockback resistance 0 to 0.05 always, follow range x2 to
// x2.5 only when the roll passes 1, both saved; a zombie villager gets nothing.
func TestSpawnBonus(t *testing.T) {
	bonus := zombie.BonusID()
	ranged := 0
	for seed := range uint64(64) {
		m, in := mob.InsideMob(inside.Open(), mob.Bare{Type: entityname.Husk, ID: behavior.ID(seed)}) //nolint:gosec // small seeds
		m.AddSpawnBonus()
		kb, ok := in.Knockback.Modifier(bonus)
		if !ok || !kb.Saved || kb.Amount < 0 || kb.Amount >= zombie.BonusKnockback || kb.Name != zombie.BonusName {
			t.Fatalf("seed %d: knockback bonus %+v", seed, kb)
		}
		if v := in.Knockback.Value(); v != kb.Amount {
			t.Fatalf("seed %d: knockback %v, want %v", seed, v, kb.Amount)
		}
		if fr, ok := in.FollowRange.Modifier(bonus); ok {
			ranged++
			if fr.Amount <= 1 || fr.Amount >= zombie.BonusRange || !fr.Saved {
				t.Fatalf("seed %d: follow range bonus %+v", seed, fr)
			}
			if v, want := in.FollowRange.Value(), mob.DefaultFollowRange*(1+fr.Amount); v != float32(want) {
				t.Fatalf("seed %d: follow range %v, want %v", seed, v, want)
			}
		}
	}
	if ranged == 0 || ranged == 64 {
		t.Errorf("follow range bonus on %d of 64 zombies, want about a third", ranged)
	}
	v, in := mob.InsideMob(inside.Open(), mob.Bare{Type: entityname.ZombieVillagerV2, ID: 1})
	v.AddSpawnBonus()
	if len(in.Knockback.Modifiers()) != 0 || len(in.FollowRange.Modifiers()) != 0 {
		t.Error("zombie villager got a spawn bonus")
	}
}
