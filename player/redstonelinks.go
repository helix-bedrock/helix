package player

import (
	"errors"
	"image/color"
	"slices"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// Redstone links (part of the redstone view, redstoneview.go): the circuit part the player
// looks at, and each part the player pinned, gets a small panel above it, or beside it at eye
// height when the player is close (panelAt): its name,
// position and power, what powers it and what it powers, as the circuit graph links them
// (circuit.Ticker.Links). The graph links a source (lever, torch, repeater, comparator...)
// to everything its signal reaches, not only to what is next to it, so the panel lists the
// parts at the ends of those paths, counts the wire in between on one line, and leaves out
// the solid blocks power passes into (the ground under wire), which are not circuit parts.
// Power carried along powered or activator rails is resolved to the source of the rail
// that takes it directly: a rail lists that source "via N rails", and the source counts the
// rails it reaches that way on one line, as it counts wire. Links to the same position by
// several faces are merged into one line, keeping the highest strength. Each linked part
// gets a small box and a path: segments from the source along the wire, rails or block its
// power takes (circuit.Link.Path) to the fed part. A link with no such way and not next to
// the part reads "(no path)" and gets no line; wire and rails reached through rails get
// neither. Each linked part's text, path and box take the colour of its role
// (circuit.Ticker.Role): producers gold, consumers yellow, wire and powered blocks white by
// default, settable per player (SetRedstoneColour). Pins (PinRedstone, RedstonePinClick)
// keep a part's panel drawn while the player looks elsewhere; the looked-at part's panel
// goes with the view's next refresh after looking away.

const (
	// redstoneReach is how far the player's look finds a part, in blocks.
	redstoneReach = 8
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
	// redstonePanelNear is the level distance from the player's eyes to the block's centre,
	// in blocks, within which the panel goes beside the block at eye height (panelAt).
	redstonePanelNear = 3
	// redstonePanelBeside is how far from the block's centre towards the player the panel
	// goes when beside it, in blocks: just past the block's face.
	redstonePanelBeside = 0.8
	// redstonePanelScale is the panel's text size, of the client's default.
	redstonePanelScale = 0.6
	// redstoneSegMax is how many line segments one panel's paths draw at most; the rest of
	// its paths are left out.
	redstoneSegMax = 256
	// redstonePathHeight is how high over its block's bottom a path runs along wire and
	// rails, in blocks.
	redstonePathHeight = 0.1
	// redstonePinMax is how many parts a player can pin.
	redstonePinMax = 8
	// redstonePinRepeat is how many ticks after a pinning click on a part another click on it
	// is taken as the same click held (a held click repeats), in ticks.
	redstonePinRepeat = 10
)

// Shape tags of the links (debugKey.tag), after the redstone view's own: one run of
// redstoneTagsPerPanel tags per panel, the looked-at part's first (panel 0), then each pin's.
const (
	// redstoneTagPanel is a panel's text (x, y, z: its part).
	redstoneTagPanel uint8 = redstoneTagFlat + 1 + iota
	// redstoneTagInBox is the box on a feeding part (x, y, z: that part).
	redstoneTagInBox
	// redstoneTagOutBox is the box on a fed part.
	redstoneTagOutBox
	// redstoneTagPath is one segment of a path (x: its number in the panel).
	redstoneTagPath
	// redstoneTagsPerPanel is how many tags each panel takes.
	redstoneTagsPerPanel = redstoneTagPath - redstoneTagPanel + 1
)

// redstonePaint is one colour a role can be shown in.
type redstonePaint struct {
	// name is the colour's name, as /debug colour and SetRedstoneColour take it.
	name string
	// title is the name the debug menu's dropdowns show.
	title string
	// code is the § colour code of the panel's text.
	code string
	// rgba is the colour of the lines and boxes.
	rgba color.RGBA
}

// redstonePaints are the colours a role can be shown in: the bright § colours.
var redstonePaints = [...]redstonePaint{
	{"gold", "Gold", "§6", color.RGBA{R: 255, G: 170, A: 255}},
	{"yellow", "Yellow", "§e", color.RGBA{R: 255, G: 255, B: 85, A: 255}},
	{"white", "White", "§f", color.RGBA{R: 255, G: 255, B: 255, A: 255}},
	{"aqua", "Aqua", "§b", color.RGBA{R: 85, G: 255, B: 255, A: 255}},
	{"green", "Green", "§a", color.RGBA{R: 85, G: 255, B: 85, A: 255}},
	{"red", "Red", "§c", color.RGBA{R: 255, G: 85, B: 85, A: 255}},
	{"light_purple", "Light Purple", "§d", color.RGBA{R: 255, G: 85, B: 255, A: 255}},
	{"blue", "Blue", "§9", color.RGBA{R: 85, G: 85, B: 255, A: 255}},
}

// redstoneRoles are the roles the links panel colours, in the order of RedstoneRoles and of
// redstoneView.colours. Which part plays which role is the circuit's (circuit.Ticker.Role).
var redstoneRoles = [...]circuit.Role{circuit.RoleProducer, circuit.RoleConsumer, circuit.RoleTransporter}

// redstoneRoleDefaults are the roles' colours until the player picks others, in
// redstoneRoles' order, as indices into redstonePaints: producers gold, consumers yellow,
// transporters white.
var redstoneRoleDefaults = [len(redstoneRoles)]uint8{0, 1, 2}

// RedstoneRoles lists the roles a linked part of the redstone links panel can have, whose
// colours SetRedstoneColour sets: "producer", "consumer" and "transporter" (the circuit's
// role names). Runs: anywhere.
func RedstoneRoles() []string {
	names := make([]string, len(redstoneRoles))
	for i, r := range redstoneRoles {
		names[i] = r.String()
	}
	return names
}

// RedstoneColours lists the colours SetRedstoneColour takes, by name ("gold", "yellow",
// "white", "aqua", "green", "red", "light_purple", "blue"). Runs: anywhere.
func RedstoneColours() []string {
	names := make([]string, len(redstonePaints))
	for i, c := range redstonePaints {
		names[i] = c.name
	}
	return names
}

// RedstoneColourTitles lists RedstoneColours' names as the debug menu shows them ("Gold",
// "Light Purple"...), in the same order. Runs: anywhere.
func RedstoneColourTitles() []string {
	names := make([]string, len(redstonePaints))
	for i, c := range redstonePaints {
		names[i] = c.title
	}
	return names
}

// redstoneRoleNamed is the index in redstoneRoles of the role with the name, false for none.
func redstoneRoleNamed(name string) (int, bool) {
	for i, r := range redstoneRoles {
		if r.String() == name {
			return i, true
		}
	}
	return 0, false
}

// redstonePaintNamed is the index in redstonePaints of the colour with the name, a space
// read as an underscore and case ignored; false for none.
func redstonePaintNamed(name string) (uint8, bool) {
	for i, c := range redstonePaints {
		if strings.EqualFold(strings.ReplaceAll(name, " ", "_"), c.name) {
			return uint8(i), true //nolint:gosec // eight colours
		}
	}
	return 0, false
}

// SetRedstoneColour sets the colour the redstone links panel shows a role in for this
// player, by names (RedstoneRoles, RedstoneColours), for the session; false for an unknown
// role or colour. The view shows it on its next refresh. Runs: the player's region.
func (p *Player) SetRedstoneColour(role, colour string) bool {
	ro, ok := redstoneRoleNamed(role)
	if !ok {
		return false
	}
	c, ok := redstonePaintNamed(colour)
	if !ok {
		return false
	}
	m := p.debugManager()
	m.redstone.colours[ro] = c + 1
	if s := m.slot(redstoneName); s != nil {
		s.due = 0
	}
	return true
}

// RedstoneColour is the name of the colour the redstone links panel shows the role in for
// this player (RedstoneRoles, RedstoneColours), "" for an unknown role. Runs: the player's
// region.
func (p *Player) RedstoneColour(role string) string {
	ro, ok := redstoneRoleNamed(role)
	if !ok {
		return ""
	}
	if p.debug == nil {
		return redstonePaints[redstoneRoleDefaults[ro]].name
	}
	return p.debug.redstone.paint(redstoneRoles[ro]).name
}

// redstoneName is the redstone view's name in DebugViews.
const redstoneName = "redstone"

// paint is the colour the player shows the role in; a part with no role is shown as a
// transporter.
func (v *redstoneView) paint(role circuit.Role) *redstonePaint {
	i := 2
	for j, r := range redstoneRoles {
		if r == role {
			i = j
			break
		}
	}
	if c := v.colours[i]; c > 0 && int(c) <= len(redstonePaints) {
		return &redstonePaints[c-1]
	}
	return &redstonePaints[redstoneRoleDefaults[i]]
}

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
	// role is the part the other end plays, which picks its colour.
	role circuit.Role
	// via is how many rails the power is carried along, 0 for none; merged, the fewest.
	via int32
	// path and pathLen are where the link's path (circuit.Link.Path) is in
	// redstoneView.points.
	path, pathLen int32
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

// linkIn records a part feeding the panel's part.
func (v *redstoneView) linkIn(l circuit.Link) { v.ins = append(v.ins, v.newLink(l)) }

// linkOut records a part the panel's part feeds.
func (v *redstoneView) linkOut(l circuit.Link) { v.outs = append(v.outs, v.newLink(l)) }

// newLink is the panel's record of a circuit link, its path copied into v.points.
func (v *redstoneView) newLink(l circuit.Link) redstoneLink {
	start := len(v.points)
	v.points = append(v.points, l.Path...)
	return redstoneLink{
		pos: l.Pos, strength: l.Strength, faces: redstoneFaceBit(l.Face), side: l.Side, kind: l.Kind, role: l.Role, via: l.Via,
		path: int32(start), pathLen: int32(len(l.Path)), //nolint:gosec // a refresh's paths are short
	}
}

// mergeLinks merges the links to the same position into the first of them, keeping the
// highest strength, every face and the fewest rails carried along, and sorts the rest:
// parts reached directly, parts reached along rails, wire, then blocks, each strongest
// first, then nearest along the rails. It works in place and returns the shortened list.
func mergeLinks(list []redstoneLink) []redstoneLink {
	n := 0
	for _, l := range list {
		merged := false
		for j := range n {
			if m := &list[j]; m.pos == l.pos {
				m.strength = max(m.strength, l.strength)
				m.faces |= l.faces
				m.side = m.side || l.side
				if l.via < m.via {
					m.via, m.path, m.pathLen = l.via, l.path, l.pathLen
				}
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
		if ra, rb := linkRank(a), linkRank(b); ra != rb {
			return ra - rb
		}
		if a.strength != b.strength {
			return int(b.strength - a.strength)
		}
		return int(a.via - b.via)
	})
	return list
}

// linkRank is where a link sorts: parts reached directly, parts reached along rails, wire,
// blocks.
func linkRank(l redstoneLink) int {
	switch {
	case l.kind != circuit.LinkPart:
		return int(l.kind) + 1
	case l.via > 0:
		return 1
	}
	return 0
}

// lookedAt is the circuit part the player looks at within redstoneReach: the first block
// along its look that is not air (wire has no collision box, so lookBlock's rule does not fit
// here), if that is a part. It walks the look with blockRay (lookray.go).
func lookedAt(p *Player, r *world.Region) (cube.Pos, bool) {
	isPart := p.s.circuits.IsComponent
	if isPart == nil || r == nil {
		return cube.Pos{}, false
	}
	ray := newBlockRay(p.entity.Position(), p.entity.Rotation().Direction(), redstoneReach)
	air := p.s.reg.Blocks.Air()
	for {
		pos, _, ok := ray.advance()
		if !ok {
			return cube.Pos{}, false
		}
		b, ok := r.Block(pos, 0)
		if !ok {
			return cube.Pos{}, false
		}
		if b != air {
			return pos, isPart(b)
		}
	}
}

// links adds the panels, paths and boxes of the pinned parts within the view's range and of
// the looked-at part, dropping the pins whose block is no longer a part.
func (v *redstoneView) links(p *Player) {
	if v.s.circuits.Links == nil {
		return
	}
	v.dropPins()
	for i, pin := range v.pins[:v.npins] {
		d := mgl32.Vec3{float32(pin[0]) + 0.5, float32(pin[1]) + 0.5, float32(pin[2]) + 0.5}.Sub(v.at)
		if d.Len() <= v.radius {
			v.panel(pin, i+1, true)
		}
	}
	if pos, ok := lookedAt(p, v.r); ok && !v.pinned(pos) {
		v.panel(pos, 0, false)
	}
}

// panel adds one part's panel, its paths and boxes, under panel number n's tags; pinned
// marks the header.
func (v *redstoneView) panel(pos cube.Pos, n int, pinned bool) {
	clear(v.ins)
	clear(v.outs)
	v.ins, v.outs, v.points = v.ins[:0], v.outs[:0], v.points[:0]
	if !v.s.circuits.Links(v.r, pos, v.linkIn, v.linkOut) {
		return
	}
	v.ins, v.outs = mergeLinks(v.ins), mergeLinks(v.outs)
	// A part feeding itself shows once, under its inputs, and only while the loop carries
	// power. The solid blocks power passes into (the ground under wire) are not parts of
	// the circuit, so they are left out.
	v.ins = dropLinks(v.ins, pos, true)
	v.outs = dropLinks(v.outs, pos, false)
	b := v.text[:0]
	if pinned {
		b = append(b, "§d[pinned] "...)
	}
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
	b, lines = v.appendLinks(b, lines, pos, v.ins, "§fPowered by:", false)
	b, lines = v.appendLinks(b, lines, pos, v.outs, "§fPowers:", true)
	v.text = b
	base := redstoneTagPanel + uint8(n)*redstoneTagsPerPanel                         //nolint:gosec // at most redstonePinMax + 1 panels
	key := debugKey{tag: base, x: int32(pos[0]), y: int32(pos[1]), z: int32(pos[2])} //nolint:gosec // block coordinates fit int32
	text := ""
	if s := v.shown[key]; s != nil && s.shape.text == string(v.text) {
		text = s.shape.text
	} else {
		text = string(v.text)
	}
	at := panelAt(pos, v.at, lines)
	v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeText, at: at, colour: hitboxColour, text: text, scale: redstonePanelScale}, v.at, v.things)
	v.segs = 0
	v.linkShapes(pos, v.ins, base, false)
	v.linkShapes(pos, v.outs, base, true)
}

