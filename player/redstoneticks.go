package player

import (
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// Redstone ticks view (the "redstoneticks" debug view, debugview.go, on a debug shape set):
// what the circuits near the player did in their last evaluation, and what waits. Each part
// that changed in the evaluation gets a small number above it, its place in the order the
// evaluation changed the parts (1 first), coloured by the phase it changed in, with its new
// strength; a repeater whose lock changed gets a second number above the first. Each circuit
// block with a block tick waiting (repeaters, comparators, torches, observers, pistons...)
// gets an aqua outline and "in N t", the ticks left.
//
// While the world runs, the numbers of the last evaluation that changed something stay for
// redstoneTicksShow ticks. While the ticks are frozen (/tick freeze) only the very last
// evaluation shows, as long as the world stands still, so /tick step shows what each step
// changed: bright when the evaluation
// ran in the tick the world stands at, grey when that tick had no evaluation (circuits
// evaluate every other tick) and the numbers are an earlier tick's; a stepped evaluation that
// changed nothing clears them. The region records changes only while a view asks
// (circuit.Ticker.Changes).

const (
	// redstoneTicksName is the redstone ticks view's name in DebugViews.
	redstoneTicksName = "redstoneticks"
	// redstoneTicksShow is how many region ticks an evaluation's numbers stay while the world
	// runs: one second.
	redstoneTicksShow = 20
	// redstoneTicksMax is how many changes of one evaluation the view keeps; the circuits
	// record no more.
	redstoneTicksMax = 512
	// redstoneTicksOrderAbove is how far above the block's top an order number's middle is:
	// over the waiting tick's "in N t" line.
	redstoneTicksOrderAbove = redstoneLabelAbove + pathTextLine*1.5
	// redstoneTicksScale is the order numbers' text size.
	redstoneTicksScale = 0.8
)

// Shape tags of the redstone ticks view (debugKey.tag).
const (
	// redstoneTicksTagOrder is a changed part's order number.
	redstoneTicksTagOrder uint8 = iota + 1
	// redstoneTicksTagLock is the order number of a repeater's lock change.
	redstoneTicksTagLock
	// redstoneTicksTagLabel is a waiting tick's "in N t".
	redstoneTicksTagLabel
	// redstoneTicksTagOutline is a waiting tick's outline.
	redstoneTicksTagOutline
)

// redstoneTicksView is the redstone ticks debug view of one player.
type redstoneTicksView struct {
	debugShapeSet
	// s and at are the refresh's host and player position, for tickAt and the shapes.
	s  *Host
	at mgl32.Vec3
	// things is the gather's list being filled.
	things []debugThing
	// text is reused to build labels.
	text []byte
	// changes is the view's copy of the evaluation it shows, in order; the buffer is made
	// once.
	changes []circuit.PartChange
	// round is the count of recorded evaluations the view last saw, known says it saw one.
	round uint64
	known bool
	// tick is the region tick of the evaluation in changes.
	tick int64
	// stale says an evaluation that changed nothing ran after the one in changes, so the
	// numbers are not the last evaluation's any more.
	stale bool
	// ticks are the ticks left of each circuit block with a waiting tick, reused.
	ticks map[cube.Pos]int64
}

// clear takes away every shape shown and forgets the evaluation: the next region's record
// counts on its own.
func (v *redstoneTicksView) clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	v.changes, v.known = v.changes[:0], false
	return v.debugShapeSet.clear(dst)
}

// take reads the region's record (changes of its last evaluation, their round and tick) at
// region tick now, and reports whether the view shows numbers and whether they are grey
// (an earlier tick's, while frozen). While the world runs the last evaluation that changed
// something shows for redstoneTicksShow ticks; frozen, only the very last evaluation shows.
func (v *redstoneTicksView) take(changes []circuit.PartChange, round uint64, tick, now int64, frozen bool) (show, dim bool) {
	if !v.known || round != v.round {
		// A new evaluation: one that changed nothing replaces what is shown only while
		// frozen, where every step counts.
		if v.known && (len(changes) > 0 || frozen) {
			if v.changes == nil {
				v.changes = make([]circuit.PartChange, 0, redstoneTicksMax)
			}
			v.changes = append(v.changes[:0], changes[:min(len(changes), redstoneTicksMax)]...)
			v.tick, v.stale = tick, false
		} else if v.known {
			v.stale = true
		}
		v.round, v.known = round, true
	}
	if len(v.changes) == 0 {
		return false, false
	}
	age := now - v.tick
	if frozen {
		return !v.stale, age > 0
	}
	return age <= redstoneTicksShow, false
}

