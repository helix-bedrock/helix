package player

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// Redstone links (part of the redstone view, redstoneview.go): the circuit part the player
// looks at gets a small panel just above it: its name, position and power, what powers it
// and what it powers, as the circuit graph links them (circuit.Ticker.Links). The graph
// links a source (lever, torch, repeater, comparator...) to everything its signal reaches,
// not only to what is next to it, so the panel lists the parts at the ends of those paths,
// counts the wire in between on one line, and leaves out the solid blocks power passes
// into (the ground under wire), which are not circuit parts. Links to the same position by several faces are merged into one
// line, keeping the highest strength. Lines go from the part to each linked part, aqua to
// the parts feeding it and gold to the parts it feeds, with a small box on each; wire gets
// neither. Looking
// away takes them away with the view's next refresh.

const (
	// redstoneReach is how far the player's look finds a part, in blocks.
	redstoneReach = 8
	// redstoneRayStep is the step the look ray is walked in, in blocks.
	redstoneRayStep = 0.05
	// redstoneListMax is how many entries each list of the panel shows; the rest are counted
	// in a "+N more" line.
	redstoneListMax = 4
	// redstoneLinkMax is how many linked parts of each list get a line and a box.
	redstoneLinkMax = 8
	// redstoneLinkBox is the size of the box on each linked part, in blocks.
	redstoneLinkBox = 0.3
	// redstonePanelAbove is how far above the block's top the panel's bottom line is, over
	// the block's own label.
	redstonePanelAbove = 0.5
	// redstonePanelScale is the panel's text size, of the client's default.
	redstonePanelScale = 0.6
)

// Shape tags of the links (debugKey.tag), after the redstone view's own.
const (
	// redstoneTagPanel is the looked-at part's panel.
	redstoneTagPanel uint8 = redstoneTagFlat + 1 + iota
	// redstoneTagInLine is the line to a feeding part (x, y, z: that part).
	redstoneTagInLine
	// redstoneTagOutLine is the line to a fed part.
	redstoneTagOutLine
	// redstoneTagInBox is the box on a feeding part.
	redstoneTagInBox
	// redstoneTagOutBox is the box on a fed part.
	redstoneTagOutBox
)

var (
	// redstoneInColour is the shapes on the parts feeding the looked-at part.
	redstoneInColour = color.RGBA{R: 85, G: 255, B: 255, A: 255}
	// redstoneOutColour is the shapes on the parts the looked-at part feeds.
	redstoneOutColour = color.RGBA{R: 255, G: 170, A: 255}
)

// redstoneFaces are the face names circuit.LinkFn gives, by bit of redstoneLink.faces.
var redstoneFaces = [...]string{"down", "up", "north", "south", "west", "east"}

// redstoneLink is one link of the looked-at part.
type redstoneLink struct {
	// pos is the other end's position.
	pos cube.Pos
	// strength is the strength passing along the link, the highest of the merged ones.
	strength int32
	// faces has bit i set for each redstoneFaces[i] the power enters the fed part by.
	faces uint8
	// side is a side input of a repeater or comparator.
	side bool
	// kind is what the other end is.
	kind circuit.LinkKind
}

// redstoneFaceBit is the bit of redstoneLink.faces for a face name, 0 for none.
func redstoneFaceBit(face string) uint8 {
	for i, f := range redstoneFaces {
		if f == face {
			return 1 << i
		}
	}
	return 0
}

// linkIn records a part feeding the looked-at part.
func (v *redstoneView) linkIn(pos cube.Pos, strength int32, face string, side bool, kind circuit.LinkKind) {
	v.ins = append(v.ins, redstoneLink{pos: pos, strength: strength, faces: redstoneFaceBit(face), side: side, kind: kind})
}

// linkOut records a part the looked-at part feeds.
func (v *redstoneView) linkOut(pos cube.Pos, strength int32, face string, side bool, kind circuit.LinkKind) {
	v.outs = append(v.outs, redstoneLink{pos: pos, strength: strength, faces: redstoneFaceBit(face), side: side, kind: kind})
}

// mergeLinks merges the links to the same position into the first of them, keeping the
// highest strength and every face, and sorts the rest: parts, then wire, then blocks, each
// strongest first. It works in place and returns the shortened list.
func mergeLinks(list []redstoneLink) []redstoneLink {
	n := 0
	for _, l := range list {
		merged := false
		for j := range n {
			if m := &list[j]; m.pos == l.pos {
				m.strength = max(m.strength, l.strength)
				m.faces |= l.faces
				m.side = m.side || l.side
				merged = true
				break
			}
		}
		if !merged {
			list[n] = l
			n++
		}
	}
	list = list[:n]
	slices.SortStableFunc(list, func(a, b redstoneLink) int {
		if a.kind != b.kind {
			return int(a.kind) - int(b.kind)
		}
		return int(b.strength - a.strength)
	})
	return list
}

