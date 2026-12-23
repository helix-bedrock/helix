package player

import "testing"

// TestDragonBursts checks how a dying dragon's experience is shared out: a burst every fifth
// tick from tick 155 to its end at 200, a small part each, and the last fifth, which
// together are all of it.
func TestDragonBursts(t *testing.T) {
	for _, total := range []int32{500, 12000} {
		var sum, bursts int32
		for tick := range int32(200) {
			if dragonBurstDue(tick + 1) {
				if bursts++; bursts == 1 && tick+1 != 155 {
					t.Errorf("first burst on tick %d, want 155", tick+1)
				}
				sum += dragonBurst(total)
			}
		}
		if bursts != 10 || sum+dragonLast(total) != total {
			t.Errorf("%d bursts and the last give %d, want 10 and %d", bursts, sum+dragonLast(total), total)
		}
	}
}
