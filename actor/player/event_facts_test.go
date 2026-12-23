package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// TestFactNumbers checks the numbers BDS names things by in the facts it tells clients.
func TestFactNumbers(t *testing.T) {
	t.Parallel()
	p, _, _ := cartWorld(t, "minecraft:stone", nil)
	for name, want := range map[string]int32{
		entityname.Player: 319, entityname.Creeper: 2849, entityname.Skeleton: 1116962, entityname.Cat: 21323,
		entityname.Arrow: 12582992, entityname.ThrownTrident: 12582985, entityname.Snowball: 4194385, "helix:none": noActorType,
	} {
		if got := p.s.actorTypeOf(name); got != want {
			t.Errorf("actor type of %s is %d, want %d", name, got, want)
		}
	}
	if a, b := blockIDOfItem(1), blockIDOfItem(-340); a != 1 || b != 595 {
		t.Errorf("block IDs %d and %d, want 1 and 595", a, b)
	}
	if bellItem(entityname.XpBottle) != itemname.ExperienceBottle || bellItem(entityname.FishingHook) != "" {
		t.Error("a bell names the wrong item")
	}
}

// TestHurtBy checks whom a client is told it was hurt by: a projectile's shooter before the
// projectile, and nobody for damage no entity did.
func TestHurtBy(t *testing.T) {
	for want, src := range map[string]DamageSource{
		entityname.Player:  {Attacker: &Player{}, Projectile: entityname.Arrow},
		entityname.Shulker: {Mob: entityname.Shulker, Projectile: entityname.ShulkerBullet},
		entityname.Arrow:   {Projectile: entityname.Arrow},
		"":                 {Cause: DamageFall},
	} {
		if got := src.hurtBy(); got != want {
			t.Errorf("hurt by %q, want %q", got, want)
		}
	}
}
