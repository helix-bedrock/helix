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

// TestOriginOfAnotherPortal is a traveller in a portal without a record of its own: the place
// along the nearest recorded one is only taken for a traveller that can touch it.
func TestOriginOfAnotherPortal(t *testing.T) {
	t.Parallel()
	p := &Portals{Records: &Records{}}
	p.Records.dims[mcdb.Overworld] = []Record{{Pos: cube.Pos{10, 64, 20}, Span: 2, XA: 1}}
	for x, want := range map[float32]Origin{10.5: {0.25, AxisX}, 9.75: {-0.125, AxisX}, 18.5: {}, 3.5: {}} {
		feet := mgl32.Vec3{x, 64, 20.5}
		if got := p.Origin(mcdb.Overworld, cube.Pos{int(x), 64, 20}, feet); got != want {
			t.Errorf("at x %v: %v, want %v", x, got, want)
		}
	}
}

// TestTurnBetweenPortals is a traveller between portals that face different ways: it turns a
// quarter to the right into the Nether and to the left out of it, and not at all between
// portals that face the same way or when the portal it left is not known.
func TestTurnBetweenPortals(t *testing.T) {
	t.Parallel()
	x, z := Record{Span: 2, XA: 1}, Record{Span: 2, ZA: -1}
	for name, c := range map[string]struct {
		from Axis
		to   Record
		dim  mcdb.Dimension
		want float32
	}{
		"x to z in the Nether":    {AxisX, z, mcdb.Nether, 90},
		"z to x in the Nether":    {AxisZ, x, mcdb.Nether, 90},
		"x to z in the overworld": {AxisX, z, mcdb.Overworld, -90},
		"z to x in the overworld": {AxisZ, x, mcdb.Overworld, -90},
		"same way":                {AxisX, x, mcdb.Nether, 0},
		"not known":               {0, z, mcdb.Nether, 0},
	} {
		if got := c.to.arrival(c.dim, cube.Pos{}, Origin{Along: 0.5, Axis: c.from}).Turn; got != c.want {
			t.Errorf("%s: turned %v, want %v", name, got, c.want)
		}
	}
}
