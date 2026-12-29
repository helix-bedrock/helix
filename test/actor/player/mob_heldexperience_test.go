package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestHeldBowGivesNoExperience checks that query.equipment_count counts armour alone: a skeleton with
// nothing but its bow is worth 5 experience every time.
func TestHeldBowGivesNoExperience(t *testing.T) {
	t.Parallel()
	const plain = 5
	w := playertest.OpenFloor(t)
	for range 8 {
		m := w.Settled(t, entityname.Parched)
		w.Run(func(*world.Region) {
			for slot := range mobArmourSlotCount {
				if b := playertest.Mob(m).Brain; !b.Armor(slot).Empty() {
					return // it spawned with armour, which does count
				}
			}
			if got := playertest.Mob(m).Brain.DeathExperienceAsPlayerKill(); got != plain {
				t.Errorf("a parched with its bow alone is worth %d experience, want %d", got, plain)
			}
		})
	}
}

// mobArmourSlotCount is how many armour slots a mob wears, head to feet.
const mobArmourSlotCount = 4