// panelAt is where the panel of lines lines on the part at pos goes for a player whose eyes
// are at eyes. Within redstonePanelNear blocks (level distance) it is beside the block, on
// the player's side, at eye height, so a close player sees its header even next to a tall
// block; further away it is above the block. The client centres the text on its location:
// above the block it is raised by half its height, so the bottom line stays
// redstonePanelAbove over the block and the header is on top.
func panelAt(pos cube.Pos, eyes mgl32.Vec3, lines int) mgl32.Vec3 {
	centre := blockCentre(pos)
	d := mgl32.Vec2{eyes[0] - centre[0], eyes[2] - centre[2]}
	if l := d.Len(); l <= redstonePanelNear && l > 0 {
		d = d.Mul(redstonePanelBeside / l)
		return mgl32.Vec3{centre[0] + d[0], eyes[1], centre[2] + d[1]}
	}
	return mgl32.Vec3{centre[0], float32(pos[1]) + 1 + redstonePanelAbove + float32(lines)*pathTextLine*redstonePanelScale/2, centre[2]}
}

// linkEnd is where a path and its box meet the part at pos: the block's centre, but for a low
// part (wire, rail, repeater, comparator, plate, daylight sensor) its top surface, at least
// redstonePathHeight, so the path stays flat along the ground instead of rising to a centre
// half a block up.
func (v *redstoneView) linkEnd(pos cube.Pos) mgl32.Vec3 {
	end := blockCentre(pos)
	if b, ok := v.r.Block(pos, 0); ok {
		if h := redstoneSurface(v.s.reg.Blocks.Name(b)); h < 0.5 {
			end[1] = float32(pos[1]) + max(h, redstonePathHeight)
		}
	}
	return end
}

