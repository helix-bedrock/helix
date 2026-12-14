package player

import (
	"image/color"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// Path view (the "paths" debug view, debugview.go): the player sees where each mob near it
// is going, drawn with the client's debug shapes: a line from its feet through the rest of
// its navigation path (the part already walked is gone, so the line shrinks as the mob walks
// it), a box on where the path ends, a line to where its move control heads when it has no
// path, and above its head its running goals with their parameters and the goals that
// stopped lately (pathgoals.go). Only the shapes that changed are
// sent again: a mob that walks along the same path resends its goal text, its first path
// line and its wanted line, not the whole path.

const (
	// pathMaxSegments is how many path lines one mob shows at most, from where it walks to.
	pathMaxSegments = 48
	// pathShapesPerMob is how many shape IDs each mob has: text, end box, wanted line and
	// the path lines.
	pathShapesPerMob = 3 + pathMaxSegments
	// pathLift raises the lines off the ground so the floor does not hide them.
	pathLift = 0.1
	// pathEndSize is the size of the box on the path's end, in blocks.
	pathEndSize = 0.5
	// pathTextAbove is the gap between the top of the mob's box and the goal text's bottom
	// line, in blocks.
	pathTextAbove = 0.3
	// pathTextLine is the height of one line of debug text, in blocks (measured in game: the
	// client draws a line about 0.22 high). The client centres the text on its location, so
	// the text is raised by half its height to grow upwards, clear of the mob.
	pathTextLine = 0.25
)

var (
	// pathColour is the path lines', pathEndColour the end box's, pathWantedColour the
	// line to the move control's target.
	pathColour       = color.RGBA{G: 220, B: 255, A: 255}
	pathEndColour    = color.RGBA{G: 255, A: 255}
	pathWantedColour = color.RGBA{R: 255, G: 220, A: 255}
)

// pathView is the path debug view of one player.
type pathView struct {
	// base is the first debug shape ID the view uses, set by the manager.
	base uint64
	// shown is what was sent for each shown mob.
	shown map[*world.Entity]*pathShown
	// next is the offset from base the next mob's shapes start at.
	next uint64
	// liveShapes is how many shapes of the view the client has.
	liveShapes int
	// cur is the mob prepare read, curShown what it was sent (nil if nothing), sig what it
	// shows now from nodes, its path.
	cur      *world.Entity
	curShown *pathShown
	sig      pathSig
	nodes    []behavior.Pos
	// running and text are reused to build the goal text; now is the manager tick of the
	// refresh, for the stopped goals' ages.
	running []goalRun
	text    []byte
	now     uint64
	// titles caches goal titles by component name, params parameter lines by the goal
	// component's JSON.
	titles, params map[string]string
}

// pathShown is what the player was last sent for one mob.
type pathShown struct {
	// id is the first of its pathShapesPerMob shape IDs.
	id uint64
	// sig is what the shapes were made from; the same sig sends nothing.
	sig pathSig
	// segments is how many path lines were sent, text whether the goal text was, end
	// whether the end box was, wanted whether the wanted line was.
	segments          int
	text, end, wanted bool
	// tick is the manager tick of the refresh it was last shown in.
	tick uint64
	// running is the mob's running goals at its last refresh, history the goals that
	// stopped since, newest first (at most goalHistoryMax).
	running []goalRun
	history []goalStopped
}

// pathSig is everything a mob's path shapes depend on.
type pathSig struct {
	// feet is where the mob stands, top the top of its box.
	feet mgl32.Vec3
	top  float32
	// first and last are the path's next and last nodes, at the node index of n nodes.
	first, last behavior.Pos
	at, n       int
	// wanted is the move control's target, if hasWanted.
	wanted    mgl32.Vec3
	hasWanted bool
	// goals is the goal text (pathgoals.go), "" when there is none.
	goals string
}

// samePath reports whether the two sigs have the same path, so only the line from the feet
// can differ.
func (a *pathSig) samePath(b *pathSig) bool {
	return a.first == b.first && a.last == b.last && a.at == b.at && a.n == b.n
}

// cost is how many shapes the sig has on the client.
func (a *pathSig) cost() int {
	n := min(a.n-a.at, pathMaxSegments)
	if n > 0 {
		n++ // the end box
	}
	if a.goals != "" {
		n++
	}
	if a.hasWanted {
		n++
	}
	return n
}

// gather is every entity in range; prepare keeps the mobs.
func (v *pathView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.now = m.tick
	return m.gatherEntities(r, at, radius, dst)
}

// prepare reads the mob's path, wanted place and goal text.
func (v *pathView) prepare(t *debugThing) (int, bool, bool) {
	o, ok := t.e.Owner().(*Mob)
	if !ok || o.Dead() {
		return 0, false, false
	}
	nodes, idx, hasPath := o.m.PathNodes()
	if !hasPath || idx >= len(nodes) {
		nodes, idx = nil, 0
	}
	s := v.shown[t.e]
	v.goalText(s, o)
	sig := pathSig{feet: t.e.Position(), top: o.m.Box().Max.Y, at: idx, n: len(nodes)}
	// The text is made a string only when it changed, so an unchanged mob allocates nothing.
	if s != nil && s.sig.goals == string(v.text) {
		sig.goals = s.sig.goals
	} else if len(v.text) > 0 {
		sig.goals = string(v.text)
	}
	if len(nodes) > 0 {
		sig.first, sig.last = nodes[idx], nodes[len(nodes)-1]
	}
	if w, ok := o.m.Wanted(); ok && len(nodes) == 0 {
		sig.wanted, sig.hasWanted = mglVec(w), true
	}
	v.cur, v.curShown, v.sig, v.nodes = t.e, s, sig, nodes
	return sig.cost(), s == nil || s.sig != sig, true
}

// keep marks the prepared mob as still shown.
func (v *pathView) keep(tick uint64) {
	if v.curShown != nil {
		v.curShown.tick = tick
	}
	v.nodes = nil
}

// send sends what changed of the prepared mob's shapes.
func (v *pathView) send(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	s := v.curShown
	full := s == nil || !s.sig.samePath(&v.sig)
	if s == nil {
		if v.shown == nil {
			v.shown = map[*world.Entity]*pathShown{}
		}
		s = &pathShown{id: v.base + v.next, running: slices.Clone(v.running)}
		v.next += pathShapesPerMob
		v.shown[v.cur] = s
	}
	v.liveShapes -= s.cost()
	dst = s.appendShapes(dst, v.sig, v.nodes, full)
	v.liveShapes += s.cost()
	s.tick, v.nodes = tick, nil
	return dst
}

// sweep takes away the mobs not shown in this refresh.
func (v *pathView) sweep(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for e, s := range v.shown {
		if s.tick != tick {
			v.liveShapes -= s.cost()
			dst = s.appendRemoves(dst)
			delete(v.shown, e)
		}
	}
	v.cur, v.curShown, v.nodes = nil, nil, nil
	return dst
}

// clear takes every shape of the view away.
func (v *pathView) clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for _, s := range v.shown {
		dst = s.appendRemoves(dst)
	}
	v.shown, v.cur, v.curShown, v.nodes, v.liveShapes = nil, nil, nil, nil, 0
	return dst
}

