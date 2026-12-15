package player

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// Redstone view (the "redstone" debug view, debugview.go, on a debug shape set): every block
// redstone deals with near the player gets a label laid flat on its top (on the floor for
// wire and rails, flattext.go), always turned one fixed way (upright for a player facing
// north, redstoneTextYaw) so it never turns or is resent as the player turns, with
// the strength of its circuit part (coloured red at 0, gold 1-7, yellow 8-14, green at 15)
// and, for some blocks, a short detail: a repeater's delay, a comparator's mode, a piston's
// arm. A block with a block tick waiting gets an aqua outline and a facing "in N t" label
// above it (the ticks left); a block a piston is
// moving gets a magenta outline where it is now. Only the box of blocks within range is
// read, and sub-chunks holding no such block are skipped by their palette.

const (
	// redstoneTextYaw is the fixed yaw of the flat power labels, in degrees: they read
	// upright for a player facing north and never turn with the player.
	redstoneTextYaw = yawNorth
	// redstoneOutline is the size of the tick outline, a little over a block so it is not
	// hidden in the block's faces.
	redstoneOutline = 1.04
	// redstoneLabelAbove is how far above the block's top the label's bottom line is.
	redstoneLabelAbove = 0.15
	// redstoneRepeaterTicks is how many game ticks one step of a repeater's delay is.
	redstoneRepeaterTicks = 2
	// redstoneSlab, redstonePlate and redstoneDaylight are the heights of a repeater's or
	// comparator's slab, a pressure plate and a daylight sensor, in blocks.
	redstoneSlab     = 2.0 / 16
	redstonePlate    = 1.0 / 16
	redstoneDaylight = 6.0 / 16
)

// Shape tags of the redstone view (debugKey.tag).
const (
	// redstoneTagLabel is a block's label.
	redstoneTagLabel uint8 = iota + 1
	// redstoneTagTick is a waiting tick's outline.
	redstoneTagTick
	// redstoneTagMoving is a moving block's outline.
	redstoneTagMoving
	// redstoneTagFlat is a block's flat power label.
	redstoneTagFlat
)

var (
	// redstoneTickColour is the waiting tick outline's colour, redstoneMovingColour the
	// moving block outline's.
	redstoneTickColour   = color.RGBA{R: 85, G: 255, B: 255, A: 255}
	redstoneMovingColour = color.RGBA{R: 255, G: 85, B: 255, A: 255}
)

// redstoneView is the redstone debug view of one player.
type redstoneView struct {
	debugShapeSet
	// r, s and at are the refresh's region, host and player position, for found.
	r  *world.Region
	s  *Host
	at mgl32.Vec3
	// ticks are the ticks left of each block with a waiting tick, gathered first.
	ticks map[cube.Pos]int64
	// things is the gather's list being filled by found.
	things []debugThing
	// text is reused to build labels.
	text []byte
	// ins and outs are the looked-at part's links, reused (redstonelinks.go).
	ins, outs []redstoneLink
	// colours are the player's colours of the links panel's roles, in redstoneRoles' order:
	// an index into redstonePaints plus one, 0 for the role's default (redstoneRoleDefaults).
	// They are kept for the session.
	colours [len(redstoneRoles)]uint8
	// points are the paths of the panel's links, reused (redstoneLink.path).
	points []cube.Pos
	// segs is how many path segments the panel being built has drawn.
	segs int
	// radius is the refresh's range, in blocks; pinned parts beyond it are not drawn.
	radius float32
	// m is the view's manager, set by gather, for clear to see whether the view is off.
	m *debugViews
	// pins are the pinned parts, the first npins of them (redstonelinks.go). They are
	// dropped when the view turns off.
	pins  [redstonePinMax]cube.Pos
	npins int
	// pinClick and pinClickTick are the part and tick of the last pinning click, to tell a
	// held click's repeats.
	pinClick     cube.Pos
	pinClickTick int64
}