// blockCentre is the centre of the block at pos.
func blockCentre(pos cube.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5}
}

// appendLinks appends one merged, sorted list of links to the panel's text: the title, the
// parts (at most redstoneListMax lines and a "+N more"), for a list of fed parts (fed) one
// line per kind of rail reached along rails, and one line for the wire. It reports the
// panel's line count with them.
func (v *redstoneView) appendLinks(b []byte, lines int, from cube.Pos, list []redstoneLink, title string, fed bool) ([]byte, int) {
	b = append(b, '\n')
	b = append(b, title...)
	lines++
	if len(list) == 0 {
		b = append(b, "\n§f  none"...)
		return b, lines + 1
	}
	parts, wires, _ := splitLinks(list)
	var carried []redstoneLink
	if fed {
		parts, carried = splitCarried(parts)
	}
	b, lines = v.appendList(b, lines, from, parts)
	b, lines = v.appendCarried(b, lines, carried)
	if len(wires) > 0 {
		// Sorted strongest first: the first is the strongest, the last the weakest.
		colour := v.paint(circuit.RoleTransporter).code
		b = append(b, '\n')
		b = append(b, colour...)
		b = append(b, "  Redstone Wire §fx"...)
		b = strconv.AppendInt(b, int64(len(wires)), 10)
		b = append(b, ' ')
		b = append(b, redstoneColour(wires[len(wires)-1].strength)...)
		b = strconv.AppendInt(b, int64(wires[len(wires)-1].strength), 10)
		if wires[0].strength != wires[len(wires)-1].strength {
			b = append(b, " §fto "...)
			b = append(b, redstoneColour(wires[0].strength)...)
			b = strconv.AppendInt(b, int64(wires[0].strength), 10)
		}
		lines++
	}
	return b, lines
}

