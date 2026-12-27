package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/mob/npc"
)

// TestOldSkin finds skins by the names old worlds have.
func TestOldSkin(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{"npc_1": 0, "npc_scientist_3": 12, "npc_Kiosk_5": 59} {
		if i, ok := npc.OldSkin(name); !ok || i != want {
			t.Errorf("%s is skin %d, %v; want %d", name, i, ok, want)
		}
	}
	for _, name := range []string{"", "npc_11", "npc_agriculture_2", "nope"} {
		if i, ok := npc.OldSkin(name); ok {
			t.Errorf("%q is skin %d, want none", name, i)
		}
	}
}
