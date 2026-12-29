package item_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix/game/item"
)

// TestNetIDsStayPositive checks that the IDs start at 1 and go on at 1 after the largest one, time
// after time: 0 names nothing and what is below it are the clients' own requests.
func TestNetIDsStayPositive(t *testing.T) {
	t.Parallel()
	var ids item.NetIDs
	if a, b := ids.Next(), ids.Next(); a != 1 || b != 2 {
		t.Fatalf("first IDs %d, %d", a, b)
	}
	for range 3 {
		ids.StartAfter(math.MaxInt32 - 1)
		for i, want := range []int32{math.MaxInt32, 1, 2} {
			if got := ids.Next(); got != want {
				t.Errorf("ID %d past the end is %d, want %d", i, got, want)
			}
		}
	}
	// The counter's own wrap, twice as far on.
	ids.StartAfter(-1)
	if got := ids.Next(); got != 1 {
		t.Errorf("after the counter's last number: %d", got)
	}
}