// splitCarried splits the parts of a list sorted by mergeLinks into those reached directly
// and those reached along rails.
func splitCarried(parts []redstoneLink) (direct, carried []redstoneLink) {
	for i, l := range parts {
		if l.via > 0 {
			return parts[:i], parts[i:]
		}
	}
	return parts, nil
}

// appendCarried appends the rails reached along rails, one line for each kind of rail
// ("Golden Rail x6 via rails"), and reports the panel's line count with them.
func (v *redstoneView) appendCarried(b []byte, lines int, carried []redstoneLink) ([]byte, int) {
	for i, l := range carried {
		name := v.blockName(l.pos)
		seen := false
		for _, o := range carried[:i] {
			if v.blockName(o.pos) == name {
				seen = true
				break
			}
		}
		if seen {
			continue
		}
		n := 0
		for _, o := range carried[i:] {
			if v.blockName(o.pos) == name {
				n++
			}
		}
		b = append(b, '\n')
		b = append(b, v.paint(l.role).code...)
		b = append(b, "  "...)
		b = append(b, v.partName(l.pos)...)
		b = append(b, " §fx"...)
		b = strconv.AppendInt(b, int64(n), 10)
		b = append(b, " via rails"...)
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
// more", each in its role's colour, and reports the panel's line count with them. A link
// back to from itself reads "(itself)"; one carried along rails ends "via N rails".
func (v *redstoneView) appendList(b []byte, lines int, from cube.Pos, list []redstoneLink) ([]byte, int) {
	for i, l := range list {
		if i == redstoneListMax {
			b = append(b, "\n§f  +"...)
			b = strconv.AppendInt(b, int64(len(list)-i), 10)
			b = append(b, " more"...)
			return b, lines + 1
		}
		colour := v.paint(l.role).code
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
		if !linkHasPath(l, from) {
			b = append(b, " §7(no path)"...)
		}
		if l.via > 0 {
			b = append(b, " §fvia "...)
			b = strconv.AppendInt(b, int64(l.via), 10)
			b = append(b, " rail"...)
			if l.via > 1 {
				b = append(b, 's')
			}
		}
		lines++
	}
	return b, lines
}

// linkShapes adds the shapes of one list of links of the part at from, under the panel's
// tags from base: for each linked part but from itself, at most redstoneLinkMax, a small box
// on it and its path, all in its role's colour. A path runs from the source's centre along
// each wire and rail its power takes (circuit.Link.Path), just over their floor, to the fed
// part's centre: one short line for parts next to each other. A link with no such way
// (linkHasPath) gets its box but no line, rather than a guessed one. Wire gets none, nor do the
// rails a part feeds along rails (they are counted); a source carried along rails gets
// them, as it is the real source. fed says the list is of fed parts.
func (v *redstoneView) linkShapes(from cube.Pos, list []redstoneLink, base uint8, fed bool) {
	parts, _, _ := splitLinks(list)
	boxTag := base + redstoneTagInBox - redstoneTagPanel
	if fed {
		boxTag = base + redstoneTagOutBox - redstoneTagPanel
	}
	n := 0
	for _, l := range parts {
		if n == redstoneLinkMax {
			break
		}
		if l.pos == from || l.via > 0 && fed {
			continue
		}
		n++
		c := v.paint(l.role).rgba
		to := v.linkEnd(l.pos)
		x, y, z := int32(l.pos[0]), int32(l.pos[1]), int32(l.pos[2]) //nolint:gosec // block coordinates fit int32
		v.things = v.add(debugKey{tag: boxTag, x: x, y: y, z: z}, debugShape{kind: protocol.PrimitiveShapeBox, at: to, size: mgl32.Vec3{redstoneLinkBox, redstoneLinkBox, redstoneLinkBox}, colour: c}, v.at, v.things)
		src, dst := l.pos, from
		if fed {
			src, dst = from, l.pos
		}
		if !linkHasPath(l, from) {
			// A guessed line across the ground would show a way the power does not take.
			continue
		}
		last := v.linkEnd(src)
		for _, pt := range v.points[l.path : l.path+l.pathLen] {
			next := mgl32.Vec3{float32(pt[0]) + 0.5, float32(pt[1]) + redstonePathHeight, float32(pt[2]) + 0.5}
			v.segment(base, last, next, c)
			last = next
		}
		v.segment(base, last, v.linkEnd(dst), c)
	}
}

// linkHasPath reports whether the power of link l to or from the part at from takes a way
// the panel can draw: the two are next to each other, or the link has a path along wire,
// rails or the block between (circuit.Link.Path). A link back to from itself counts as
// having one.
func linkHasPath(l redstoneLink, from cube.Pos) bool {
	if l.pathLen > 0 || l.pos == from {
		return true
	}
	d := 0
	for j := range 3 {
		d += max(l.pos[j]-from[j], from[j]-l.pos[j])
	}
	return d == 1
}

// segment adds one line of a panel's paths, under the panel's tags from base, unless the
// panel has drawn redstoneSegMax already.
func (v *redstoneView) segment(base uint8, a, b mgl32.Vec3, c color.RGBA) {
	if v.segs >= redstoneSegMax {
		return
	}
	key := debugKey{tag: base + redstoneTagPath - redstoneTagPanel, x: int32(v.segs)} //nolint:gosec // at most redstoneSegMax
	v.segs++
	v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeLine, at: a, size: b, colour: c}, v.at, v.things)
}

