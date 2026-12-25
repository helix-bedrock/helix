package player

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Block info view (the "blockinfo" debug view, debug_view.go, on a debug shape set): the block
// the player looks at within the view's range gets a white outline and a panel beside it
// (the first section of the block's merged label, debug_labels.go, placed by panelAt, so the
// redstone links panel and other text on the block join it) with what the server holds: its
// name and position, every state with its value, the block on the second layer (the water of
// a waterlogged block) with its states, the sky and block light in the block and in the one
// above, each block tick waiting there with the ticks left, and a summary of its block
// entity's saved data: the top-level keys with short values.
//
// The summary never lists what a container holds: lists are counted, items are counted
// (stacks and total count), nested compounds show only how many keys they have, and strings
// are cut short. A chest packed with items so large they would break a client sends a count,
// never the items (Helix's own rule).
//
// The name, states and layers are put into text only when the block looked at changes, and
// the block entity's save is read once a second; a refresh otherwise reads two blocks, the
// light and the waiting ticks.

const (
	// blockInfoName is the block info view's name in DebugViews.
	blockInfoName = "blockinfo"
	// blockInfoEntityTicks is how many manager ticks pass between reads of the looked-at
	// block entity's save.
	blockInfoEntityTicks = 20
	// blockInfoKeyMax is how many of a block entity's top-level keys the panel lists; the
	// rest are counted in a "+N more" line.
	blockInfoKeyMax = 12
	// blockInfoStateMax is how many states of a block the panel lists per layer; the rest
	// are counted in a "+N more" line.
	blockInfoStateMax = 12
	// blockInfoStringMax is how many bytes of a saved string the panel shows.
	blockInfoStringMax = 24
	// blockInfoTickMax is how many waiting ticks the panel lists.
	blockInfoTickMax = 4
)

// Shape tags of the block info view (debugKey.tag).
const (
	// blockInfoTagOutline is the looked-at block's outline. The panel is a section of the
	// block's merged label (debug_labels.go), not a shape of its own.
	blockInfoTagOutline uint8 = iota + 1
)

// blockInfoTick is one block tick waiting on the looked-at block.
type blockInfoTick struct {
	// block is the block state the tick is for.
	block uint32
	// left is how many ticks from now it runs.
	left int64
}

// blockInfoView is the block info debug view of one player.
type blockInfoView struct {
	debugShapeSet
	// text is reused to build the panel.
	text []byte
	// has says static describes the block at pos, whose two layers are b0 and b1.
	has    bool
	pos    cube.Pos
	b0, b1 uint32
	// static is the part of the panel that changes only with the block: header, states and
	// second layer; staticLines its line count.
	static      []byte
	staticLines int
	// entity is the block entity's summary (empty for none), entityLines its line count and
	// entityDue the manager tick it is read again at.
	entity      []byte
	entityLines int
	entityDue   uint64
	// keys is reused to sort map keys.
	keys []string
	// ticks are the looked-at block's waiting ticks, filled by tickAt.
	ticks []blockInfoTick
}

// clear takes away every shape shown and forgets the block described.
func (v *blockInfoView) clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape {
	v.has = false
	return v.debugShapeSet.clear(dst)
}

// blockInfoLook is the block the player looks at within reach blocks: the one lookBlock
// meets (collision boxes, else selection boxes), else the first block along the look that is
// not air, which is how a liquid is looked at.
func blockInfoLook(p *debugViewer, r *world.Region, reach float32) (cube.Pos, bool) {
	from, dir := p.entity.Position(), p.entity.Rotation().Direction()
	if pos, _, _, ok := p.server.LookBlock(r, from, dir, reach); ok {
		return pos, true
	}
	ray := newBlockRay(from, dir, reach)
	air := p.server.Blocks().Air()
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
			return pos, true
		}
	}
}