// live is how many shapes the client has of the view.
func (v *pathView) live() int { return v.liveShapes }

// cost is how many shapes the client has of the mob.
func (s *pathShown) cost() int {
	n := s.segments
	for _, b := range [...]bool{s.text, s.end, s.wanted} {
		if b {
			n++
		}
	}
	return n
}

// pathNode is where a line through a path node goes: the middle of its block, just above
// its floor.
func pathNode(n behavior.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(n.X) + 0.5, float32(n.Y) + pathLift, float32(n.Z) + 0.5}
}

// appendShapes adds the mob's shapes for sig and nodes (the path from the node at sig.at),
// and removes the ones it no longer has. With full false the path is the one sent, so only
// the shapes that hang on the mob's feet, top, goals or wanted place are sent.
func (s *pathShown) appendShapes(dst []protocol.PrimitiveShape, sig pathSig, nodes []behavior.Pos, full bool) []protocol.PrimitiveShape {
	old := s.sig
	s.sig = sig
	moved := full || old.feet != sig.feet
	feet := sig.feet.Add(mgl32.Vec3{0, pathLift, 0})
	// The goal text above the mob; none clears it.
	switch {
	case sig.goals != "" && (moved || old.top != sig.top || old.goals != sig.goals || !s.text):
		dst = append(dst, hitboxShape(s.id, protocol.PrimitiveShapeText, mgl32.Vec3{feet[0], sig.top + pathTextAbove + float32(strings.Count(sig.goals, "\n")+1)*pathTextLine/2, feet[2]}, hitboxColour,
			&protocol.TextShape{Text: sig.goals, DepthTest: true, ShowBackface: true, ShowBackfaceText: true}))
	case sig.goals == "" && s.text:
		dst = append(dst, debugRemove(s.id))
	}
	s.text = sig.goals != ""
	segments := 0
	if len(nodes) > 0 {
		from := feet
		for i := sig.at; i < len(nodes) && segments < pathMaxSegments; i++ {
			to := pathNode(nodes[i])
			if full || segments == 0 && moved {
				dst = append(dst, hitboxShape(s.id+3+uint64(segments), protocol.PrimitiveShapeLine, from, pathColour, &protocol.LineShape{LineEndLocation: to})) //nolint:gosec // below pathMaxSegments
			}
			from = to
			segments++
		}
		if full {
			end := pathNode(sig.last)
			dst = append(dst, hitboxShape(s.id+1, protocol.PrimitiveShapeBox, end, pathEndColour,
				&protocol.BoxShape{BoxBound: mgl32.Vec3{pathEndSize, pathEndSize, pathEndSize}}))
		}
	} else if s.end {
		dst = append(dst, debugRemove(s.id+1))
	}
	s.end = len(nodes) > 0
	if sig.hasWanted && (moved || !s.wanted || old.wanted != sig.wanted) {
		dst = append(dst, hitboxShape(s.id+2, protocol.PrimitiveShapeLine, feet, pathWantedColour,
			&protocol.LineShape{LineEndLocation: sig.wanted.Add(mgl32.Vec3{0, pathLift, 0})}))
	} else if !sig.hasWanted && s.wanted {
		dst = append(dst, debugRemove(s.id+2))
	}
	s.wanted = sig.hasWanted
	for i := segments; i < s.segments; i++ {
		dst = append(dst, debugRemove(s.id+3+uint64(i))) //nolint:gosec // below pathMaxSegments
	}
	s.segments = segments
	return dst
}

// appendRemoves adds what takes away every shape the mob was sent.
func (s *pathShown) appendRemoves(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	if s.text {
		dst = append(dst, debugRemove(s.id))
	}
	if s.end {
		dst = append(dst, debugRemove(s.id+1))
	}
	if s.wanted {
		dst = append(dst, debugRemove(s.id+2))
	}
	for i := range s.segments {
		dst = append(dst, debugRemove(s.id+3+uint64(i))) //nolint:gosec // below pathMaxSegments
	}
	return dst
}
