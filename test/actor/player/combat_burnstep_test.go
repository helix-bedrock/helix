package player_test

import (
	"sync/atomic"
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestFireStepsAfterEveryTick lights a cow from an entity that ticks after it: the cow has burned one tick when the
// tick ends, as on BDS 1.26.70, where a zombie's fire hurts a second after its hit and not a tick later.
func TestFireStepsAfterEveryTick(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	const second = 20
	var cow atomic.Pointer[player.Mob]
	lit := false
	w.Dim.AddEntity(world.EntityConfig{
		UniqueID: 901, RuntimeID: 901, Pos: w.Player.Entity().Position(), TickAnywhere: true,
		Input: func(*world.Entity) {
			if c := cow.Load(); c != nil && !lit {
				c.SetOnFire(1)
				lit = c.OnFire() == second
			}
		},
	})
	w.WaitTicks(t, 2)
	cow.Store(w.Settled(t, entityname.Cow))
	left := int32(0)
	w.Wait(t, func(*world.Region) bool {
		if lit {
			left = cow.Load().OnFire()
		}
		return lit
	})
	if left != second-1 {
		t.Errorf("the cow burns for %d ticks more, want %d", left, second-1)
	}
}