// pinned reports whether pos is pinned.
func (v *redstoneView) pinned(pos cube.Pos) bool {
	return slices.Contains(v.pins[:v.npins], pos)
}

// dropPins drops, in place, the pins whose block is no longer a circuit part; a block that
// cannot be read (outside the region) keeps its pin.
func (v *redstoneView) dropPins() {
	isPart := v.s.circuits.IsComponent
	if isPart == nil {
		return
	}
	n := 0
	for _, pin := range v.pins[:v.npins] {
		if b, ok := v.r.Block(pin, 0); ok && !isPart(b) {
			continue
		}
		v.pins[n] = pin
		n++
	}
	v.npins = n
}

// unpin removes pos from the pins, reporting whether it was one.
func (v *redstoneView) unpin(pos cube.Pos) bool {
	i := slices.Index(v.pins[:v.npins], pos)
	if i < 0 {
		return false
	}
	copy(v.pins[i:v.npins], v.pins[i+1:v.npins])
	v.npins--
	return true
}

// Errors of the redstone pins.
var (
	// ErrRedstoneViewOff is a pin asked for while the redstone debug view is off.
	ErrRedstoneViewOff = errors.New("the redstone view is off; turn it on with /debug redstone")
	// ErrNoRedstonePart is a pin asked for with no circuit part looked at.
	ErrNoRedstonePart = errors.New("look at a redstone part within " + strconv.Itoa(redstoneReach) + " blocks")
	// ErrRedstonePinsFull is a pin asked for with redstonePinMax pins already.
	ErrRedstonePinsFull = errors.New("you have " + strconv.Itoa(redstonePinMax) + " pins already; unpin one first")
	// ErrRedstoneNotPinned is an unpin asked for with nothing pinned to unpin.
	ErrRedstoneNotPinned = errors.New("nothing pinned to unpin")
)