// gather wants the outline and panel of the block the player looks at within radius blocks.
func (v *blockInfoView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.reset()
	p := &m.who
	pos, ok := blockInfoLook(p, r, radius)
	if !ok {
		v.has = false
		return dst
	}
	blocks := p.server.Blocks()
	b0, _ := r.Block(pos, 0)
	b1, ok := r.Block(pos, 1)
	if !ok {
		b1 = blocks.Air()
	}
	if !v.has || pos != v.pos || b0 != v.b0 || b1 != v.b1 {
		v.has, v.pos, v.b0, v.b1, v.entityDue = true, pos, b0, b1, 0
		v.static, v.staticLines = v.static[:0], 1
		v.static = append(append(v.static, "§e"...), blocks.Name(b0)...)
		v.static = append(append(append(v.static, " §f("...), posText(pos)...), ')')
		v.static, v.staticLines = v.appendStates(v.static, v.staticLines, blocks.States(b0))
		if b1 != blocks.Air() {
			v.static = append(append(v.static, "\n§bLayer 1: §f"...), blocks.Name(b1)...)
			v.staticLines++
			v.static, v.staticLines = v.appendStates(v.static, v.staticLines, blocks.States(b1))
		}
	}
	if m.tick >= v.entityDue {
		v.entityDue = m.tick + blockInfoEntityTicks
		v.entity, v.entityLines = v.entity[:0], 0
		if be, ok := r.BlockEntity(pos); ok {
			v.entity, v.entityLines = v.appendSaved(v.entity, be.SaveData(pos))
		}
	}
	v.text = append(v.text[:0], v.static...)
	b, lines := v.text, v.staticLines
	b, lines = appendBlockInfoLight(b, lines, "\n§7Light: ", r, pos)
	b, lines = appendBlockInfoLight(b, lines, "\n§7Light above: ", r, pos.Add(cube.Pos{0, 1, 0}))
	v.ticks = v.ticks[:0]
	r.EachTickIn(pos, pos, v.tickAt)
	for i, t := range v.ticks {
		if i == blockInfoTickMax {
			b = append(b, "\n§7+"...)
			b = strconv.AppendInt(b, int64(len(v.ticks)-i), 10)
			b = append(b, " more ticks"...)
			lines++
			break
		}
		b = append(b, "\n§bTick in "...)
		b = strconv.AppendInt(b, t.left, 10)
		b = append(b, " t"...)
		if t.block != b0 {
			// A tick for the other layer's block, or for a block that was here before.
			b = append(append(append(b, " §7("...), goalTitle(blocks.Name(t.block))...), ')')
		}
		lines++
	}
	if len(v.ticks) == 0 {
		b = append(b, "\n§7No tick waiting"...)
		lines++
	}
	b, lines = append(b, v.entity...), lines+v.entityLines
	v.text = b
	// The panel is the first section of the block's merged label (debug_labels.go).
	m.labels.set(debugBlockLabel(pos), debugSecBlockInfo, b, lines, redstonePanelScale, mgl32.Vec3{}, m.tick)
	return v.add(debugKey{tag: blockInfoTagOutline}, debugShape{kind: protocol.PrimitiveShapeBox, at: blockCentre(pos), size: mgl32.Vec3{redstoneOutline, redstoneOutline, redstoneOutline}, colour: hitboxColour}, at, dst)
}

// tickAt records a tick waiting on the looked-at block.
func (v *blockInfoView) tickAt(_ cube.Pos, block uint32, left int64) {
	v.ticks = append(v.ticks, blockInfoTick{block: block, left: left})
}

// appendBlockInfoLight appends a line with the sky and block light at pos under title, and
// reports the line count with it; nothing where the chunk is not loaded.
func appendBlockInfoLight(b []byte, lines int, title string, r *world.Region, pos cube.Pos) ([]byte, int) {
	sky, block, ok := r.Light(pos)
	if !ok {
		return b, lines
	}
	b = append(b, title...)
	b = append(b, "§fsky "...)
	b = strconv.AppendInt(b, int64(sky), 10)
	b = append(b, " §7block §f"...)
	b = strconv.AppendInt(b, int64(block), 10)
	return b, lines + 1
}

// sortedKeys is the keys of data in order, in the view's reused buffer.
func (v *blockInfoView) sortedKeys(data map[string]any) []string {
	v.keys = v.keys[:0]
	for k := range data {
		v.keys = append(v.keys, k)
	}
	slices.Sort(v.keys)
	return v.keys
}

// appendStates appends one line per state of a block, by name ("  facing_direction = 2"), at
// most blockInfoStateMax and a "+N more", and reports the line count with them.
func (v *blockInfoView) appendStates(b []byte, lines int, states map[string]any) ([]byte, int) {
	for i, k := range v.sortedKeys(states) {
		if i == blockInfoStateMax {
			b = append(b, "\n §7+"...)
			b = strconv.AppendInt(b, int64(len(states)-i), 10)
			b = append(b, " more"...)
			return b, lines + 1
		}
		b = append(append(append(b, "\n §7"...), k...), " §f= "...)
		b = appendSavedValue(b, states[k])
		lines++
	}
	return b, lines
}

