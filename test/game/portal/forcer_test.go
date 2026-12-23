package portal_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestRecordKeepsPlaceAlong is a traveller's way through two portals: it comes out as far
// along the second one's width as it stood in the first, in the middle of its depth,
// whichever end the record starts at and whichever way the portals face.
func TestRecordKeepsPlaceAlong(t *testing.T) {
	t.Parallel()
	from := portal.Record{Pos: cube.Pos{10, 64, 20}, Span: 2, XA: 1}
	for name, c := range map[string]struct {
		to   portal.Record
		feet mgl32.Vec3
		want mgl32.Vec3
	}{
		"same way":    {portal.Record{Pos: cube.Pos{-5, 70, 3}, Span: 2, XA: 1}, mgl32.Vec3{10.5, 64, 20.5}, mgl32.Vec3{-4.5, 70, 3.5}},
		"wider":       {portal.Record{Pos: cube.Pos{-5, 70, 3}, Span: 4, XA: 1}, mgl32.Vec3{10.5, 64, 20.5}, mgl32.Vec3{-4, 70, 3.5}},
		"turned":      {portal.Record{Pos: cube.Pos{-5, 70, 3}, Span: 2, ZA: 1}, mgl32.Vec3{11.75, 64, 20.5}, mgl32.Vec3{-4.5, 70, 4.75}},
		"far end":     {portal.Record{Pos: cube.Pos{-4, 70, 3}, Span: 2, XA: -1}, mgl32.Vec3{10.5, 64, 20.5}, mgl32.Vec3{-4.5, 70, 3.5}},
		"beside it":   {portal.Record{Pos: cube.Pos{-5, 70, 3}, Span: 2, XA: 1}, mgl32.Vec3{9.75, 64, 20.5}, mgl32.Vec3{-5.25, 70, 3.5}},
		"across only": {portal.Record{Pos: cube.Pos{-5, 70, 3}, Span: 2, XA: 1}, mgl32.Vec3{11, 64, 21.2}, mgl32.Vec3{-4, 70, 3.5}},
	} {
		if got := c.to.At(from.Along(c.feet)); got.Sub(c.want).Len() > 1e-4 {
			t.Errorf("%s: out at %v, want %v", name, got, c.want)
		}
	}
}

// TestOriginOfAnotherPortal is a traveller in a portal without a record of its own: the place
// along the nearest recorded one is only taken for a traveller that can touch it.
func TestOriginOfAnotherPortal(t *testing.T) {
	t.Parallel()
	p := &portal.Portals{Records: &portal.Records{}}
	p.Records.Add(mcdb.Overworld, portal.Record{Pos: cube.Pos{10, 64, 20}, Span: 2, XA: 1})
	for x, want := range map[float32]portal.Origin{10.5: {Along: 0.25, Axis: portal.AxisX}, 9.75: {Along: -0.125, Axis: portal.AxisX}, 18.5: {}, 3.5: {}} {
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
	x, z := portal.Record{Span: 2, XA: 1}, portal.Record{Span: 2, ZA: -1}
	for name, c := range map[string]struct {
		from portal.Axis
		to   portal.Record
		dim  mcdb.Dimension
		want float32
	}{
		"x to z in the Nether":    {portal.AxisX, z, mcdb.Nether, 90},
		"z to x in the Nether":    {portal.AxisZ, x, mcdb.Nether, 90},
		"x to z in the overworld": {portal.AxisX, z, mcdb.Overworld, -90},
		"z to x in the overworld": {portal.AxisZ, x, mcdb.Overworld, -90},
		"same way":                {portal.AxisX, x, mcdb.Nether, 0},
		"not known":               {0, z, mcdb.Nether, 0},
	} {
		if got := c.to.Arrival(c.dim, cube.Pos{}, portal.Origin{Along: 0.5, Axis: c.from}).Turn; got != c.want {
			t.Errorf("%s: turned %v, want %v", name, got, c.want)
		}
	}
}
