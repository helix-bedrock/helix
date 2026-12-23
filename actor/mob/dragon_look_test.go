package mob

import (
	"math"
	"testing"

	"github.com/helix-bedrock/entity/behavior"
)

// TestDragonHeadLook checks the dragon looks along its rotation in flight and up by 45
// degrees while it sits, whatever its pitch.
func TestDragonHeadLook(t *testing.T) {
	half := float32(math.Sqrt2 / 2)
	for _, c := range []struct {
		pitch float32
		sits  bool
		want  behavior.Vec3
	}{
		{want: behavior.Vec3{Z: 1}},
		{pitch: 45, want: behavior.Vec3{Y: -half, Z: half}},
		{sits: true, want: behavior.Vec3{Y: half, Z: half}},
		{pitch: 45, sits: true, want: behavior.Vec3{Y: half, Z: half}},
	} {
		m := &Mob{pitch: c.pitch}
		m.flags.Set(behavior.FlagSitting, c.sits)
		got := dragonView{m}.HeadLook(1)
		dx, dy, dz := got.X-c.want.X, got.Y-c.want.Y, got.Z-c.want.Z
		if dx*dx+dy*dy+dz*dz > 1e-12 {
			t.Errorf("pitch %v, sitting %v: looks along %v, want %v", c.pitch, c.sits, got, c.want)
		}
	}
}