// gather wants the order numbers of the shown evaluation and the waiting ticks within
// radius blocks.
func (v *redstoneTicksView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.reset()
	v.s, v.at, v.things = m.p.s, at, dst
	feet := world.BlockAt(m.p.feet())
	n := int(radius)
	lo, hi := cube.Pos{feet[0] - n, feet[1] - n, feet[2] - n}, cube.Pos{feet[0] + n, feet[1] + n, feet[2] + n}
	if hook := v.s.circuits.Changes; hook != nil {
		changes, round, tick := hook(r)
		if show, dim := v.take(changes, round, tick, r.CurrentTick(), !r.Simulating()); show {
			for i := range v.changes {
				c := &v.changes[i]
				pos := cube.Pos{int(c.Pos.X), int(c.Pos.Y), int(c.Pos.Z)}
				if pos[0] < lo[0] || pos[0] > hi[0] || pos[1] < lo[1] || pos[1] > hi[1] || pos[2] < lo[2] || pos[2] > hi[2] {
					continue
				}
				v.order(pos, i+1, c, dim)
			}
		}
	}
	if v.s.circuits.IsComponent != nil {
		if v.ticks == nil {
			v.ticks = map[cube.Pos]int64{}
		}
		r.EachTickIn(lo, hi, v.tickAt)
		for pos, left := range v.ticks {
			v.waiting(pos, left)
		}
		clear(v.ticks)
	}
	dst, v.things, v.s = v.things, nil, nil
	return dst
}

// tickAt records a tick waiting on a circuit block, keeping the soonest at each block.
func (v *redstoneTicksView) tickAt(pos cube.Pos, block uint32, left int64) {
	if !v.s.circuits.IsComponent(block) {
		return
	}
	if old, ok := v.ticks[pos]; !ok || left < old {
		v.ticks[pos] = left
	}
}

// redstoneTicksPhaseColour is the § colour of a phase's order numbers: gold for the producer
// phase, green for the phase of everything else, light purple for a repeater's lock; grey
// when dim.
func redstoneTicksPhaseColour(phase circuit.Phase, dim bool) string {
	switch {
	case dim:
		return "§7"
	case phase == circuit.PhaseProducer:
		return "§6"
	case phase == circuit.PhaseLock:
		return "§d"
	}
	return "§a"
}

// redstoneTicksOrderText appends a changed part's label: its order number in its phase's
// colour, then its new strength in grey ("§63 §7=15"); a lock change reads "lock" instead of
// a strength.
func redstoneTicksOrderText(b []byte, order int, c *circuit.PartChange, dim bool) []byte {
	b = append(b, redstoneTicksPhaseColour(c.Phase, dim)...)
	b = strconv.AppendInt(b, int64(order), 10)
	if c.Phase == circuit.PhaseLock {
		return append(b, " §7lock"...)
	}
	b = append(b, " §7="...)
	return strconv.AppendInt(b, int64(c.Strength), 10)
}

// order wants the order number of change c, the order-th of its evaluation, above the block
// at pos; a lock change's number goes a line higher, over the part's own.
func (v *redstoneTicksView) order(pos cube.Pos, order int, c *circuit.PartChange, dim bool) {
	v.text = redstoneTicksOrderText(v.text[:0], order, c, dim)
	tag, y := redstoneTicksTagOrder, float32(pos[1])+1+redstoneTicksOrderAbove
	if c.Phase == circuit.PhaseLock {
		tag, y = redstoneTicksTagLock, y+pathTextLine
	}
	v.label(debugKey{tag: tag, x: int32(pos[0]), y: int32(pos[1]), z: int32(pos[2])}, mgl32.Vec3{float32(pos[0]) + 0.5, y, float32(pos[2]) + 0.5}, redstoneTicksScale) //nolint:gosec // block coordinates fit int32
}

// waiting wants the outline and "in N t" of a circuit block whose tick runs in left ticks.
func (v *redstoneTicksView) waiting(pos cube.Pos, left int64) {
	v.text = append(v.text[:0], "§bin "...)
	v.text = strconv.AppendInt(v.text, left, 10)
	v.text = append(v.text, " t"...)
	x, y, z := int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	v.label(debugKey{tag: redstoneTicksTagLabel, x: x, y: y, z: z}, mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 1 + redstoneLabelAbove + pathTextLine/2, float32(pos[2]) + 0.5}, 0)
	mid := mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5}
	v.things = v.add(debugKey{tag: redstoneTicksTagOutline, x: x, y: y, z: z}, debugShape{kind: protocol.PrimitiveShapeBox, at: mid, size: mgl32.Vec3{redstoneOutline, redstoneOutline, redstoneOutline}, colour: redstoneTickColour}, v.at, v.things)
}

// label wants the text in v.text at at, facing the player, at the text size scale (0 for
// the client's own). The text is made a string only when it changed.
func (v *redstoneTicksView) label(key debugKey, at mgl32.Vec3, scale float32) {
	text := ""
	if s := v.shown[key]; s != nil && s.shape.text == string(v.text) {
		text = s.shape.text
	} else {
		text = string(v.text)
	}
	v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeText, at: at, colour: hitboxColour, text: text, scale: scale}, v.at, v.things)
}
