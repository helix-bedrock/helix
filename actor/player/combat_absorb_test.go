package player

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
)

// TestWolfArmourTakesHits hits a wolf in armour: the armour takes a bite whole, magic goes past it
// without wearing it, and the hit that breaks it does not reach the wolf either.
func TestWolfArmourTakesHits(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	o := spawnSettled(t, p, d, entityname.Wolf)
	runIn(t, d, func(*world.Region) {
		o.setItem(mob.EquipBody, ItemStack{Name: itemname.WolfArmor, Count: 1})
		worn := &o.items.stacks[mob.EquipBody]
		for _, hit := range []struct {
			amount      float32
			cause       DamageCause
			lost        float32
			worn        int32
			armourStays bool
		}{
			{10, DamageEntityAttack, 0, 10, true},
			{2, DamageMagic, 2, 10, true},
			{0.5, DamageFall, 0, 11, true},
			{70, DamageEntityAttack, 0, 0, false},
			{1, DamageEntityAttack, 1, 0, false},
		} {
			before := o.m.HealthValue()
			if _, landed := o.hurtWith(hit.amount, behavior.NoID, hit.cause, true); !landed {
				t.Errorf("a hit of %v by %v did not land", hit.amount, hit.cause)
			}
			if lost := before - o.m.HealthValue(); lost != hit.lost {
				t.Errorf("a hit of %v by %v took %v health, want %v", hit.amount, hit.cause, lost, hit.lost)
			}
			if worn.Empty() == hit.armourStays || worn.Damage() != hit.worn && hit.armourStays {
				t.Errorf("after a hit of %v by %v the armour is %v", hit.amount, hit.cause, worn)
			}
		}
	})
}
