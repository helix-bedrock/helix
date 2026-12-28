package player_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestPigmenTurnOnTheirOwn has one zombified piglin of an angry group hit another: the hit one and
// the third turn on it, whoever they were after, and it calms down. Its death calms them.
func TestPigmenTurnOnTheirOwn(t *testing.T) {
	w := playertest.OpenFloor(t)
	var group [3]*mob.Mob
	for i := range group {
		group[i] = playertest.Mob(w.Settled(t, entityname.ZombiePigman)).Brain
	}
	hitter, hit, other := group[0], group[1], group[2]
	strike := func(on, by *mob.Mob) {
		w.Run(func(r *world.Region) {
			on.Hurt(1, by.ID(), mob.CauseEntityAttack, uint64(r.CurrentTick())) //nolint:gosec // ticks are not negative
		})
	}
	strike(hit, other)
	w.Wait(t, func(*world.Region) bool {
		return hitter.Target() == other.ID() && hit.Target() == other.ID() && hitter.Flag(behavior.FlagAngry)
	})
	strike(hit, hitter)
	w.Wait(t, func(*world.Region) bool {
		return other.Target() == hitter.ID() && hit.Target() == hitter.ID() && !hitter.Flag(behavior.FlagAngry)
	})
	w.Run(func(r *world.Region) {
		hitter.Hurt(100, behavior.NoID, mob.CauseEntityAttack, uint64(r.CurrentTick())) //nolint:gosec // ticks are not negative
	})
	w.WaitTicks(t, 5)
	w.Run(func(*world.Region) {
		if other.Flag(behavior.FlagAngry) || hit.Flag(behavior.FlagAngry) {
			t.Error("still angry at a dead one")
		}
	})
}
