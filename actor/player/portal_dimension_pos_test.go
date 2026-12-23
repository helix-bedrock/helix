package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/mcdb"
)

// TestDimensionPos is where a trip between two dimensions ends before a portal is looked for.
func TestDimensionPos(t *testing.T) {
	t.Parallel()
	feet := mgl32.Vec3{80, 60, -16}
	for _, c := range []struct {
		from, to mcdb.Dimension
		want     mgl32.Vec3
		ok       bool
	}{
		{mcdb.Overworld, mcdb.Nether, mgl32.Vec3{10, 60, -2}, true},
		{mcdb.Nether, mcdb.Overworld, mgl32.Vec3{640, 60, -128}, true},
		{mcdb.End, mcdb.Overworld, feet, true},
		{mcdb.Overworld, mcdb.End, mgl32.Vec3{100, 50, 0}, true},
		{mcdb.End, mcdb.Nether, mgl32.Vec3{}, false},
	} {
		if got, ok := dimensionPos(c.from, c.to, feet); got != c.want || ok != c.ok {
			t.Errorf("from %v to %v: %v %v, want %v %v", c.from, c.to, got, ok, c.want, c.ok)
		}
	}
}
