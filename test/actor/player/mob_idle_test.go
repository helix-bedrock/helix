package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestMonsterIdlesFasterInLight checks a monster's idle time in daylight grows by three a tick and an
// animal's by one, as measured on a real server, so that monsters despawn sooner by day.
func TestMonsterIdlesFasterInLight(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	cow, piglin := w.Settled(t, entityname.Cow), w.Settled(t, entityname.ZombiePigman)
	idle := func() (c, p int32) {
		w.Run(func(*world.Region) {
			c, p = playertest.Mob(cow).Brain.NoActionTime(), playertest.Mob(piglin).Brain.NoActionTime()
		})
		return c, p
	}
	cow0, piglin0 := idle()
	w.WaitTicks(t, 20)
	cow1, piglin1 := idle()
	ticks := cow1 - cow0
	if ticks < 20 {
		t.Fatalf("a cow's idle time grew by %d in 20 ticks or more", ticks)
	}
	if got := piglin1 - piglin0; got != 3*ticks {
		t.Errorf("a monster's idle time grew by %d in daylight while a cow's grew by %d, want three times that", got, ticks)
	}
}
