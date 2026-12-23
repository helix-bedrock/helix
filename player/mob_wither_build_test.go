package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
)

// TestSkullBuildsWither is which placed skulls may complete a wither: only a wither skeleton's,
// and none in the two lowest layers of the dimension.
func TestSkullBuildsWither(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		y    int
		want bool
	}{
		{blockname.WitherSkeletonSkull, 70, true},
		{blockname.WitherSkeletonSkull, -62, true},
		{blockname.WitherSkeletonSkull, -63, false},
		{blockname.SkeletonSkull, 70, false},
	} {
		if got := skullBuildsWither(c.name, c.y, -64); got != c.want {
			t.Errorf("%s at %d: %v, want %v", c.name, c.y, got, c.want)
		}
	}
}