// redstoneOn is the player's redstone view while it is on, with the region the player is in;
// nil when the view is off.
func (p *Player) redstoneOn() (*redstoneView, *world.Region) {
	if p.debug == nil || p.entity == nil {
		return nil, nil
	}
	if s := p.debug.slot(redstoneName); s == nil || s.radius == 0 {
		return nil, nil
	}
	return &p.debug.redstone, p.entity.Region()
}

// refreshRedstone asks for the redstone view's refresh on the next tick.
func (p *Player) refreshRedstone() {
	if s := p.debug.slot(redstoneName); s != nil {
		s.due = 0
	}
}

// PinRedstone pins the circuit part the player looks at: its panel, paths and boxes stay
// drawn while it is within the redstone view's range, also looking elsewhere, until it is
// unpinned, the view turns off or the player leaves. Up to redstonePinMax (8) pins. It
// returns the part's position; an error when the view is off, no part is looked at or the
// pins are full. Pinning a pinned part changes nothing. Runs: the player's region.
func (p *Player) PinRedstone() (cube.Pos, error) {
	v, r := p.redstoneOn()
	if v == nil {
		return cube.Pos{}, ErrRedstoneViewOff
	}
	pos, ok := lookedAt(p, r)
	if !ok {
		return cube.Pos{}, ErrNoRedstonePart
	}
	return pos, v.pin(p, pos)
}

