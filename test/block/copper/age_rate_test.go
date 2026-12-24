package copper_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix/block/copper"
)

// bdsAges is how often copper aged on BDS 1.26.70: changes seen over the ticks all its blocks stood there, at the
// highest random tick speed, with nothing else of copper near.
var bdsAges = []struct {
	stage          int8
	changes, ticks int
}{
	{0, 361, 3106},
	{1, 361, 2293},
	{2, 361, 2471},
}

// TestFreshCopperIsSlower compares how much slower fresh copper starts to age than aged copper goes on.
func TestFreshCopperIsSlower(t *testing.T) {
	t.Parallel()
	rate := func(i int) float64 { return float64(bdsAges[i].changes) / float64(bdsAges[i].ticks) }
	fresh := copper.Info{Stage: bdsAges[0].stage}.Chance(0, 0)
	for i, a := range bdsAges[1:] {
		got, want := float64(fresh/copper.Info{Stage: a.stage}.Chance(0, 0)), rate(0)/rate(i+1)
		if math.Abs(got-want) > 0.1 {
			t.Errorf("stage %d: fresh copper ages %.2f times as often, %.2f on BDS", a.stage, got, want)
		}
	}
	if got := (copper.Info{}).Chance(0, 1); got != fresh {
		t.Errorf("fresh copper beside older copper has chance %v, %v alone", got, fresh)
	}
}
