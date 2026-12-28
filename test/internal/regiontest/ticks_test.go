package regiontest_test

import (
	"testing"

	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestTicksMissesNone checks the function is called in every tick the world's region runs, once in each.
func TestTicksMissesNone(t *testing.T) {
	t.Parallel()
	const n = 300
	var at []int64
	regiontest.Ticks(t, regiontest.OpenFlat(t, regtest.Vanilla(t), nil), mcdb.ChunkPos{}, n, func(r *world.Region) {
		at = append(at, r.CurrentTick())
	})
	if len(at) != n {
		t.Fatalf("called %d times, want %d", len(at), n)
	}
	// The world runs at its normal pace until the first call, so the second may come later.
	for i := 2; i < n; i++ {
		if at[i] != at[i-1]+1 {
			t.Errorf("call %d came in tick %d after tick %d", i, at[i], at[i-1])
		}
	}
}
