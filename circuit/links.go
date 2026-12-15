package circuit

import (
	"slices"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
)

// Role is the part a circuit part plays, as the redstone library defines it
// (redstone.Kind.Role): a producer gives power, a consumer acts on it, a transporter (wire,
// a powered block) carries it on. It describes; it changes nothing the circuit does.
type Role = redstone.Role

const (
	// RoleNone is no circuit part.
	RoleNone = redstone.RoleNone
	// RoleProducer gives power: a redstone block, observer, daylight sensor, lectern, lever,
	// lightning rod, pressure plate, button, detector rail, target while a hit makes it give
	// power, sculk sensor, calibrated sculk sensor, jukebox, trapped chest, comparator,
	// tripwire hook, redstone torch, repeater.
	RoleProducer = redstone.RoleProducer
	// RoleConsumer acts on power: a lamp, piston, door, trapdoor, fence gate, powered,
	// activator or curved rail, dispenser, dropper, crafter, hopper, note block, TNT, bell,
	// big dripleaf, shelf, structure block, and a target while it gives no power.
	RoleConsumer = redstone.RoleConsumer
	// RoleTransporter carries power on: redstone wire, and a solid block power passes into.
	RoleTransporter = redstone.RoleTransporter
)

// Role is the role of the circuit part at pos, RoleNone when there is none. Runs: owner of
// the region, between its circuit evaluations.
func (t *Ticker) Role(r *world.Region, pos cube.Pos) Role {
	if c := t.circuitOf(r).sys.At(toPos(pos)); c != nil {
		return c.Role()
	}
	return RoleNone
}

// LinkKind is what the other end of a link is.
type LinkKind uint8

const (
	// LinkPart is a circuit part that is not wire: a lever, torch, repeater, comparator,
	// lamp, piston, rail...
	LinkPart LinkKind = iota
	// LinkWire is redstone wire.
	LinkWire
	// LinkBlock is a solid block power passes into (a powered block), not a part itself.
	LinkBlock
)

// Link is one link of a circuit part, as LinkFn gets it.
type Link struct {
	// Pos is the other part's position.
	Pos cube.Pos
	// Strength is the strength that passes along the link.
	Strength int32
	// Face is the name of the face the power enters the fed part by ("down", "up", "north",
	// "south", "west", "east"), "" for none or for a link carried along rails.
	Face string
	// Side is a side input of a repeater or comparator.
	Side bool
	// Kind is what the other part is.
	Kind LinkKind
	// Role is the part the other part plays (Ticker.Role).
	Role Role
	// Via is how many rails the power is carried along to reach the fed rail (BDS's rail
	// power inheritance), 0 for a link that is not carried.
	Via int32
	// Path is the way the power takes from the source to the fed part, both left out: the
	// wire it runs along, then for a link carried along rails the rail that takes it
	// directly and the rails after it. Without wire, the solid block between two parts that
	// both touch it (a repeater powering a block that powers a lamp). Empty when the two are
	// next to each other or no such path is found, and for links to wire and powered blocks. It is the Ticker's buffer,
	// valid only during the call: copy what is kept.
	Path []cube.Pos
}

// LinkFn is given one link of a circuit part.
type LinkFn func(l Link)

// linkFaces are the face names LinkFn gets, by redstone face.
var linkFaces = [...]string{redstone.Down: "down", redstone.Up: "up", redstone.North: "north", redstone.South: "south", redstone.West: "west", redstone.East: "east", redstone.NoFace: ""}

// linkFace is the name of a redstone face.
func linkFace(f redstone.Face) string {
	if int(f) < len(linkFaces) {
		return linkFaces[f]
	}
	return ""
}

// linkNear are the offsets from a fed part where the last wire of a path may be, nearest
// first: next to it, or two blocks away with the block power passes into between.
var linkNear = nearOffsets()

// nearOffsets lists the offsets of linkNear.
func nearOffsets() []redstone.Pos {
	var near []redstone.Pos
	for d := int32(1); d <= 2; d++ {
		for x := int32(-2); x <= 2; x++ {
			for y := int32(-2); y <= 2; y++ {
				for z := int32(-2); z <= 2; z++ {
					if absInt32(x)+absInt32(y)+absInt32(z) == d {
						near = append(near, redstone.Pos{X: x, Y: y, Z: z})
					}
				}
			}
		}
	}
	return near
}

// absInt32 is the absolute value of v.
func absInt32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// linkScratch is a region circuit's buffers for Links, kept so Links does not allocate.
type linkScratch struct {
	// path is the path being handed out (Link.Path).
	path []cube.Pos
	// chain is the rails of the rail line being walked, by how many rails away.
	chain []cube.Pos
}

