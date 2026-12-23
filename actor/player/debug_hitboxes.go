package player

import (
	"image/color"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// Hitbox view (the "hitboxes" debug view, debug_view.go): the player sees the server's box of
// every entity near it, a line at its eye height and a line along where it looks, drawn
// with the client's debug shapes; an ender dragon also shows its part boxes (head, neck,
// body, tail, wings). Each entity's shapes are sent again only when they
// change, and taken away when it leaves the range or the world.

const (
	// hitboxLook is how long the look line is, in blocks.
	hitboxLook = 2
	// hitboxShapes is how many shapes each entity has: box, eye line, look line.
	hitboxShapes = 3
	// hitboxEyeShare is how high up its box an entity with no eyes of its own has them.
	hitboxEyeShare = 0.85
	// hitboxMaxParts is the most part boxes an entity has: the ender dragon's.
	hitboxMaxParts = mob.DragonParts
)

var (
	// hitboxColour, hitboxEyeColour and hitboxLookColour are the box's, the eye line's
	// and the look line's colours.
	hitboxColour     = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	hitboxEyeColour  = color.RGBA{R: 255, A: 255}
	hitboxLookColour = color.RGBA{B: 255, G: 80, A: 255}
	// hitboxPartColour is the colour of a part box (the ender dragon's head, neck, body,
	// tail and wings).
	hitboxPartColour = color.RGBA{R: 255, G: 200, A: 255}
)

// hitboxParts is an entity's part boxes.
type hitboxParts struct {
	// n is how many it has: 0 for an entity with no parts.
	n int
	// lo and hi are each part box's corners; only the first n are used.
	lo, hi [hitboxMaxParts]mgl32.Vec3
}

// hitboxView is the hitbox debug view of one player.
type hitboxView struct {
	// base is the first debug shape ID the view uses, set by the manager.
	base uint64
	// shown is what was sent for each shown entity.
	shown map[*world.Entity]*hitboxShown
	// next is the offset from base the next entity's shapes start at.
	next uint64
	// cur is the entity prepare read, curShown what it was sent (nil if nothing), and lo,
	// hi, eye and look what it shows now.
	cur               *world.Entity
	curShown          *hitboxShown
	lo, hi, eye, look mgl32.Vec3
	// parts is the prepared entity's part boxes now.
	parts hitboxParts
	// partBuf is scratch for reading the ender dragon's part boxes.
	partBuf [mob.DragonParts]behavior.Box
}

// hitboxShown is what the player was last sent for one entity.
type hitboxShown struct {
	// id is the first of its shape IDs: box, eye line, look line, then one per part box.
	id uint64
	// lo and hi are its box's corners, eye its eyes, look the unit vector it looks along.
	lo, hi, eye, look mgl32.Vec3
	// parts is its part boxes; their count fixes how many shape IDs it holds.
	parts hitboxParts
	// tick is the manager tick of the refresh it was last shown in.
	tick uint64
}

// gather is every entity in range.
func (v *hitboxView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	return m.gatherEntities(r, at, radius, dst)
}

// prepare reads the entity's box, eyes and look.
func (v *hitboxView) prepare(t *debugThing) (int, bool, bool) {
	lo, hi, eye, look, ok := hitboxOf(t.e)
	if !ok {
		return 0, false, false
	}
	v.cur, v.lo, v.hi, v.eye, v.look = t.e, lo, hi, eye, look
	v.readParts(t.e)
	s := v.shown[t.e]
	v.curShown = s
	changed := s == nil || s.lo != lo || s.hi != hi || s.eye != eye || s.look != look || s.parts != v.parts
	return hitboxShapes + v.parts.n, changed, true
}

// readParts reads e's part boxes into v.parts: the ender dragon's eight, none for any
// other entity.
func (v *hitboxView) readParts(e *world.Entity) {
	v.parts.n = 0
	o, ok := e.Owner().(*Mob)
	if !ok || !o.m.DragonPartBoxes(&v.partBuf) {
		return
	}
	for i, b := range v.partBuf {
		v.parts.lo[i], v.parts.hi[i] = mglVec(b.Min), mglVec(b.Max)
	}
	v.parts.n = len(v.partBuf)
}

// keep marks the prepared entity as still shown.
func (v *hitboxView) keep(tick uint64) {
	if v.curShown != nil {
		v.curShown.tick = tick
	}
}

// send sends the prepared entity's three shapes.
func (v *hitboxView) send(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	s := v.curShown
	if s != nil && s.parts.n != v.parts.n {
		// Its part count changed (a dragon shown before its first tick had none yet): its
		// shape IDs no longer fit, so its shapes go and it takes new IDs.
		dst = s.appendRemoves(dst)
		s = nil
	}
	if s == nil {
		if v.shown == nil {
			v.shown = map[*world.Entity]*hitboxShown{}
		}
		s = &hitboxShown{id: v.base + v.next, parts: hitboxParts{n: v.parts.n}}
		v.next += uint64(hitboxShapes + v.parts.n)
		v.shown[v.cur] = s
	}
	s.lo, s.hi, s.eye, s.look, s.tick, s.parts = v.lo, v.hi, v.eye, v.look, tick, v.parts
	return s.appendShapes(dst)
}

// sweep takes away the entities not shown in this refresh.
func (v *hitboxView) sweep(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for e, s := range v.shown {
		if s.tick != tick {
			dst = s.appendRemoves(dst)
			delete(v.shown, e)
		}
	}
	v.cur, v.curShown = nil, nil
	return dst
}

// clear takes every shape of the view away.
func (v *hitboxView) clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for _, s := range v.shown {
		dst = s.appendRemoves(dst)
	}
	v.shown, v.cur, v.curShown = nil, nil, nil
	return dst
}