// clear takes away every shape shown, and drops the pins when the view has turned off (not
// when it only moved to another region).
func (v *redstoneView) clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	if v.m != nil {
		if s := v.m.slot(redstoneName); s != nil && s.radius == 0 {
			v.npins = 0
		}
	}
	return v.debugShapeSet.clear(dst)
}

// gather wants a label for each redstone block within radius blocks, and outlines for
// waiting ticks and moving blocks.
func (v *redstoneView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.reset()
	feet := world.BlockAt(m.p.feet())
	n := int(radius)
	lo, hi := cube.Pos{feet[0] - n, feet[1] - n, feet[2] - n}, cube.Pos{feet[0] + n, feet[1] + n, feet[2] + n}
	v.r, v.s, v.at, v.things, v.radius, v.m = r, m.p.s, at, dst, radius, m
	if v.ticks == nil {
		v.ticks = map[cube.Pos]int64{}
	}
	r.EachTickIn(lo, hi, v.tickAt)
	if v.s.circuits.IsComponent != nil {
		r.FindBlocksIn(lo, hi, v.wanted, v.found)
	}
	// Blocks with a tick waiting that redstone does not deal with get the tick alone.
	for pos, left := range v.ticks {
		v.text = append(v.text[:0], "§bin "...)
		v.text = strconv.AppendInt(v.text, left, 10)
		v.text = append(v.text, " t"...)
		v.label(pos, 1)
		v.outline(pos, left)
	}
	clear(v.ticks)
	v.links(m.p)
	dst, v.things, v.r, v.s = v.things, nil, nil, nil
	return dst
}

// tickAt records a waiting tick, keeping the soonest at each block.
func (v *redstoneView) tickAt(pos cube.Pos, _ uint32, left int64) {
	if old, ok := v.ticks[pos]; !ok || left < old {
		v.ticks[pos] = left
	}
}

// wanted reports whether the view shows the block: a redstone block or a moving block.
func (v *redstoneView) wanted(block uint32) bool {
	return v.s.circuits.IsComponent(block) || v.s.isMovingBlock(block)
}

// found adds the shapes of one block the scan found.
func (v *redstoneView) found(pos cube.Pos, block uint32) {
	if v.s.isMovingBlock(block) {
		if lo, hi, ok := circuit.MovingBlockBox(v.r, pos); ok {
			v.things = v.add(debugKey{tag: redstoneTagMoving, x: int32(pos[0]), y: int32(pos[1]), z: int32(pos[2])}, debugShape{kind: protocol.PrimitiveShapeBox, at: lo.Add(hi).Mul(0.5), size: hi.Sub(lo), colour: redstoneMovingColour}, v.at, v.things) //nolint:gosec // block coordinates fit int32
		}
		return
	}
	power := int32(-1)
	if sig := v.s.circuits.Signal; sig != nil {
		power = sig(v.r, pos)
	}
	b := v.text[:0]
	if power >= 0 {
		b = append(b, redstoneColour(power)...)
		b = strconv.AppendInt(b, int64(power), 10)
	}
	b = v.detail(b, pos, block)
	v.text = b
	if len(b) > 0 {
		v.flatLabel(pos, block)
	}
	if left, ok := v.ticks[pos]; ok {
		delete(v.ticks, pos)
		v.text = append(v.text[:0], "§bin "...)
		v.text = strconv.AppendInt(v.text, left, 10)
		v.text = append(v.text, " t"...)
		v.label(pos, 1)
		v.outline(pos, left)
	}
}

// flatLabel lays the text in v.text flat on the top of the block at pos (on the floor for
// wire and rails), turned the fixed way redstoneTextYaw says, not toward the player. The
// text is made a string only when it changed.
func (v *redstoneView) flatLabel(pos cube.Pos, block uint32) {
	key := debugKey{tag: redstoneTagFlat, x: int32(pos[0]), y: int32(pos[1]), z: int32(pos[2])} //nolint:gosec // block coordinates fit int32
	text := ""
	if s := v.shown[key]; s != nil && s.shape.text == string(v.text) {
		text = s.shape.text
	} else {
		text = string(v.text)
	}
	at := flatFloorAt(pos, redstoneSurface(v.s.reg.Blocks.Name(block)), redstoneTextYaw)
	v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeText, at: at, colour: hitboxColour, text: text, flat: true, rot: mgl32.Vec3{90, redstoneTextYaw, 0}}, v.at, v.things)
}

