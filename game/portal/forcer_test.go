package portal

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestRecordKeepsPlaceAlong is a traveller's way through two portals: it comes out as far
// along the second one's width as it stood in the first, in the middle of its depth,
// whichever end the record starts at and whichever way the portals face.
func TestRecordKeepsPlaceAlong(t *testing.T) {
	t.Parallel()
	from := Record{Pos: cube.Pos{10, 64, 20}, Span: 2, XA: 1}
	for name, c := range map[string]struct {
		to   Record
		feet mgl32.Vec3
		want mgl32.Vec3
	}{
		"same way":    {Record{Pos: cube.Pos{-5, 70, 3}, Span: 2, XA: 1}, mgl32.Vec3{10.5, 64, 20.5}, mgl32.Vec3{-4.5, 70, 3.5}},
		"wider":       {Record{Pos: cube.Pos{-5, 70, 3}, Span: 4, XA: 1}, mgl32.Vec3{10.5, 64, 20.5}, mgl32.Vec3{-4, 70, 3.5}},
		"turned":      {Record{Pos: cube.Pos{-5, 70, 3}, Span: 2, ZA: 1}, mgl32.Vec3{11.75, 64, 20.5}, mgl32.Vec3{-4.5, 70, 4.75}},
		"far end":     {Record{Pos: cube.Pos{-4, 70, 3}, Span: 2, XA: -1}, mgl32.Vec3{10.5, 64, 20.5}, mgl32.Vec3{-4.5, 70, 3.5}},
		"beside it":   {Record{Pos: cube.Pos{-5, 70, 3}, Span: 2, XA: 1}, mgl32.Vec3{9.75, 64, 20.5}, mgl32.Vec3{-5.25, 70, 3.5}},
		"across only": {Record{Pos: cube.Pos{-5, 70, 3}, Span: 2, XA: 1}, mgl32.Vec3{11, 64, 21.2}, mgl32.Vec3{-4, 70, 3.5}},
	} {
		if got := c.to.at(from.along(c.feet)); got.Sub(c.want).Len() > 1e-4 {
			t.Errorf("%s: out at %v, want %v", name, got, c.want)
		}
	}
}

// TestAlongOfAnotherPortal is a traveller in a portal without a record of its own: the place
// along the nearest recorded one is only taken for a traveller that can touch it.
func TestAlongOfAnotherPortal(t *testing.T) {
	t.Parallel()
	p := &Portals{Records: &Records{}}
	p.Records.dims[mcdb.Overworld] = []Record{{Pos: cube.Pos{10, 64, 20}, Span: 2, XA: 1}}
	for x, want := range map[float32]float32{10.5: 0.25, 9.75: -0.125, 18.5: UnknownAlong, 3.5: UnknownAlong} {
		feet := mgl32.Vec3{x, 64, 20.5}
		if got := p.Along(mcdb.Overworld, cube.Pos{int(x), 64, 20}, feet); got != want {
			t.Errorf("at x %v: %v, want %v", x, got, want)
		}
	}
}
