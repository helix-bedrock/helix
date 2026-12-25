package view

import (
	"image/color"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
)

// A debug shape set is the part of a debug view (view.go) that is not about entities:
// on each refresh the view lists the shapes it wants, each under a stable key, and the set
// sends the new and changed ones, keeps the same ones and takes away the rest, under the
// manager's shared limits, nearest first. The chunk views are built on it.

// White is the colour of boxes and texts with none of their own.
var White = color.RGBA{R: 255, G: 255, B: 255, A: 255}

// Primitive is one debug shape as the client takes it: of kind (protocol.PrimitiveShapeBox, Line
// or Text), at a place, in a colour, with the data of its kind.
func Primitive(id uint64, kind uint8, at mgl32.Vec3, c color.RGBA, data protocol.ShapeData) protocol.PrimitiveShape {
	return protocol.PrimitiveShape{
		NetworkID: id, Type: protocol.Option(kind), Location: protocol.Option(at),
		Colour: protocol.Option(c), ExtraShapeData: data,
	}
}

// Key names one wanted shape across refreshes: what it is (tag, the view's own
// numbering) and where (x, y, z, in whatever unit the tag uses).
type Key struct {
	// tag is the kind of shape within its view.
	Tag uint8
	// x, y and z place it.
	X, Y, Z int32
}

// Shape is one wanted shape, in a form that compares with ==.
type Shape struct {
	// kind is the shape type: protocol.PrimitiveShapeBox, Line or Text.
	Kind uint8
	// at is the shape's location: a box's centre, a line's start, a text's centre.
	At mgl32.Vec3
	// size is a box's full size or a line's end; unused for text.
	Size mgl32.Vec3
	// colour is the shape's colour.
	Colour color.RGBA
	// text is a text shape's text, with § colour codes.
	Text string
	// flat lays the text in the world (flattext.go) with rot, its rotation in degrees;
	// unused otherwise.
	Flat bool
	// rot is flat text's rotation in degrees.
	Rot mgl32.Vec3
	// scale is a text's size, flat or facing the player (0 for the client's default).
	Scale float32
}

// shapeData is the shape as the client takes it.
func (s *Shape) shapeData(id uint64) protocol.PrimitiveShape {
	var data protocol.ShapeData
	switch {
	case s.Kind == protocol.PrimitiveShapeBox:
		data = &protocol.BoxShape{BoxBound: s.Size}
	case s.Kind == protocol.PrimitiveShapeLine:
		data = &protocol.LineShape{LineEndLocation: s.Size}
	case s.Flat:
		data = flatData(s.Text)
	default:
		data = &protocol.TextShape{Text: s.Text, DepthTest: true, ShowBackface: true, ShowBackfaceText: true}
	}
	shape := Primitive(id, s.Kind, s.At, s.Colour, data)
	if s.Flat {
		shape.Rotation = protocol.Option(s.Rot)
	}
	if s.Kind == protocol.PrimitiveShapeText && s.Scale > 0 {
		shape.Scale = protocol.Option(s.Scale)
	}
	return shape
}

// shown is one shape the client has.
type shown struct {
	// id is its debug shape ID.
	id uint64
	// shape is what was sent.
	shape Shape
	// tick is the manager tick of the refresh it was last wanted in.
	tick uint64
}

// ShapeSet is the shapes a view wants and the ones its client has.
type ShapeSet struct {
	// base is the first debug shape ID the view uses, set by the manager; next the offset
	// of the next new shape's ID.
	Base, next uint64
	// keys and want are this refresh's wanted shapes, filled by the view's gather (want
	// adds one).
	keys []Key
	want []Shape
	// shown is what the client has, by key.
	shown map[Key]*shown
	// cur is the index of the shape prepare read, curShown the client's copy (nil if none).
	cur      int
	curShown *shown
}

// Reset starts a refresh's list of wanted shapes.
func (d *ShapeSet) Reset() {
	clear(d.want)
	d.keys, d.want = d.keys[:0], d.want[:0]
}

// Add wants a shape under key and appends it as a thing, at its squared distance from at
// along the ground.
func (d *ShapeSet) Add(key Key, s Shape, at mgl32.Vec3, dst []Thing) []Thing {
	dx, dz := s.At[0]-at[0], s.At[2]-at[2]
	d.keys = append(d.keys, key)
	d.want = append(d.want, s)
	return append(dst, Thing{i: len(d.want) - 1, dist: dx*dx + dz*dz})
}

// Prepare reads the wanted shape of t: one shape, changed when the client's differs.
func (d *ShapeSet) Prepare(t *Thing) (int, bool, bool) {
	if t.i < 0 || t.i >= len(d.want) {
		return 0, false, false
	}
	d.cur, d.curShown = t.i, d.shown[d.keys[t.i]]
	return 1, d.curShown == nil || d.curShown.shape != d.want[t.i], true
}

// Keep marks the prepared shape as still wanted.
func (d *ShapeSet) Keep(tick uint64) {
	if d.curShown != nil {
		d.curShown.tick = tick
	}
}

// Send sends the prepared shape.
func (d *ShapeSet) Send(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	s := d.curShown
	if s == nil {
		if d.shown == nil {
			d.shown = map[Key]*shown{}
		}
		s = &shown{id: d.Base + d.next}
		d.next++
		d.shown[d.keys[d.cur]] = s
	}
	s.shape, s.tick = d.want[d.cur], tick
	return append(dst, s.shape.shapeData(s.id))
}

// Sweep takes away the shapes not wanted in this refresh.
func (d *ShapeSet) Sweep(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for k, s := range d.shown {
		if s.tick != tick {
			dst = append(dst, Remove(s.id))
			delete(d.shown, k)
		}
	}
	d.curShown = nil
	d.Reset()
	return dst
}

// Clear takes every shape away.
func (d *ShapeSet) Clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for _, s := range d.shown {
		dst = append(dst, Remove(s.id))
	}
	d.shown, d.curShown = nil, nil
	d.Reset()
	return dst
}

// ShownText is b as a string: the one the client has under key when it reads the same, so an
// unchanged text allocates nothing.
func (d *ShapeSet) ShownText(key Key, b []byte) string {
	if s := d.shown[key]; s != nil && s.shape.Text == string(b) {
		return s.shape.Text
	}
	return string(b)
}

// Live is how many shapes the client has.
func (d *ShapeSet) Live() int { return len(d.shown) }
