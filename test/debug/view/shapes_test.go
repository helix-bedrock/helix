package view_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/debug/view"
)

// TestShapeSet checks a shape set sends new and changed shapes once, keeps the same
// ones and takes away the ones no longer wanted.
func TestShapeSet(t *testing.T) {
	var d view.ShapeSet
	refresh := func(tick uint64, shapes ...view.Shape) []protocol.PrimitiveShape {
		var things []view.Thing
		for i, s := range shapes {
			things = d.Add(view.Key{Tag: 1, X: int32(i)}, s, mgl32.Vec3{}, things) //nolint:gosec // a few
		}
		var out []protocol.PrimitiveShape
		for i := range things {
			if _, changed, ok := d.Prepare(&things[i]); ok && changed {
				out = d.Send(tick, out)
			} else if ok {
				d.Keep(tick)
			}
		}
		return d.Sweep(tick, out)
	}
	a := view.Shape{Kind: protocol.PrimitiveShapeLine, Size: mgl32.Vec3{0, 1, 0}}
	b := view.Shape{Kind: protocol.PrimitiveShapeBox, Size: mgl32.Vec3{1, 1, 1}}
	if got := refresh(1, a, b); len(got) != 2 || d.Live() != 2 {
		t.Fatalf("first refresh sent %d, live %d; want 2, 2", len(got), d.Live())
	}
	if got := refresh(2, a, b); len(got) != 0 {
		t.Fatalf("same shapes sent %d; want 0", len(got))
	}
	b.Size = mgl32.Vec3{2, 2, 2}
	if got := refresh(3, a, b); len(got) != 1 || got[0].NetworkID != 1 {
		t.Fatalf("changed shape sent %v; want ID 1 only", got)
	}
	if got := refresh(4, a); len(got) != 1 || d.Live() != 1 {
		t.Fatalf("dropped shape sent %d, live %d; want 1 removal, 1 live", len(got), d.Live())
	}
}