// appendSaved appends the summary of a block entity's saved data: a header with its ID, then
// one line per top-level key in order (the position and ID left out), at most
// blockInfoKeyMax and a "+N more". It reports how many lines it added.
func (v *blockInfoView) appendSaved(b []byte, data map[string]any) ([]byte, int) {
	id, _ := data[nbtkey.ID].(string)
	b = append(append(b, "\n§dBlock entity: §f"...), id...)
	lines, shown := 1, 0
	keys := v.sortedKeys(data)
	keys = slices.DeleteFunc(keys, func(k string) bool { return k == nbtkey.ID || k == "x" || k == "y" || k == "z" })
	for _, k := range keys {
		if shown == blockInfoKeyMax {
			b = append(b, "\n §7+"...)
			b = strconv.AppendInt(b, int64(len(keys)-shown), 10)
			b = append(b, " more"...)
			return b, lines + 1
		}
		b = append(append(append(b, "\n §7"...), k...), "§f: "...)
		b = appendSavedValue(b, data[k])
		shown++
		lines++
	}
	return b, lines
}

// appendSavedValue appends a saved value in short: a number or a string cut at
// blockInfoStringMax bytes with its line breaks and § signs taken out; an item (a compound
// with a Count) as "item xN"; any other compound as "{N keys}"; a list of items as "N
// stacks, M items"; any other list or array as "[N]". Nothing inside a compound or list is
// ever shown.
func appendSavedValue(b []byte, v any) []byte {
	switch x := v.(type) {
	case nil:
		return append(b, "none"...)
	case string:
		return appendSavedString(b, x)
	case bool:
		return strconv.AppendBool(b, x)
	case uint8:
		return strconv.AppendInt(b, int64(x), 10)
	case int16:
		return strconv.AppendInt(b, int64(x), 10)
	case int32:
		return strconv.AppendInt(b, int64(x), 10)
	case int64:
		return strconv.AppendInt(b, x, 10)
	case float32:
		return strconv.AppendFloat(b, float64(x), 'g', 6, 32)
	case float64:
		return strconv.AppendFloat(b, x, 'g', 8, 64)
	case map[string]any:
		if n, ok := savedItemCount(x); ok {
			b = append(b, "item x"...)
			return strconv.AppendInt(b, n, 10)
		}
		b = append(b, '{')
		b = strconv.AppendInt(b, int64(len(x)), 10)
		return append(b, " keys}"...)
	case []map[string]any:
		return appendSavedItems(b, len(x), func(i int) any { return x[i] })
	case []any:
		return appendSavedItems(b, len(x), func(i int) any { return x[i] })
	}
	rv := reflect.ValueOf(v)
	if k := rv.Kind(); k == reflect.Slice || k == reflect.Array {
		b = append(b, '[')
		b = strconv.AppendInt(b, int64(rv.Len()), 10)
		return append(b, ']')
	}
	return appendSavedString(b, fmt.Sprint(v))
}

// appendSavedItems appends a list of n elements in short: "N stacks, M items" when every
// element is an item, "[N]" otherwise.
func appendSavedItems(b []byte, n int, at func(i int) any) []byte {
	total, items := int64(0), n > 0
	for i := 0; i < n && items; i++ {
		m, _ := at(i).(map[string]any)
		c, ok := savedItemCount(m)
		total, items = total+c, ok
	}
	if !items {
		b = append(b, '[')
		b = strconv.AppendInt(b, int64(n), 10)
		return append(b, ']')
	}
	b = strconv.AppendInt(b, int64(n), 10)
	b = append(b, " stacks, "...)
	b = strconv.AppendInt(b, total, 10)
	return append(b, " items"...)
}

// savedItemCount is the Count of a saved item, false for a compound that is not one.
func savedItemCount(m map[string]any) (int64, bool) {
	switch c := m[nbtkey.Count].(type) {
	case uint8:
		return int64(c), true
	case int16:
		return int64(c), true
	case int32:
		return int64(c), true
	}
	return 0, false
}

// appendSavedString appends s in quotes, cut at blockInfoStringMax bytes (on a character's
// start) with "..." after, line breaks as spaces and § signs dropped so a saved text cannot
// restyle or stretch the panel.
func appendSavedString(b []byte, s string) []byte {
	cut := len(s) > blockInfoStringMax
	if cut {
		n := blockInfoStringMax
		for n > 0 && s[n]&0xC0 == 0x80 {
			n--
		}
		s = s[:n]
	}
	b = append(b, '"')
	for _, r := range s {
		switch r {
		case '§':
		case '\n', '\r', '\t':
			b = append(b, ' ')
		default:
			b = utf8.AppendRune(b, r)
		}
	}
	if cut {
		b = append(b, "..."...)
	}
	return append(b, '"')
}
