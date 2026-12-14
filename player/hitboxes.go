package player

import (
	"image/color"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Hitbox view (a test tool, reached through -testcmds' /hitboxes): the player sees the
// server's box of every entity near it, a line at its eye height and an arrow along where
// it looks, drawn with the client's debug shapes. Each entity's shapes are sent again only
// when they change, and taken away when it leaves the range or the world.

const (
	// HitboxRange is the default range of the hitbox view, in blocks.
	HitboxRange = 32
	// hitboxLook is how long the look arrow is, in blocks.
	hitboxLook = 2
	// hitboxShapeBase is the first debug shape ID the view uses, far from any other's.
	hitboxShapeBase = 1 << 40
	// hitboxEyeShare is how high up its box an entity with no eyes of its own has them.
	hitboxEyeShare = 0.85
)

var (
	// hitboxColour, hitboxEyeColour and hitboxLookColour are the box's, the eye line's
	// and the look arrow's colours.
	hitboxColour     = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	hitboxEyeColour  = color.RGBA{R: 255, A: 255}
	hitboxLookColour = color.RGBA{B: 255, G: 80, A: 255}
)

// hitboxView is a player's hitbox view: on while radius is above 0.
type hitboxView struct {
	// radius is how far from the player, in blocks, entities are shown; 0 is off.
	radius float32
	// region is the region the shown shapes were made in; a new one clears them.
	region *world.Region
	// shown is what was sent for each shown entity.
	shown map[*world.Entity]*hitboxShown
	// next is the ID the next entity's shapes start at; tick tells which were seen this tick.
	next, tick uint64
	// near and shapes are reused each tick.
	near   []*world.Entity
	shapes []protocol.PrimitiveShape
}

// hitboxShown is what the player was last sent for one entity.
type hitboxShown struct {
	// id is the first of its three shape IDs: box, eye line, look arrow.
	id uint64
	// lo and hi are its box's corners, eye its eyes, look the unit vector it looks along.
	lo, hi, eye, look mgl32.Vec3
	// tick is the view's tick it was last seen in range.
	tick uint64
}

// ShowHitboxes turns the hitbox view on for entities within radius blocks, or off with 0.
// Runs: owner of the player's region.
func (p *Player) ShowHitboxes(radius float32) {
	v := &p.hitboxes
	v.clear(p)
	v.radius = max(radius, 0)
}

// ShowingHitboxes reports whether the hitbox view is on. Runs: owner of the player's region.
func (p *Player) ShowingHitboxes() bool { return p.hitboxes.radius > 0 }

// hitboxTick sends what changed in the hitbox view. Runs: the player's region, each tick.
func (p *Player) hitboxTick() {
	v := &p.hitboxes
	if v.radius <= 0 || p.entity == nil {
		return
	}
	r := p.entity.Region()
	if r != v.region {
		v.clear(p)
		v.region = r
	}
	if r == nil {
		return
	}
	if v.shown == nil {
		v.shown = map[*world.Entity]*hitboxShown{}
	}
	v.tick++
	at, rad := p.entity.Position(), v.radius
	shapes := v.shapes[:0]
	v.near = r.AppendEntitiesIn(v.near[:0], at[0]-rad, at[2]-rad, at[0]+rad, at[2]+rad)
	for _, e := range v.near {
		if e == p.entity || e.Position().Sub(at).Len() > rad {
			continue
		}
		lo, hi, eye, look, ok := hitboxOf(e)
		if !ok {
			continue
		}
		s := v.shown[e]
		if s == nil {
			s = &hitboxShown{id: hitboxShapeBase + v.next}
			v.next += 3
			v.shown[e] = s
		} else if s.lo == lo && s.hi == hi && s.eye == eye && s.look == look {
			s.tick = v.tick
			continue
		}
		s.lo, s.hi, s.eye, s.look, s.tick = lo, hi, eye, look, v.tick
		shapes = s.appendShapes(shapes)
	}
	for e, s := range v.shown {
		if s.tick != v.tick {
			shapes = s.appendRemoves(shapes)
			delete(v.shown, e)
		}
	}
	clear(v.near)
	if len(shapes) > 0 {
		// Sent at once: the packet is encoded before the buffer is used again.
		p.send(&packet.PrimitiveShapes{Shapes: shapes})
	}
	v.shapes = shapes[:0]
}

// clear takes every shape of the view away.
func (v *hitboxView) clear(p *Player) {
	var shapes []protocol.PrimitiveShape
	for _, s := range v.shown {
		shapes = s.appendRemoves(shapes)
	}
	v.shown, v.region = nil, nil
	if len(shapes) > 0 {
		p.send(&packet.PrimitiveShapes{Shapes: shapes})
	}
}

// appendShapes adds the entity's box, its eye line and its look arrow.
func (s *hitboxShown) appendShapes(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	size, mid := s.hi.Sub(s.lo), s.lo.Add(s.hi).Mul(0.5)
	return append(dst,
		// The client draws a box centred on its location.
		hitboxShape(s.id, protocol.PrimitiveShapeBox, mid, hitboxColour, &protocol.BoxShape{BoxBound: size}),
		hitboxShape(s.id+1, protocol.PrimitiveShapeBox, mgl32.Vec3{mid[0], s.eye[1], mid[2]}, hitboxEyeColour, &protocol.BoxShape{BoxBound: mgl32.Vec3{size[0], 0, size[2]}}),
		hitboxShape(s.id+2, protocol.PrimitiveShapeArrow, s.eye, hitboxLookColour, &protocol.ArrowShape{ArrowEndLocation: protocol.Option(s.eye.Add(s.look.Mul(hitboxLook)))}),
	)
}

// appendRemoves adds what takes the entity's shapes away: a shape sent with no type is
// removed.
func (s *hitboxShown) appendRemoves(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for i := range uint64(3) {
		dst = append(dst, protocol.PrimitiveShape{NetworkID: s.id + i, ExtraShapeData: &protocol.LastShape{}})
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
		return lo, hi, e.Position(), look, true
	case *Mob:
		if lo, hi, ok = o.BlastBox(); !ok {
			return
		}
		pitch, _, headYaw, _ := o.m.Rotation()
		return lo, hi, mglVec(o.m.Eyes()), world.LookVector(headYaw, pitch), true
	case Blastable:
		lo, hi, ok = o.BlastBox()
	case *Projectile:
		lo, hi = o.box(e)
		ok = !o.gone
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
