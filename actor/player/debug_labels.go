package player

import (
	"cmp"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// Debug labels: the text that debug views put on the same thing is drawn as one label, so two
// views never draw their text at the same spot over each other. A label belongs to an anchor,
// an entity or a block position, and is made of sections, one per kind of text a view puts
// there (debugSection), always in the same order: above a mob the mob info panel, then the
// goals; beside a block the block info panel, the redstone links panel, the mob info view's
// block entity panel, the redstone view's waiting tick and the redstone ticks view's order
// numbers and waiting tick. A grey separator line parts the sections of different views, and a
// section with the same text as one before it (the same "in N t" from two views) shows once.
//
// Views set their sections while they refresh; after a view's refresh the sections it did not
// set again are dropped (sweep), and a view turned off drops all of its own (drop). The manager
// then sends each label whose text, size or place changed, nearest first, under the same
// shared limits as the views' shapes; a label with no section left is taken away. The text is
// rebuilt only when a section changed, into a reused buffer, and made a string only when it
// reads differently from what was sent.
//
// A label's place: above an entity, its bottom line pathTextAbove over the top of its box;
// for a block with a panel section, the panel spot (panelAt: beside the block at eye height
// when close, above it otherwise); for a block with only small labels, just above the block's
// top (redstoneLabelAbove). The text grows upwards by its line count at the label's size, the
// largest of its sections' sizes.

// Slots of the views that put text into labels, as indices of DebugViews.
const (
	// debugSlotPaths is the paths view's slot.
	debugSlotPaths = 1
	// debugSlotMobInfo is the mob info view's slot.
	debugSlotMobInfo = 2
	// debugSlotRedstone is the redstone view's slot (its waiting ticks and links panels).
	debugSlotRedstone = 4
	// debugSlotRedstoneTicks is the redstone ticks view's slot.
	debugSlotRedstoneTicks = 8
	// debugSlotBlockInfo is the block info view's slot.
	debugSlotBlockInfo = 9
)

const (
	// debugLabelSlot places the labels' debug shape IDs, after every view's: label IDs start
	// at debugLabelSlot<<debugShapeShift.
	debugLabelSlot = debugViewCount + 1
	// debugLabelSeparator is the line between the sections of two views: short and dark grey.
	debugLabelSeparator = "§8- - - - - -"
)

// debugSection is one kind of text on a label; the constants' order is the order the sections
// are drawn in, top first.
type debugSection uint8

const (
	// debugSecMobInfo is the mob info panel over an entity.
	debugSecMobInfo debugSection = iota
	// debugSecPaths is a mob's goal text.
	debugSecPaths
	// debugSecBlockInfo is the block info panel.
	debugSecBlockInfo
	// debugSecLinks is a redstone part's links panel.
	debugSecLinks
	// debugSecMobInfoBlock is the mob info view's panel of a block with a block entity.
	debugSecMobInfoBlock
	// debugSecRedstone is the redstone view's "in N t" of a waiting tick.
	debugSecRedstone
	// debugSecTicksLock is the redstone ticks view's order number of a repeater's lock change.
	debugSecTicksLock
	// debugSecTicksOrder is the redstone ticks view's order number of a changed part.
	debugSecTicksOrder
	// debugSecTicksWaiting is the redstone ticks view's "in N t" of a waiting tick.
	debugSecTicksWaiting
	// debugSecCount is how many kinds of section there are.
	debugSecCount
)

// debugSecViews is the slot of the view that sets each section, by debugSection.
var debugSecViews = [debugSecCount]uint8{
	debugSlotMobInfo, debugSlotPaths, debugSlotBlockInfo, debugSlotRedstone, debugSlotMobInfo,
	debugSlotRedstone, debugSlotRedstoneTicks, debugSlotRedstoneTicks, debugSlotRedstoneTicks,
}

// debugSecPanel says, by debugSection, which sections put a block's label at the panel spot
// (panelAt) instead of just above the block.
var debugSecPanel = [debugSecCount]bool{debugSecBlockInfo: true, debugSecLinks: true, debugSecMobInfoBlock: true}

// debugLabelKey is a label's anchor: an entity (e), or a block position (pos, with e nil).
type debugLabelKey struct {
	// e is the entity the label is over, nil for a block.
	e *world.Entity
	// pos is the block the label is on; zero for an entity.
	pos cube.Pos
}

// debugEntityLabel is the anchor of the label over e.
func debugEntityLabel(e *world.Entity) debugLabelKey { return debugLabelKey{e: e} }

// debugBlockLabel is the anchor of the label on the block at pos.
func debugBlockLabel(pos cube.Pos) debugLabelKey { return debugLabelKey{pos: pos} }

// debugLabelPart is one section of a label as its view last set it.
type debugLabelPart struct {
	// text is the section's text, with § colour codes and '\n' between lines.
	text string
	// lines is how many lines text has.
	lines int
	// scale is the size the view wants the text at, of the client's default (0 for the
	// default).
	scale float32
	// tick is the manager tick of the view's refresh that last set it.
	tick uint64
	// on says the section is set.
	on bool
}

// debugLabel is one anchor's label.
type debugLabel struct {
	// key is the label's anchor.
	key debugLabelKey
	// parts are its sections, by debugSection.
	parts [debugSecCount]debugLabelPart
	// base is, for an entity, the middle of the top of its box as the last view saw it;
	// unused for a block.
	base mgl32.Vec3
	// id is the label's debug shape ID, given when it is first sent.
	id uint64
	// sent says the client has the label, as shape.
	sent  bool
	shape debugShape
	// changed says a section changed since text was built; queued that the label is in the
	// queue of labels to look at.
	changed, queued bool
	// text is the merged text, rebuilt when changed; lines its line count and scale its size.
	text  []byte
	lines int
	scale float32
	// dist is how far the label is from the player, squared, for the queue's order.
	dist float32
}

// debugLabels is a player's labels.
type debugLabels struct {
	// base is the first label shape ID, next the offset of the next new label's ID.
	base, next uint64
	// all is every label with a section, by anchor.
	all map[debugLabelKey]*debugLabel
	// queue is the labels whose text, sections or place may have changed, to send or take
	// away at the next flush.
	queue []*debugLabel
	// free are labels taken away, kept for reuse.
	free []*debugLabel
	// parts counts the sections set by each view slot, so a view with none sweeps nothing.
	parts [debugViewCount]int
	// sent is how many labels the client has.
	sent int
}

// set sets section sec of the label on key to text, of lines lines, at size scale, at the
// manager tick tick; base is the top of an entity's box (unused for a block). Empty text
// unsets the section. The text is made a string only when it changed.
func (l *debugLabels) set(key debugLabelKey, sec debugSection, text []byte, lines int, scale float32, base mgl32.Vec3, tick uint64) {
	if sec >= debugSecCount {
		return
	}
	lb := l.all[key]
	if len(text) == 0 {
		if lb != nil && lb.parts[sec].on {
			l.off(lb, sec)
		}
		return
	}
	if lb == nil {
		lb = l.label(key)
	}
	p := &lb.parts[sec]
	if !p.on {
		p.on = true
		l.parts[debugSecViews[sec]]++
		lb.changed = true
	}
	if p.text != string(text) {
		p.text = string(text)
		lb.changed = true
	}
	if p.lines != lines || p.scale != scale {
		p.lines, p.scale = lines, scale
		lb.changed = true
	}
	p.tick = tick
	moved := key.e != nil && lb.base != base
	lb.base = base
	// A block's panel spot follows the player's eyes, so it is looked at whenever set.
	if lb.changed || moved || key.e == nil && debugSecPanel[sec] {
		l.enqueue(lb)
	}
}

// label is a new, empty label on key.
func (l *debugLabels) label(key debugLabelKey) *debugLabel {
	var lb *debugLabel
	if n := len(l.free); n > 0 {
		lb, l.free[n-1] = l.free[n-1], nil
		l.free = l.free[:n-1]
	} else {
		lb = &debugLabel{}
	}
	lb.key = key
	if l.all == nil {
		l.all = map[debugLabelKey]*debugLabel{}
	}
	l.all[key] = lb
	return lb
}

// off unsets the section sec of lb.
func (l *debugLabels) off(lb *debugLabel, sec debugSection) {
	lb.parts[sec] = debugLabelPart{}
	l.parts[debugSecViews[sec]]--
	lb.changed = true
	l.enqueue(lb)
}

// enqueue puts lb in the queue once.
func (l *debugLabels) enqueue(lb *debugLabel) {
	if !lb.queued {
		lb.queued = true
		l.queue = append(l.queue, lb)
	}
}

// sweep unsets the sections of the view in slot that its refresh of tick did not set.
func (l *debugLabels) sweep(slot int, tick uint64) {
	l.unset(slot, tick, false)
}

// drop unsets every section of the view in slot, which turned off.
func (l *debugLabels) drop(slot int) {
	l.unset(slot, 0, true)
}

// unset unsets the sections of the view in slot: all of them, or those not set at tick.
func (l *debugLabels) unset(slot int, tick uint64, all bool) {
	if slot < 0 || slot >= debugViewCount || l.parts[slot] == 0 {
		return
	}
	for _, lb := range l.all {
		for sec := range debugSecCount {
			p := &lb.parts[sec]
			if p.on && int(debugSecViews[sec]) == slot && (all || p.tick != tick) {
				l.off(lb, sec)
			}
		}
	}
}

// flush appends the shapes of the queued labels that changed, nearest to eyes first: at most
// *sendLeft of them (counted down), and new ones only while fewer than room labels are on the
// client. Labels with no section left are taken away. What is left over stays queued.
func (l *debugLabels) flush(dst []protocol.PrimitiveShape, eyes mgl32.Vec3, sendLeft *int, room int) []protocol.PrimitiveShape {
	for _, lb := range l.queue {
		lb.dist = lb.at(eyes).Sub(eyes).LenSqr()
	}
	slices.SortFunc(l.queue, debugLabelNearer)
	left := l.queue[:0]
	for _, lb := range l.queue {
		if !lb.any() {
			if lb.sent {
				dst = append(dst, debugRemove(lb.id))
				l.sent--
			}
			delete(l.all, lb.key)
			*lb = debugLabel{text: lb.text[:0]}
			l.free = append(l.free, lb)
			continue
		}
		if lb.changed {
			lb.build()
			lb.changed = false
		}
		at := lb.at(eyes)
		if lb.sent && lb.shape.at == at && lb.shape.scale == lb.scale && lb.shape.text == string(lb.text) {
			lb.queued = false
			continue
		}
		if *sendLeft <= 0 || !lb.sent && l.sent >= room {
			left = append(left, lb)
			continue
		}
		if lb.shape.text != string(lb.text) {
			lb.shape.text = string(lb.text)
		}
		lb.shape.kind, lb.shape.at, lb.shape.colour, lb.shape.scale = protocol.PrimitiveShapeText, at, hitboxColour, lb.scale
		if !lb.sent {
			lb.id, lb.sent = l.base+l.next, true
			l.next++
			l.sent++
		}
		dst = append(dst, lb.shape.shapeData(lb.id))
		*sendLeft--
		lb.queued = false
	}
	clear(l.queue[len(left):])
	l.queue = left
	return dst
}

// clear appends the removal of every label sent and forgets them all.
func (l *debugLabels) clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	for _, lb := range l.all {
		if lb.sent {
			dst = append(dst, debugRemove(lb.id))
		}
	}
	clear(l.queue)
	l.all, l.queue, l.free, l.parts, l.sent = nil, l.queue[:0], nil, [debugViewCount]int{}, 0
	return dst
}