// Links calls in for each part feeding the circuit part at pos and out for each part it
// feeds, as the circuit graph keeps them, and reports false when pos has no part. The graph
// links a part to the parts power starts from (levers, torches, repeaters, comparators...),
// not to the wire in between: a wire lists the sources that reach it and feeds nothing
// itself, and a source lists everything its signal reaches, every wire and powered block
// on the way included. The same part can come more than once, by different faces.
//
// Power carried along powered or activator rails (BDS's rail power inheritance) is
// resolved with the rail rule of the circuit itself (redstone.System.EachRailAlong): a rail
// lists the sources of the rails along its line that take power directly, with Via the
// rails in between, and a source lists every rail its power is carried on to from the
// rails it powers directly. Each link to a part comes with the way its power takes
// (Link.Path). An entry BDS handed on to another source along rails (redstone.Link.Entry)
// is listed as the part that powers it now, its path running from that part to the place
// the entry names and on along the wire from there (entryPath). A wire or powered block
// lists as fed the parts its power reaches (eachThrough). Runs: owner of the region,
// between its circuit evaluations.
func (t *Ticker) Links(r *world.Region, pos cube.Pos, in, out LinkFn) bool {
	rc := t.circuitOf(r)
	sys, p := rc.sys, toPos(pos)
	c := sys.At(p)
	if c == nil {
		return false
	}
	if in != nil {
		// A source carried along the rails is listed from the rail that takes it directly.
		c.EachSource(func(l redstone.Link) {
			if !l.Carried {
				rc.links.path = rc.entryPath(l, p, rc.links.path[:0])
				in(rc.link(l.Pos, l, 0, rc.links.path))
			}
		})
		sys.EachRailAlong(p, func(o *redstone.Component, at redstone.Pos, steps int32) {
			chain := rc.chainAt(at, steps)
			o.EachSource(func(l redstone.Link) {
				if l.Carried {
					return
				}
				path := append(rc.entryPath(l, at, rc.links.path[:0]), fromPos(at))
				for k := steps - 1; k >= 1; k-- {
					path = append(path, chain[k])
				}
				rc.links.path = path
				l.Face = redstone.NoFace
				in(rc.link(l.Pos, l, steps, path))
			})
		})
	}
	if out != nil {
		c.EachDest(func(l redstone.Link) {
			if l.Carried {
				return
			}
			d := sys.At(l.Pos)
			path := rc.links.path[:0]
			if d != nil && linkKind(d.Kind()) == LinkPart {
				dst := l.Pos
				l.Pos = p
				path = rc.entryPath(l, dst, path)
				l.Pos = dst
			}
			rc.links.path = path
			out(rc.link(l.Pos, l, 0, path))
			if d == nil || d.Kind() != redstone.KindRail {
				return
			}
			base := len(path)
			l.Face, l.Side = redstone.NoFace, false
			sys.EachRailAlong(l.Pos, func(_ *redstone.Component, at redstone.Pos, steps int32) {
				chain := rc.chainAt(at, steps)
				carried := append(append(rc.links.path[:base], fromPos(l.Pos)), chain[1:steps]...)
				rc.links.path = carried
				out(rc.link(at, l, steps, carried))
			})
		})
		if linkKind(c.Kind()) != LinkPart {
			rc.eachThrough(p, out)
		}
	}
	return true
}

// eachThrough calls out for each part the power running through the wire or powered block
// at p reaches: the parts the sources of p feed whose path (entryPath) passes p, each with
// the rest of its path after p. The graph links a part to its source, not to the wire on
// the way, so this is how a wire shows the lamp it lights.
func (rc *regionCircuit) eachThrough(p redstone.Pos, out LinkFn) {
	at := fromPos(p)
	rc.sys.At(p).EachSource(func(sl redstone.Link) {
		src := rc.sys.At(sl.Pos)
		if sl.Carried || src == nil {
			return
		}
		src.EachDest(func(l redstone.Link) {
			d := rc.sys.At(l.Pos)
			if l.Carried || l.Pos == p || d == nil || linkKind(d.Kind()) != LinkPart {
				return
			}
			dst := l.Pos
			l.Pos = sl.Pos
			path := rc.entryPath(l, dst, rc.links.path[:0])
			rc.links.path = path
			for i, q := range path {
				if q == at {
					l.Pos = dst
					out(rc.link(dst, l, 0, path[i+1:]))
					return
				}
			}
		})
	})
}

// entryPath appends to buf the path of the source entry l of the part at dst (l.Pos is the
// source's position): the wire from the source (wirePath). An entry BDS handed on to
// another source as power was carried along rails names a place that is not the source's
// (redstone.Link.Entry): its wire is traced from that place, which the path starts with.
func (rc *regionCircuit) entryPath(l redstone.Link, dst redstone.Pos, buf []cube.Pos) []cube.Pos {
	if l.Entry == l.Pos {
		return rc.wirePath(l.Pos, dst, buf)
	}
	if l.Entry != dst {
		buf = append(buf, fromPos(l.Entry))
	}
	return rc.wirePath(l.Entry, dst, buf)
}

