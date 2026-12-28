package gameevent_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/game/gameevent"
)

// TestSteps walks a quarter block at a time: three steps a block, up and down only when it counts.
func TestSteps(t *testing.T) {
	var s gameevent.Steps
	s.Start(mgl32.Vec3{})
	n := 0
	for i := 1; i <= 16; i++ {
		if s.Moved(mgl32.Vec3{float32(i) / 4, float32(i), 0}, false) {
			n++
		}
	}
	if n < 7 || n > 12 {
		t.Errorf("%d steps in 4 blocks", n)
	}
	if !s.Moved(mgl32.Vec3{4, 20, 0}, true) {
		t.Error("4 blocks up in water make no step")
	}
}

// TestFalling checks that only the end of a way down is a landing.
func TestFalling(t *testing.T) {
	var f gameevent.Falling
	for i, c := range []struct {
		up     float32
		ground bool
		want   bool
	}{{0, true, false}, {0.3, false, false}, {-0.2, false, false}, {-0.1, true, true}, {0, true, false}, {-0.1, false, false}, {0, true, true}} {
		if got := f.Landed(c.up, c.ground); got != c.want {
			t.Errorf("tick %d: landed %v, want %v", i, got, c.want)
		}
	}
}
