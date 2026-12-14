package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
)

// TestDebugShapeSet checks a shape set sends new and changed shapes once, keeps the same
// ones and takes away the ones no longer wanted.
func TestDebugShapeSet(t *testing.T) {
	var d debugShapeSet
	refresh := func(tick uint64, shapes ...debugShape) []protocol.PrimitiveShape {
		var things []debugThing
		for i, s := range shapes {
			things = d.add(debugKey{tag: 1, x: int32(i)}, s, mgl32.Vec3{}, things) //nolint:gosec // a few
		}
		var out []protocol.PrimitiveShape
		for i := range things {
			if _, changed, ok := d.prepare(&things[i]); ok && changed {
				out = d.send(tick, out)
			} else if ok {
				d.keep(tick)
			}
		}
		return d.sweep(tick, out)
	}
	a := debugShape{kind: protocol.PrimitiveShapeLine, size: mgl32.Vec3{0, 1, 0}}
	b := debugShape{kind: protocol.PrimitiveShapeBox, size: mgl32.Vec3{1, 1, 1}}
	if got := refresh(1, a, b); len(got) != 2 || d.live() != 2 {
		t.Fatalf("first refresh sent %d, live %d; want 2, 2", len(got), d.live())
	}
	if got := refresh(2, a, b); len(got) != 0 {
		t.Fatalf("same shapes sent %d; want 0", len(got))
	}
	b.size = mgl32.Vec3{2, 2, 2}
	if got := refresh(3, a, b); len(got) != 1 || got[0].NetworkID != 1 {
		t.Fatalf("changed shape sent %v; want ID 1 only", got)
	}
	if got := refresh(4, a); len(got) != 1 || d.live() != 1 {
		t.Fatalf("dropped shape sent %d, live %d; want 1 removal, 1 live", len(got), d.live())
	}
}
