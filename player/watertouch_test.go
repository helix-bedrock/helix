package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// waterRow builds a world with still water at x 4, flowing water of depth 3 at x 6 and lava
// at x 8, all at z 4 and the returned height.
func waterRow(t *testing.T) (*Player, *world.Dimension, int) {
	t.Helper()
	p, d, y := cartWorld(t, blockname.Stone, nil)
	y += 3
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, cube.Pos{4, y, 4}, blockname.Water, nil)
		setNamed(t, p, r, cube.Pos{6, y, 4}, blockname.Water, map[string]any{statename.LiquidDepth: int32(3)})
		setNamed(t, p, r, cube.Pos{8, y, 4}, blockname.Lava, nil)
	})
	return p, d, y
}

// TestUnderSurface checks eyes in water count as under it only below its surface.
func TestUnderSurface(t *testing.T) {
	t.Parallel()
	p, d, y := waterRow(t)
	for _, c := range []struct {
		x, up float32
		want  bool
	}{{4.5, 0.95, true}, {6.5, 0.6, true}, {6.5, 0.7, false}, {8.5, 0.5, false}, {5.5, 0.5, false}} {
		var got bool
		onRegion(d, func(r *world.Region) { got = p.s.underSurface(r, mgl32.Vec3{c.x, float32(y) + c.up, 4.5}) })
		if got != c.want {
			t.Errorf("x %v, %v up: %v, want %v", c.x, c.up, got, c.want)
		}
	}
}

// TestTouchesWater checks a player is in water by its box: from beside the block when the
// box reaches in, not once its feet are near the top, and not while it touches lava.
func TestTouchesWater(t *testing.T) {
	t.Parallel()
	p, d, y := waterRow(t)
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, cube.Pos{7, y, 4}, blockname.Water, nil) })
	for _, c := range []struct {
		x, up float32
		want  bool
	}{{4.5, 0, true}, {5.2, 0, true}, {5.4, 0, false}, {4.5, 0.5, true}, {4.5, 0.7, false}, {4.5, -1.5, false}, {4.5, -1, true}, {7.5, 0, true}, {7.9, 0, false}} {
		var got bool
		onRegion(d, func(r *world.Region) {
			lo, hi := p.box(mgl32.Vec3{c.x, float32(y) + c.up + posHeight, 4.5})
			got = p.s.touchesWater(r, lo, hi)
		})
		if got != c.want {
			t.Errorf("x %v, feet %v up: %v, want %v", c.x, c.up, got, c.want)
		}
	}
}