// chainAt records the rail at, steps rails along the line being walked, and returns the
// line's rails so far: as EachRailAlong walks one way at a time, entries 1 to steps are the
// rails from the line's start to at.
func (rc *regionCircuit) chainAt(at redstone.Pos, steps int32) []cube.Pos {
	for int(steps) >= len(rc.links.chain) {
		rc.links.chain = append(rc.links.chain, cube.Pos{})
	}
	rc.links.chain[steps] = fromPos(at)
	return rc.links.chain
}

// link is one Link of Links: the part at p, with what l says of the link, carried along via
// rails, its power taking path.
func (rc *regionCircuit) link(p redstone.Pos, l redstone.Link, via int32, path []cube.Pos) Link {
	kind, role := LinkPart, RoleNone
	if c := rc.sys.At(p); c != nil {
		kind, role = linkKind(c.Kind()), c.Role()
	}
	return Link{Pos: fromPos(p), Strength: l.Strength, Face: linkFace(l.Face), Side: l.Side, Kind: kind, Role: role, Via: via, Path: path}
}

// wirePath appends to buf the wire the power of the source at src runs along to the part
// at dst, from src's end: the wire next to dst (or two away, past the block power passes
// into) carrying src's power, the one holding it at dst's own loss (the wire that
// delivered it) first, then the nearest with the least loss, then back towards src always to the
// wire the signal came from (redstone.System.EachWireStep) with less loss, the least first
// and the first in EachWireStep's order on a tie, so the path is the shortest the signal
// takes and stays the same between calls. Nothing is appended when src and dst are next to
// each other; with no wire next to dst carrying src's power, the powered block between them
// (blockPath) or nothing.
func (rc *regionCircuit) wirePath(src, dst redstone.Pos, buf []cube.Pos) []cube.Pos {
	sys := rc.sys
	if absInt32(src.X-dst.X)+absInt32(src.Y-dst.Y)+absInt32(src.Z-dst.Z) <= 1 {
		return buf
	}
	var cur redstone.Pos
	var curLoss, curNear int32
	found, curExact := false, false
	// The wire that delivered dst's power holds the source at dst's own loss.
	dstLoss, hasDst := int32(0), false
	if d := sys.At(dst); d != nil {
		dstLoss, hasDst = d.SourceLoss(src)
	}
	for _, o := range linkNear {
		n := redstone.Pos{X: dst.X + o.X, Y: dst.Y + o.Y, Z: dst.Z + o.Z}
		w := sys.At(n)
		if w == nil || w.Kind() != redstone.KindWire {
			continue
		}
		loss, ok := w.SourceLoss(src)
		near := absInt32(o.X) + absInt32(o.Y) + absInt32(o.Z)
		exact := hasDst && loss == dstLoss
		if ok && (!found || exact && !curExact || exact == curExact && (near < curNear || near == curNear && loss < curLoss)) {
			cur, curLoss, curNear, curExact, found = n, loss, near, exact, true
		}
	}
	if !found {
		return rc.blockPath(src, dst, buf)
	}
	start := len(buf)
	buf = append(buf, fromPos(cur))
	// A path is never longer than the signal's reach; the limit only guards the loop.
	for range sys.Rules().SignalReach + 1 {
		var next redstone.Pos
		var nextLoss int32
		ok := false
		sys.EachWireStep(cur, func(n redstone.Pos) {
			w := sys.At(n)
			if w == nil {
				return
			}
			if loss, has := w.SourceLoss(src); has && loss < curLoss && (!ok || loss < nextLoss) {
				next, nextLoss, ok = n, loss, true
			}
		})
		if !ok {
			break
		}
		buf = append(buf, fromPos(next))
		cur, curLoss = next, nextLoss
	}
	slices.Reverse(buf[start:])
	return buf
}

// blockPath appends to buf the solid block the power of the source at src passes into on
// its way to the part at dst, when the two are not joined by wire but both touch one powered
// block (a repeater, block, then lamp): the block is the path. Nothing is appended when no
// such block carries src's power.
func (rc *regionCircuit) blockPath(src, dst redstone.Pos, buf []cube.Pos) []cube.Pos {
	for _, f := range [...]redstone.Face{redstone.Down, redstone.Up, redstone.North, redstone.South, redstone.West, redstone.East} {
		n := dst.Side(f)
		if absInt32(src.X-n.X)+absInt32(src.Y-n.Y)+absInt32(src.Z-n.Z) != 1 {
			continue
		}
		if b := rc.sys.At(n); b != nil && b.Kind() == redstone.KindPowered {
			if _, ok := b.SourceLoss(src); ok {
				return append(buf, fromPos(n))
			}
		}
	}
	return buf
}

// linkKind is what a component of kind k is, for LinkFn.
func linkKind(k redstone.Kind) LinkKind {
	switch k {
	case redstone.KindWire:
		return LinkWire
	case redstone.KindPowered:
		return LinkBlock
	}
	return LinkPart
}