// pin adds pos to the pins.
func (v *redstoneView) pin(p *Player, pos cube.Pos) error {
	if v.pinned(pos) {
		return nil
	}
	if v.npins == redstonePinMax {
		return ErrRedstonePinsFull
	}
	v.pins[v.npins] = pos
	v.npins++
	p.refreshRedstone()
	return nil
}

// UnpinRedstone unpins the circuit part the player looks at if it is pinned, else the
// nearest pin, and returns its position; ErrRedstoneNotPinned when there is none. Runs: the
// player's region.
func (p *Player) UnpinRedstone() (cube.Pos, error) {
	if p.debug == nil || p.debug.redstone.npins == 0 {
		return cube.Pos{}, ErrRedstoneNotPinned
	}
	v := &p.debug.redstone
	if pos, ok := lookedAt(p, p.entity.Region()); ok && v.unpin(pos) {
		p.refreshRedstone()
		return pos, nil
	}
	feet := p.entity.Position()
	best, bestDist := cube.Pos{}, float32(-1)
	for _, pin := range v.pins[:v.npins] {
		if d := blockCentre(pin).Sub(feet).Len(); bestDist < 0 || d < bestDist {
			best, bestDist = pin, d
		}
	}
	v.unpin(best)
	p.refreshRedstone()
	return best, nil
}