// redstoneSurface is how high the top of a redstone block is, in blocks, where its flat
// label lies: on the floor for wire and rails, on the slab for repeaters and comparators.
func redstoneSurface(name string) float32 {
	switch {
	case name == blockname.RedstoneWire || circuit.IsRail(name):
		return 0
	case name == blockname.PoweredRepeater || name == blockname.UnpoweredRepeater ||
		name == blockname.PoweredComparator || name == blockname.UnpoweredComparator:
		return redstoneSlab
	case name == blockname.DaylightDetector || name == blockname.DaylightDetectorInverted:
		return redstoneDaylight
	case strings.HasSuffix(name, "_pressure_plate"):
		return redstonePlate
	}
	return 1
}

// detail appends a block's short detail after its power: a repeater's delay in game ticks
// ("2t"), a comparator's mode ("cmp" or "sub"), a piston's arm ("ret", "mov" or "ext").
func (v *redstoneView) detail(b []byte, pos cube.Pos, block uint32) []byte {
	blocks := v.s.reg.Blocks
	switch blocks.Name(block) {
	case blockname.PoweredRepeater, blockname.UnpoweredRepeater:
		delay, _ := blocks.States(block)[statename.RepeaterDelay].(int32)
		b = append(b, " §b"...)
		b = strconv.AppendInt(b, int64(delay+1)*redstoneRepeaterTicks, 10)
		b = append(b, 't')
	case blockname.PoweredComparator, blockname.UnpoweredComparator:
		if sub, _ := blocks.States(block)[statename.OutputSubtractBit].(uint8); sub != 0 {
			b = append(b, " §bsub"...)
		} else {
			b = append(b, " §bcmp"...)
		}
	case blockname.Piston, blockname.StickyPiston:
		be, ok := v.r.BlockEntity(pos)
		if !ok {
			break
		}
		switch progress, ok := circuit.PistonProgress(be); {
		case !ok:
		case progress <= 0:
			b = append(b, " §bret"...)
		case progress >= 1:
			b = append(b, " §bext"...)
		default:
			b = append(b, " §bmov"...)
		}
	}
	return b
}

// label wants the text in v.text, of lines lines, just above the block at pos. The text is
// made a string only when it changed.
func (v *redstoneView) label(pos cube.Pos, lines int) {
	key := debugKey{tag: redstoneTagLabel, x: int32(pos[0]), y: int32(pos[1]), z: int32(pos[2])} //nolint:gosec // block coordinates fit int32
	text := ""
	if s := v.shown[key]; s != nil && s.shape.text == string(v.text) {
		text = s.shape.text
	} else {
		text = string(v.text)
	}
	at := mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 1 + redstoneLabelAbove + float32(lines)*pathTextLine/2, float32(pos[2]) + 0.5}
	v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeText, at: at, colour: hitboxColour, text: text}, v.at, v.things)
}

// outline wants the aqua outline of a block with a tick waiting.
func (v *redstoneView) outline(pos cube.Pos, _ int64) {
	at := mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5}
	v.things = v.add(debugKey{tag: redstoneTagTick, x: int32(pos[0]), y: int32(pos[1]), z: int32(pos[2])}, debugShape{kind: protocol.PrimitiveShapeBox, at: at, size: mgl32.Vec3{redstoneOutline, redstoneOutline, redstoneOutline}, colour: redstoneTickColour}, v.at, v.things) //nolint:gosec // block coordinates fit int32
}

// redstoneColour is the § colour of a strength: red at 0, gold 1-7, yellow 8-14, green 15.
func redstoneColour(power int32) string {
	switch {
	case power <= 0:
		return "§c"
	case power < 8:
		return "§6"
	case power < 15:
		return "§e"
	}
	return "§a"
}
