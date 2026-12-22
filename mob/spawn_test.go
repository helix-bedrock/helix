package mob

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
)

// The zombie family's spawn bonus: knockback resistance 0 to 0.05 always, follow range x2 to
// x2.5 only when the roll passes 1, both saved; a zombie villager gets nothing.
func TestSpawnBonus(t *testing.T) {
	ranged := 0
	for seed := range uint64(64) {
		m := &Mob{typ: entityname.Husk, rnd: NewRandom(seed), knockback: newKnockback(), followRange: newFollowRange()}
		m.AddSpawnBonus()
		kb, ok := m.knockback.Modifier(spawnBonusID)
		if !ok || !kb.Saved || kb.Amount < 0 || kb.Amount >= spawnBonusKnockback || kb.Name != spawnBonusName {
			t.Fatalf("seed %d: knockback bonus %+v", seed, kb)
		}
		if v := m.knockback.Value(); v != kb.Amount {
			t.Fatalf("seed %d: knockback %v, want %v", seed, v, kb.Amount)
		}
		if fr, ok := m.followRange.Modifier(spawnBonusID); ok {
			ranged++
			if fr.Amount <= 1 || fr.Amount >= spawnBonusRange || !fr.Saved {
				t.Fatalf("seed %d: follow range bonus %+v", seed, fr)
			}
			if v, want := m.followRange.Value(), defaultFollowRange*(1+fr.Amount); v != float32(want) {
				t.Fatalf("seed %d: follow range %v, want %v", seed, v, want)
			}
		}
	}
	if ranged == 0 || ranged == 64 {
		t.Errorf("follow range bonus on %d of 64 zombies, want about a third", ranged)
	}
	v := &Mob{typ: entityname.ZombieVillagerV2, rnd: NewRandom(1), knockback: newKnockback(), followRange: newFollowRange()}
	v.AddSpawnBonus()
	if len(v.knockback.Modifiers()) != 0 || len(v.followRange.Modifiers()) != 0 {
		t.Error("zombie villager got a spawn bonus")
	}
}