// lookedAt is the circuit part the player looks at within redstoneReach: the first block
// along its look that is not air, if that is a part.
func (v *redstoneView) lookedAt(p *Player) (cube.Pos, bool) {
	isPart := v.s.circuits.IsComponent
	if isPart == nil {
		return cube.Pos{}, false
	}
	eye := p.entity.Position()
	dir := p.entity.Rotation().Direction()
	air := v.s.reg.Blocks.Air()
	last := cube.Pos{0, -1 << 30, 0}
	for d := float32(0); d <= redstoneReach; d += redstoneRayStep {
		pos := world.BlockAt(eye.Add(dir.Mul(d)))
		if pos == last {
			continue
		}
		last = pos
		b, ok := v.r.Block(pos, 0)
		if !ok {
			return cube.Pos{}, false
		}
		if b != air {
			return pos, isPart(b)
		}
	}
	return cube.Pos{}, false
}

// links adds the looked-at part's panel, lines and boxes.
func (v *redstoneView) links(p *Player) {
	clear(v.ins)
	clear(v.outs)
	v.ins, v.outs = v.ins[:0], v.outs[:0]
	if v.s.circuits.Links == nil {
		return
	}
	pos, ok := v.lookedAt(p)
	if !ok || !v.s.circuits.Links(v.r, pos, v.linkIn, v.linkOut) {
		return
	}
	v.ins, v.outs = mergeLinks(v.ins), mergeLinks(v.outs)
	// A part feeding itself shows once, under its inputs, and only while the loop carries
	// power. The solid blocks power passes into (the ground under wire) are not parts of
	// the circuit, so they are left out.
	v.ins = dropLinks(v.ins, pos, true)
	v.outs = dropLinks(v.outs, pos, false)
	b := v.text[:0]
	b = append(b, "§e"...)
	b = append(b, v.partName(pos)...)
	b = append(b, " §f("...)
	b = strconv.AppendInt(b, int64(pos[0]), 10)
	b = append(b, ", "...)
	b = strconv.AppendInt(b, int64(pos[1]), 10)
	b = append(b, ", "...)
	b = strconv.AppendInt(b, int64(pos[2]), 10)
	b = append(b, ')')
	if sig := v.s.circuits.Signal; sig != nil {
		power := sig(v.r, pos)
		b = append(b, " §fpower "...)
		b = append(b, redstoneColour(power)...)
		b = strconv.AppendInt(b, int64(power), 10)
	}
	lines := 1
	b, lines = v.appendLinks(b, lines, pos, v.ins, "§b", "§bPowered by:")
	b, lines = v.appendLinks(b, lines, pos, v.outs, "§6", "§6Powers:")
	v.text = b
	key := debugKey{tag: redstoneTagPanel, x: int32(pos[0]), y: int32(pos[1]), z: int32(pos[2])} //nolint:gosec // block coordinates fit int32
	text := ""
	if s := v.shown[key]; s != nil && s.shape.text == string(v.text) {
		text = s.shape.text
	} else {
		text = string(v.text)
	}
	centre := mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5}
	// The client centres the text on its location: raised by half its height, the bottom
	// line stays redstonePanelAbove over the block and the header is on top.
	at := mgl32.Vec3{centre[0], float32(pos[1]) + 1 + redstonePanelAbove + float32(lines)*pathTextLine*redstonePanelScale/2, centre[2]}
	v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeText, at: at, colour: hitboxColour, text: text, scale: redstonePanelScale}, v.at, v.things)
	v.linkShapes(centre, pos, v.ins, redstoneTagInLine, redstoneTagInBox, redstoneInColour)
	v.linkShapes(centre, pos, v.outs, redstoneTagOutLine, redstoneTagOutBox, redstoneOutColour)
}

// appendLinks appends one merged, sorted list of links to the panel's text: the title, the
// parts (at most redstoneListMax lines and a "+N more") and one line for the wire. It
// reports the panel's line count with them.
func (v *redstoneView) appendLinks(b []byte, lines int, from cube.Pos, list []redstoneLink, colour, title string) ([]byte, int) {
	b = append(b, '\n')
	b = append(b, title...)
	lines++
	if len(list) == 0 {
		b = append(b, "\n§f  none"...)
		return b, lines + 1
	}
	parts, wires, _ := splitLinks(list)
	b, lines = v.appendList(b, lines, from, parts, colour)
	if len(wires) > 0 {
		// Sorted strongest first: the first is the strongest, the last the weakest.
		b = append(b, '\n')
		b = append(b, colour...)
		b = append(b, "  Redstone Wire §fx"...)
		b = strconv.AppendInt(b, int64(len(wires)), 10)
		b = append(b, ' ')
		b = append(b, redstoneColour(wires[len(wires)-1].strength)...)
		b = strconv.AppendInt(b, int64(wires[len(wires)-1].strength), 10)
		if wires[0].strength != wires[len(wires)-1].strength {
			b = append(b, colour...)
			b = append(b, " to "...)
			b = append(b, redstoneColour(wires[0].strength)...)
			b = strconv.AppendInt(b, int64(wires[0].strength), 10)
		}
		lines++
	}
	return b, lines
}

