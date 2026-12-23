package endfight_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/game/endfight"
	"github.com/helix-bedrock/world/cube"
)

// TestEndGatewayRing checks the first ring places and the shuffled order against BDS's
// numbers for three seeds.
func TestEndGatewayRing(t *testing.T) {
	for i, want := range []cube.Pos{{96, 75, 0}, {91, 75, 29}} {
		if got := endfight.GatewayPlace(int32(i)); got != want {
			t.Errorf("ring place %d: %v, BDS has %v", i, got, want)
		}
	}
	for seed, want := range map[int64][]int32{
		0:     {17, 8, 6, 7, 2, 11, 15, 16, 13, 14, 5, 18, 3, 10, 19, 1, 9, 4, 12, 0},
		1:     {18, 5, 19, 7, 0, 8, 6, 4, 14, 9, 3, 1, 17, 15, 16, 10, 11, 13, 12, 2},
		12345: {5, 17, 8, 4, 13, 14, 7, 1, 6, 18, 9, 15, 0, 12, 2, 3, 16, 10, 11, 19},
	} {
		if got := endfight.GatewayOrder(seed); !slices.Equal(got, want) {
			t.Errorf("seed %d: order %v, BDS has %v", seed, got, want)
		}
	}
	// All 20 places are on the circle, none twice.
	seen := map[cube.Pos]bool{}
	for i := range int32(endfight.GatewayCount) {
		p := endfight.GatewayPlace(i)
		if d := p[0]*p[0] + p[2]*p[2]; d > 96*96 || d < 94*94 || seen[p] {
			t.Errorf("ring place %d at %v", i, p)
		}
		seen[p] = true
	}
}
