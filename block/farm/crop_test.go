package farm

import (
	"math"
	"testing"
)

// TestCropSafe checks that a plugin's out-of-range crop definition cannot make the growth
// or bone meal rolls panic.
func TestCropSafe(t *testing.T) {
	for _, c := range []Crop{
		{GrowthBase: -5, BoneMealMin: 4, BoneMealMax: 2},
		{GrowthBase: float32(math.NaN()), BoneMealMin: -3, BoneMealMax: -9},
		{GrowthBase: float32(math.Inf(1))},
	} {
		s := c.safe()
		if n := int(s.GrowthBase/nearCrop) + 1; n <= 0 {
			t.Errorf("%+v: growth odds %d", c, n)
		}
		if s.BoneMealMin < 0 || s.BoneMealMax-s.BoneMealMin+1 <= 0 {
			t.Errorf("%+v: bone meal range %d to %d", c, s.BoneMealMin, s.BoneMealMax)
		}
	}
	if DefaultCrop().safe() != DefaultCrop() {
		t.Error("the vanilla crop changed")
	}
}