// live is three shapes for each shown entity and one for each of its part boxes.
func (v *hitboxView) live() int {
	n := 0
	for _, s := range v.shown {
		n += hitboxShapes + s.parts.n
	}
	return n
}

// appendShapes adds the entity's box, its eye line and its look line.
func (s *hitboxShown) appendShapes(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	size, mid := s.hi.Sub(s.lo), s.lo.Add(s.hi).Mul(0.5)
	dst = append(dst,
		// The client draws a box centred on its location.
		hitboxShape(s.id, protocol.PrimitiveShapeBox, mid, hitboxColour, &protocol.BoxShape{BoxBound: size}),
		hitboxShape(s.id+1, protocol.PrimitiveShapeBox, mgl32.Vec3{mid[0], s.eye[1], mid[2]}, hitboxEyeColour, &protocol.BoxShape{BoxBound: mgl32.Vec3{size[0], 0, size[2]}}),
		hitboxShape(s.id+2, protocol.PrimitiveShapeLine, s.eye, hitboxLookColour, &protocol.LineShape{LineEndLocation: s.eye.Add(s.look.Mul(hitboxLook))}),
	)
	for i := range s.parts.n {
		lo, hi := s.parts.lo[i], s.parts.hi[i]
		dst = append(dst, hitboxShape(s.id+hitboxShapes+uint64(i), protocol.PrimitiveShapeBox, lo.Add(hi).Mul(0.5), hitboxPartColour, &protocol.BoxShape{BoxBound: hi.Sub(lo)}))
	}
	return dst
}

// appendRemoves adds what takes the entity's shapes away: a shape sent with no type is
// removed.
func (s *hitboxShown) appendRemoves(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for i := range uint64(hitboxShapes + s.parts.n) {
		dst = append(dst, debugRemove(s.id+i))
	}
	return dst
}

// hitboxShape is one debug shape.
func hitboxShape(id uint64, kind uint8, at mgl32.Vec3, c color.RGBA, data protocol.ShapeData) protocol.PrimitiveShape {
	return protocol.PrimitiveShape{
		NetworkID: id, Type: protocol.Option(kind), Location: protocol.Option(at),
		Colour: protocol.Option(c), ExtraShapeData: data,
	}
}

// hitboxOf is an entity's box as the server uses it, its eyes and where it looks; false for
// an entity with no box (or a dead one).
func hitboxOf(e *world.Entity) (lo, hi, eye, look mgl32.Vec3, ok bool) {
	rot := e.Rotation()
	look = world.LookVector(rot.Yaw, rot.Pitch)
	switch o := e.Owner().(type) {
	case *Player:
		if lo, hi, ok = o.BlastBox(); !ok {
			return
		}
		return lo, hi, o.EyePosition(), look, true
	case *Mob:
		if lo, hi, ok = o.BlastBox(); !ok {
			return
		}
		pitch, _, headYaw, _ := o.m.Rotation()
		return lo, hi, mglVec(o.m.Eyes()), world.LookVector(headYaw, pitch), true
	case Blastable:
		// Projectiles too: their blast box is their box.
		lo, hi, ok = o.BlastBox()
	case *FallingBlock:
		lo, hi, ok = o.BuildBox()
	case *FishingHook:
		lo, hi = hookBox(e.Position())
		ok = true
	}
	if !ok {
		return
	}
	eye = mgl32.Vec3{(lo[0] + hi[0]) / 2, lo[1] + (hi[1]-lo[1])*hitboxEyeShare, (lo[2] + hi[2]) / 2}
	return lo, hi, eye, look, true
}