// dropLinks removes, in place, the powered solid blocks of list and its links back to from
// itself: all of them, or with keepSelf only those carrying no power. It keeps list's order.
func dropLinks(list []redstoneLink, from cube.Pos, keepSelf bool) []redstoneLink {
	n := 0
	for _, l := range list {
		if l.kind == circuit.LinkBlock || l.pos == from && (!keepSelf || l.strength == 0) {
			continue
		}
		list[n] = l
		n++
	}
	return list[:n]
}

// splitLinks splits a list sorted by mergeLinks into its parts, wire and blocks.
func splitLinks(list []redstoneLink) (parts, wires, blocks []redstoneLink) {
	w := len(list)
	for i, l := range list {
		if l.kind != circuit.LinkPart {
			w = i
			break
		}
	}
	k := len(list)
	for i := w; i < len(list); i++ {
		if list[i].kind == circuit.LinkBlock {
			k = i
			break
		}
	}
	return list[:w], list[w:k], list[k:]
}

// appendList appends links to the panel's text, at most redstoneListMax lines and a "+N
// more", and reports the panel's line count with them. A link back to from itself reads
// "(itself)".
func (v *redstoneView) appendList(b []byte, lines int, from cube.Pos, list []redstoneLink, colour string) ([]byte, int) {
	for i, l := range list {
		if i == redstoneListMax {
			b = append(b, '\n')
			b = append(b, colour...)
			b = append(b, "  +"...)
			b = strconv.AppendInt(b, int64(len(list)-i), 10)
			b = append(b, " more"...)
			return b, lines + 1
		}
		b = append(b, '\n')
		b = append(b, colour...)
		b = append(b, "  "...)
		b = append(b, v.partName(l.pos)...)
		if l.pos == from {
			b = append(b, " §f(itself)"...)
		} else {
			b = append(b, " §f("...)
			for j := range 3 {
				if j > 0 {
					b = append(b, ", "...)
				}
				d := l.pos[j] - from[j]
				if d > 0 {
					b = append(b, '+')
				}
				b = strconv.AppendInt(b, int64(d), 10)
			}
			b = append(b, ')')
		}
		b = append(b, ' ')
		b = append(b, redstoneColour(l.strength)...)
		b = strconv.AppendInt(b, int64(l.strength), 10)
		if l.faces != 0 {
			b = append(b, colour...)
			b = append(b, " in "...)
			first := true
			for f, name := range redstoneFaces {
				if l.faces&(1<<f) == 0 {
					continue
				}
				if !first {
					b = append(b, ", "...)
				}
				first = false
				b = append(b, name...)
			}
		}
		if l.side {
			b = append(b, " side"...)
		}
		lines++
	}
	return b, lines
}

// linkShapes adds the shapes of one list of links: for each linked part but the looked-at
// part itself, at most redstoneLinkMax, a line from the looked-at part's centre and a small
// box on it. Wire gets none.
func (v *redstoneView) linkShapes(centre mgl32.Vec3, from cube.Pos, list []redstoneLink, lineTag, boxTag uint8, c color.RGBA) {
	parts, _, _ := splitLinks(list)
	n := 0
	for _, l := range parts {
		if n == redstoneLinkMax {
			break
		}
		if l.pos == from {
			continue
		}
		n++
		to := mgl32.Vec3{float32(l.pos[0]) + 0.5, float32(l.pos[1]) + 0.5, float32(l.pos[2]) + 0.5}
		x, y, z := int32(l.pos[0]), int32(l.pos[1]), int32(l.pos[2]) //nolint:gosec // block coordinates fit int32
		v.things = v.add(debugKey{tag: lineTag, x: x, y: y, z: z}, debugShape{kind: protocol.PrimitiveShapeLine, at: centre, size: to, colour: c}, v.at, v.things)
		v.things = v.add(debugKey{tag: boxTag, x: x, y: y, z: z}, debugShape{kind: protocol.PrimitiveShapeBox, at: to, size: mgl32.Vec3{redstoneLinkBox, redstoneLinkBox, redstoneLinkBox}, colour: c}, v.at, v.things)
	}
}

// partName is the clean name of the block at pos: "minecraft:unpowered_repeater" is
// "Repeater"; "Part" when the block cannot be read.
func (v *redstoneView) partName(pos cube.Pos) string {
	b, ok := v.r.Block(pos, 0)
	if !ok {
		return "Part"
	}
	name := v.s.reg.Blocks.Name(b)
	if i := strings.IndexByte(name, ':'); i >= 0 {
		name = name[i+1:]
	}
	// The lit and unlit, powered and unpowered forms of a part read as one part.
	for _, prefix := range []string{"unpowered_", "powered_", "unlit_", "lit_"} {
		if strings.HasPrefix(name, prefix) {
			name = name[len(prefix):]
			break
		}
	}
	return goalTitle(name)
}