// live is how many labels the client has.
func (l *debugLabels) live() int { return l.sent }

// debugLabelNearer orders labels nearest first.
func debugLabelNearer(a, b *debugLabel) int { return cmp.Compare(a.dist, b.dist) }

// any reports whether lb has a section set.
func (lb *debugLabel) any() bool {
	for i := range lb.parts {
		if lb.parts[i].on {
			return true
		}
	}
	return false
}

// build rebuilds the merged text from the sections, with their line count and the largest of
// their sizes (the client's default counted as 1).
func (lb *debugLabel) build() {
	b, lines, scale, last := lb.text[:0], 0, float32(0), -1
	for i := range lb.parts {
		p := &lb.parts[i]
		if !p.on || lb.repeated(i) {
			continue
		}
		view := int(debugSecViews[i])
		if lines > 0 {
			b = append(b, '\n')
			if view != last {
				b = append(b, debugLabelSeparator+"\n"...)
				lines++
			}
		}
		b = append(b, p.text...)
		lines += max(p.lines, 1)
		s := p.scale
		if s <= 0 {
			s = 1
		}
		scale = max(scale, s)
		last = view
	}
	lb.text, lb.lines, lb.scale = b, lines, scale
}

// repeated reports whether section i has the same text as a set section before it, so it is
// shown once.
func (lb *debugLabel) repeated(i int) bool {
	for j := range i {
		if lb.parts[j].on && lb.parts[j].text == lb.parts[i].text {
			return true
		}
	}
	return false
}

// at is where the label goes for a player whose eyes are at eyes, from its built text.
func (lb *debugLabel) at(eyes mgl32.Vec3) mgl32.Vec3 {
	lift := float32(lb.lines) * pathTextLine * lb.scale / 2
	if lb.key.e != nil {
		return mgl32.Vec3{lb.base[0], lb.base[1] + pathTextAbove + lift, lb.base[2]}
	}
	pos := lb.key.pos
	for i := range lb.parts {
		if lb.parts[i].on && debugSecPanel[i] {
			return panelAt(pos, eyes, lb.lines, lb.scale)
		}
	}
	return mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 1 + redstoneLabelAbove + lift, float32(pos[2]) + 0.5}
}
