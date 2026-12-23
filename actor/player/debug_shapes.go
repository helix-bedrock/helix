package player

import (
	"image/color"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
)

// A debug shape set is the part of a debug view (debug_view.go) that is not about entities:
// on each refresh the view lists the shapes it wants, each under a stable key, and the set
// sends the new and changed ones, keeps the same ones and takes away the rest, under the
// manager's shared limits, nearest first. The chunk views are built on it.

// debugKey names one wanted shape across refreshes: what it is (tag, the view's own
// numbering) and where (x, y, z, in whatever unit the tag uses).
type debugKey struct {
	// tag is the kind of shape within its view.
	tag uint8
	// x, y and z place it.
	x, y, z int32
}

// debugShape is one wanted shape, in a form that compares with ==.
type debugShape struct {
	// kind is the shape type: protocol.PrimitiveShapeBox, Line or Text.
	kind uint8
	// at is the shape's location: a box's centre, a line's start, a text's centre.
	at mgl32.Vec3
	// size is a box's full size or a line's end; unused for text.
	size mgl32.Vec3
	// colour is the shape's colour.
	colour color.RGBA
	// text is a text shape's text, with § colour codes.
	text string
	// flat lays the text in the world (debug_flattext.go) with rot, its rotation in degrees;
	// unused otherwise.
	flat bool
	// rot is flat text's rotation in degrees.
	rot mgl32.Vec3
	// scale is a text's size, flat or facing the player (0 for the client's default).
	scale float32
}

// shapeData is the shape as the client takes it.
func (s *debugShape) shapeData(id uint64) protocol.PrimitiveShape {
	var data protocol.ShapeData
	switch {
	case s.kind == protocol.PrimitiveShapeBox:
		data = &protocol.BoxShape{BoxBound: s.size}
	case s.kind == protocol.PrimitiveShapeLine:
		data = &protocol.LineShape{LineEndLocation: s.size}
	case s.flat:
		data = flatData(s.text)
	default:
		data = &protocol.TextShape{Text: s.text, DepthTest: true, ShowBackface: true, ShowBackfaceText: true}
	}
	shape := hitboxShape(id, s.kind, s.at, s.colour, data)
	if s.flat {
		shape.Rotation = protocol.Option(s.rot)
	}
	if s.kind == protocol.PrimitiveShapeText && s.scale > 0 {
		shape.Scale = protocol.Option(s.scale)
	}
	return shape
}

// debugShown is one shape the client has.
type debugShown struct {
	// id is its debug shape ID.
	id uint64
	// shape is what was sent.
	shape debugShape
	// tick is the manager tick of the refresh it was last wanted in.
	tick uint64
}

// debugShapeSet is the shapes a view wants and the ones its client has.
type debugShapeSet struct {
	// base is the first debug shape ID the view uses, set by the manager; next the offset
	// of the next new shape's ID.
	base, next uint64
	// keys and want are this refresh's wanted shapes, filled by the view's gather (want
	// adds one).
	keys []debugKey
	want []debugShape
	// shown is what the client has, by key.
	shown map[debugKey]*debugShown
	// cur is the index of the shape prepare read, curShown the client's copy (nil if none).
	cur      int
	curShown *debugShown
}

// reset starts a refresh's list of wanted shapes.
func (d *debugShapeSet) reset() {
	clear(d.want)
	d.keys, d.want = d.keys[:0], d.want[:0]
}

// add wants a shape under key and appends it as a thing, at its squared distance from at
// along the ground.
func (d *debugShapeSet) add(key debugKey, s debugShape, at mgl32.Vec3, dst []debugThing) []debugThing {
	dx, dz := s.at[0]-at[0], s.at[2]-at[2]
	d.keys = append(d.keys, key)
	d.want = append(d.want, s)
	return append(dst, debugThing{i: len(d.want) - 1, dist: dx*dx + dz*dz})
}

// prepare reads the wanted shape of t: one shape, changed when the client's differs.
func (d *debugShapeSet) prepare(t *debugThing) (int, bool, bool) {
	if t.i < 0 || t.i >= len(d.want) {
		return 0, false, false
	}
	d.cur, d.curShown = t.i, d.shown[d.keys[t.i]]
	return 1, d.curShown == nil || d.curShown.shape != d.want[t.i], true
}

// keep marks the prepared shape as still wanted.
func (d *debugShapeSet) keep(tick uint64) {
	if d.curShown != nil {
		d.curShown.tick = tick
	}
}

// send sends the prepared shape.
func (d *debugShapeSet) send(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	s := d.curShown
	if s == nil {
		if d.shown == nil {
			d.shown = map[debugKey]*debugShown{}
		}
		s = &debugShown{id: d.base + d.next}
		d.next++
		d.shown[d.keys[d.cur]] = s
	}
	s.shape, s.tick = d.want[d.cur], tick
	return append(dst, s.shape.shapeData(s.id))
}

// sweep takes away the shapes not wanted in this refresh.
func (d *debugShapeSet) sweep(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for k, s := range d.shown {
		if s.tick != tick {
			dst = append(dst, debugRemove(s.id))
			delete(d.shown, k)
		}
	}
	d.curShown = nil
	d.reset()
	return dst
}

// clear takes every shape away.
func (d *debugShapeSet) clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for _, s := range d.shown {
		dst = append(dst, debugRemove(s.id))
	}
	d.shown, d.curShown = nil, nil
	d.reset()
	return dst
}

// live is how many shapes the client has.
func (d *debugShapeSet) live() int { return len(d.shown) }