// UnpinAllRedstone unpins every pinned circuit part and returns how many there were. Runs:
// the player's region.
func (p *Player) UnpinAllRedstone() int {
	if p.debug == nil {
		return 0
	}
	n := p.debug.redstone.npins
	p.debug.redstone.npins = 0
	if n > 0 {
		p.refreshRedstone()
	}
	return n
}

// RedstonePins lists the positions of the pinned circuit parts, in the order they were
// pinned. Runs: the player's region.
func (p *Player) RedstonePins() []cube.Pos {
	if p.debug == nil {
		return nil
	}
	return slices.Clone(p.debug.redstone.pins[:p.debug.redstone.npins])
}

// RedstonePinClick is the pinning gesture: a sneaking click (use, never attack) with a stick
// on a circuit part while the redstone view is on toggles its pin. handled says the click
// was the gesture, so the caller cancels it: nothing is placed, used or broken. msg is what
// to tell the player, "" for nothing (a held click repeats, and the repeats within
// redstonePinRepeat ticks of the last click on the same part are ignored). Runs: the
// player's region.
func (p *Player) RedstonePinClick(pos cube.Pos, block uint32) (handled bool, msg string) {
	v, r := p.redstoneOn()
	if v == nil || r == nil || !p.Sneaking() || p.Held().Name != itemname.Stick {
		return false, ""
	}
	if isPart := p.s.circuits.IsComponent; isPart == nil || !isPart(block) {
		return false, ""
	}
	now := r.CurrentTick()
	repeat := v.pinClick == pos && now-v.pinClickTick <= redstonePinRepeat
	v.pinClick, v.pinClickTick = pos, now
	if repeat {
		return true, ""
	}
	if v.unpin(pos) {
		p.refreshRedstone()
		return true, "Unpinned " + v.partNameIn(p, r, pos) + " at " + posText(pos) + "."
	}
	if err := v.pin(p, pos); err != nil {
		return true, "Could not pin: " + err.Error() + "."
	}
	return true, "Pinned " + v.partNameIn(p, r, pos) + " at " + posText(pos) + "; sneak and use with a stick again to unpin."
}

// partNameIn is partName outside a refresh, reading the block in r.
func (v *redstoneView) partNameIn(p *Player, r *world.Region, pos cube.Pos) string {
	keepR, keepS := v.r, v.s
	v.r, v.s = r, p.s
	name := v.partName(pos)
	v.r, v.s = keepR, keepS
	return name
}

// posText is a block position as chat shows it: "(x, y, z)".
func posText(pos cube.Pos) string {
	return "(" + strconv.Itoa(pos[0]) + ", " + strconv.Itoa(pos[1]) + ", " + strconv.Itoa(pos[2]) + ")"
}

// blockName is the name of the block at pos, "" when it cannot be read.
func (v *redstoneView) blockName(pos cube.Pos) string {
	b, ok := v.r.Block(pos, 0)
	if !ok {
		return ""
	}
	return v.s.reg.Blocks.Name(b)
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
