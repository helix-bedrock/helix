package player

import (
	"cmp"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// Debug views (Helix's own debug system, reached through -testcmds' /debug): world debug
// drawing done on the server with the client's debug shapes (PrimitiveShapes), so any client
// sees it. Each player has one manager that owns
// every view; a view is off until turned on, and a player who never turns one on costs one
// nil check a tick.
//
// The manager keeps the client from lagging, the same way for every view:
//   - each view has a range (DebugViewInfo.DefaultRange unless set, clamped to MaxRange);
//   - each view refreshes every DebugViewInfo.Interval ticks: moving things every tick,
//     slow things less often;
//   - a view sends only the shapes of things that changed, and takes away the shapes of
//     things that left its range;
//   - at most debugMaxLive shapes are on the client at once, over all views, and at most
//     debugSendPerTick are sent a tick. Things are taken nearest first: those past the live
//     cap are not shown, and changes past the send cap wait for the next tick (the view then
//     refreshes again on the next tick, whatever its interval).
//   - text two views put on the same entity or block is one merged label (debug_labels.go),
//     sent after the views' refreshes under the same limits.

const (
	// debugMaxLive is how many debug shapes, over all views, a player's client has at most.
	// The client draws each one every frame; 1500 keeps a weak client smooth.
	debugMaxLive = 1500
	// debugSendPerTick is how many debug shapes (new, changed or taken away for a changed
	// thing) a player is sent at most each tick, so a burst never floods the connection.
	debugSendPerTick = 250
	// debugShapeShift places each view's debug shape IDs: view i uses the IDs from
	// (i+1)<<debugShapeShift on, so views never share an ID and no other sender's shapes
	// are near them.
	debugShapeShift = 40
)

// The groups of views in the debug menu (DebugViewInfo.Category).
const (
	// DebugCategoryEntities is the views of mobs and other entities.
	DebugCategoryEntities = "Entities"
	// DebugCategoryWorld is the views of chunks, regions, light and blocks.
	DebugCategoryWorld = "World"
	// DebugCategoryRedstone is the views of circuits.
	DebugCategoryRedstone = "Redstone"
)

// What the range of a view counts (DebugViewInfo.Unit).
const (
	// DebugUnitBlocks is a range in blocks.
	DebugUnitBlocks = "blocks"
	// DebugUnitChunks is a range in chunks.
	DebugUnitChunks = "chunks"
)

// DebugViewInfo describes one debug view.
type DebugViewInfo struct {
	// Name is what /debug calls the view, such as "hitboxes".
	Name string
	// Title is the view's name in the debug menu, such as "Hitboxes".
	Title string
	// Category groups views in the debug menu: a DebugCategory constant.
	Category string
	// Icon is the vanilla texture on the view's menu button, such as
	// "textures/items/compass_item"; empty for none.
	Icon string
	// Description says what the view draws, in a few words.
	Description string
	// DefaultRange is the range, in Unit, the view is turned on with when none is given;
	// MaxRange the largest range it takes.
	DefaultRange, MaxRange float32
	// Unit is what the range counts: DebugUnitBlocks or DebugUnitChunks.
	Unit string
	// Interval is how many ticks pass between the view's refreshes (1 is every tick).
	Interval uint64
	// OnChunk also refreshes the view at once when the player moves into another chunk or
	// sub-chunk.
	OnChunk bool
}

// debugViewCount is how many debug views there are; their order is DebugViews'.
const debugViewCount = 11

// DebugViews lists every debug view, in the order /debug shows them. Runs: anywhere.
func DebugViews() []DebugViewInfo {
	return []DebugViewInfo{
		{Name: "hitboxes", Title: "Hitboxes", Category: DebugCategoryEntities, Icon: "textures/items/spyglass", Description: "entity boxes, eye heights and look lines", DefaultRange: 16, MaxRange: 64, Unit: DebugUnitBlocks, Interval: 1},
		{Name: "paths", Title: "Paths & goals", Category: DebugCategoryEntities, Icon: "textures/items/compass_item", Description: "mob paths and goals", DefaultRange: 16, MaxRange: 64, Unit: DebugUnitBlocks, Interval: 1},
		{Name: mobInfoName, Title: "Mob info", Category: DebugCategoryEntities, Icon: "textures/items/name_tag", Description: "a panel of live state over the mob you look at, by tab", DefaultRange: 16, MaxRange: 32, Unit: DebugUnitBlocks, Interval: 4},
		{Name: "chunks", Title: "Chunk borders", Category: DebugCategoryWorld, Icon: "textures/items/map_filled", Description: "chunk borders, sub-chunks, region borders, compass", DefaultRange: 2, MaxRange: 8, Unit: DebugUnitChunks, Interval: 10, OnChunk: true},
		{Name: redstoneName, Title: "Redstone", Category: DebugCategoryRedstone, Icon: "textures/items/redstone_dust", Description: "power levels, scheduled ticks and moving blocks", DefaultRange: 8, MaxRange: 24, Unit: DebugUnitBlocks, Interval: 2},
		{Name: "chunkinfo", Title: "Chunk info", Category: DebugCategoryWorld, Icon: "textures/items/book_normal", Description: "chunk data and the state of nearby chunks", DefaultRange: 2, MaxRange: 6, Unit: DebugUnitChunks, Interval: 10, OnChunk: true},
		{Name: lightName, Title: "Light levels", Category: DebugCategoryWorld, Icon: "textures/blocks/torch_on", Description: "the light on every surface a mob could stand on, by mode", DefaultRange: 8, MaxRange: 24, Unit: DebugUnitBlocks, Interval: 10},
		{Name: spawnsName, Title: "Spawn tracking", Category: DebugCategoryWorld, Icon: "textures/items/egg", Description: "the natural spawner's spawns and refused attempts, with reasons", DefaultRange: 2, MaxRange: 6, Unit: DebugUnitChunks, Interval: 5},
		{Name: redstoneTicksName, Title: "Redstone ticks", Category: DebugCategoryRedstone, Icon: "textures/items/repeater", Description: "the order circuit parts changed in the last evaluation, by phase, and the ticks waiting on circuit blocks", DefaultRange: 8, MaxRange: 24, Unit: DebugUnitBlocks, Interval: 1},
		{Name: blockInfoName, Title: "Block info", Category: DebugCategoryWorld, Icon: "textures/blocks/command_block", Description: "a panel beside the block you look at: states, layers, light, waiting ticks and a summary of its block entity", DefaultRange: 8, MaxRange: 32, Unit: DebugUnitBlocks, Interval: 4},
		{Name: regionsName, Title: "Regions", Category: DebugCategoryWorld, Icon: "textures/items/clock_item", Description: "the border of your region and its size, TPS and tick time by part of the tick", DefaultRange: 4, MaxRange: 8, Unit: DebugUnitChunks, Interval: 20, OnChunk: true},
	}
}

// debugView is one debug view: what it shows for each thing near the player. The manager
// gathers the things, sorts them nearest first and walks them with prepare and send, so the
// shared limits apply to every view the same way.
type debugView interface {
	// gather appends the things the view may show within radius blocks of at.
	gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing
	// prepare reads what the view would show for t into the view's scratch, and reports how
	// many shapes it would have on the client (cost), whether they differ from what was
	// sent (changed), and false when the view shows nothing for t.
	prepare(t *debugThing) (cost int, changed, ok bool)
	// keep marks the thing prepare just read as still shown in this refresh, unchanged.
	keep(tick uint64)
	// send appends the shapes that changed for the thing prepare just read, marking it shown
	// in this refresh.
	send(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape
	// sweep appends the removal of every thing not shown in the refresh of tick, and forgets
	// it.
	sweep(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape
	// clear appends the removal of everything shown and forgets it.
	clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape
	// live is how many shapes of the view the client has.
	live() int
}

// debugEager is a view that can tell, cheaply, that what it shows changed before its
// interval is up, so it refreshes at once.
type debugEager interface {
	// eager reports that the view should refresh now.
	eager(r *world.Region) bool
}

// debugEagerNow reports whether v is a debugEager that wants a refresh now.
func debugEagerNow(v debugView, r *world.Region) bool {
	e, ok := v.(debugEager)
	return ok && e.eager(r)
}

// debugThing is one thing a view may show: an entity, or one shape of a shape set
// (debug_shapes.go).
type debugThing struct {
	// e is the entity, nil for a shape.
	e *world.Entity
	// i is the shape's index in its set's wanted shapes.
	i int
	// dist is how far it is from the player, squared, in blocks².
	dist float32
}

// debugSlot is one view and its setting.
type debugSlot struct {
	// view is the view.
	view debugView
	// info is the view's DebugViewInfo.
	info DebugViewInfo
	// radius is the view's range in blocks; 0 is off.
	radius float32
	// due is the manager tick of the view's next refresh.
	due uint64
	// index is the slot's place in DebugViews' order, as debugLabels counts sections by.
	index int
}

// debugViews is a player's debug view manager, made the first time a view is turned on.
type debugViews struct {
	// slots are the views, in DebugViews' order.
	slots [debugViewCount]debugSlot
	// on is how many views are on.
	on int
	// region is the region the shown shapes were made in; a new one clears them.
	region *world.Region
	// tick counts the manager's ticks while a view is on.
	tick uint64
	// who is the player the views draw for, set each tick; no view shows its entity.
	who debugViewer
	// draw sends shapes to the player at once; the slice is used again after it.
	draw func(shapes []protocol.PrimitiveShape)
	// chunk and sub are the chunk and sub-chunk the player stood in last tick, for the
	// views refreshed on a chunk change; moved says they changed this tick.
	chunk [2]int32
	sub   int32
	moved bool
	// sendLeft is how many shapes may still be sent this tick.
	sendLeft int
	// chunks, chunkInfo, redstone, light, redstoneTicks, blockInfo and regions are the
	// manager's own views; the others are handed to it (debugMobViews).
	chunks        chunkView
	chunkInfo     chunkInfoView
	redstone      redstoneView
	light         lightView
	redstoneTicks redstoneTicksView
	blockInfo     blockInfoView
	regions       regionView
	// labels are the merged text labels the views put on entities and blocks.
	labels debugLabels
	// near, things and shapes are reused each tick.
	near   []*world.Entity
	things []debugThing
	shapes []protocol.PrimitiveShape
}

// debugMobViews are the views that read mobs and the spawner, made outside the manager with
// their own shape IDs (debugShapeBase).
type debugMobViews struct {
	// hitboxes, paths, mobInfo and spawns are the views of these names.
	hitboxes, paths, mobInfo, spawns debugView
}

// The numbers of the views' shape IDs (debugShapeBase), which stay a view's own.
const (
	debugShapesHitboxes = iota + 1
	debugShapesPaths
	debugShapesChunks
	debugShapesChunkInfo
	debugShapesRedstone
	debugShapesMobInfo
	debugShapesLight
	debugShapesSpawns
	debugShapesRedstoneTicks
	debugShapesBlockInfo
	debugShapesRegions
)

// debugShapeBase is the first shape ID of the view with this number.
func debugShapeBase(view uint64) uint64 { return view << debugShapeShift }

// newDebugViews makes a manager with every view off, which sends through draw.
func newDebugViews(mobs debugMobViews, draw func(shapes []protocol.PrimitiveShape)) *debugViews {
	m := &debugViews{draw: draw}
	m.chunks.base = debugShapeBase(debugShapesChunks)
	m.chunkInfo.base = debugShapeBase(debugShapesChunkInfo)
	m.redstone.base = debugShapeBase(debugShapesRedstone)
	m.light.base = debugShapeBase(debugShapesLight)
	m.redstoneTicks.base = debugShapeBase(debugShapesRedstoneTicks)
	m.blockInfo.base = debugShapeBase(debugShapesBlockInfo)
	m.regions.base = debugShapeBase(debugShapesRegions)
	m.labels.base = debugShapeBase(debugLabelSlot)
	views := [debugViewCount]debugView{mobs.hitboxes, mobs.paths, mobs.mobInfo, &m.chunks, &m.redstone, &m.chunkInfo, &m.light, mobs.spawns, &m.redstoneTicks, &m.blockInfo, &m.regions}
	for i, info := range DebugViews() {
		m.slots[i] = debugSlot{view: views[i], info: info, index: i}
	}
	return m
}

// refreshSoon asks for the named view's refresh on the next tick.
func (m *debugViews) refreshSoon(name string) {
	if s := m.slot(name); s != nil {
		s.due = 0
	}
}

// slot finds the view by name, nil for an unknown one.
func (m *debugViews) slot(name string) *debugSlot {
	for i := range m.slots {
		if m.slots[i].info.Name == name {
			return &m.slots[i]
		}
	}
	return nil
}

// turnOn turns the named view on within radius blocks (clamped to its MaxRange; 0 or less is
// its DefaultRange), and reports the range set, or false for an unknown view.
func (m *debugViews) turnOn(name string, radius float32) (float32, bool) {
	s := m.slot(name)
	if s == nil {
		return 0, false
	}
	if radius <= 0 {
		radius = s.info.DefaultRange
	}
	radius = min(radius, s.info.MaxRange)
	if s.radius == 0 {
		m.on++
	}
	s.radius, s.due = radius, 0
	return radius, true
}

// turnOff turns the named view off for a player whose eyes are at eyes; false for an unknown
// view.
func (m *debugViews) turnOff(name string, eyes mgl32.Vec3) bool {
	s := m.slot(name)
	if s == nil {
		return false
	}
	m.stop(s, eyes)
	return true
}

// turnAllOff turns every view off.
func (m *debugViews) turnAllOff(eyes mgl32.Vec3) {
	for i := range m.slots {
		m.stop(&m.slots[i], eyes)
	}
}

// rangeOf is the named view's range in blocks, 0 when it is off or unknown.
func (m *debugViews) rangeOf(name string) float32 {
	if s := m.slot(name); s != nil {
		return s.radius
	}
	return 0
}

// stop turns the view off and sends the removal of its shapes; the labels it had text in are
// redrawn with the other views' text, or taken away.
func (m *debugViews) stop(s *debugSlot, eyes mgl32.Vec3) {
	if s.radius == 0 {
		return
	}
	s.radius = 0
	m.on--
	shapes := s.view.clear(m.shapes[:0])
	m.labels.drop(s.index)
	// The labels left are redrawn at once, with a tick's worth of sends of their own: the
	// player expects the view's text to go when it turns off; the rest wait for the next tick.
	sends := debugSendPerTick
	shapes = m.labels.flush(shapes, eyes, &sends, debugMaxLive-m.viewsLive())
	m.flush(shapes)
	if m.on == 0 {
		m.region = nil
	}
}

// flush sends shapes, if any, and keeps the buffer.
func (m *debugViews) flush(shapes []protocol.PrimitiveShape) {
	if len(shapes) > 0 {
		// Sent at once: the packet is encoded before the buffer is used again.
		m.draw(shapes)
	}
	clear(shapes)
	m.shapes = shapes[:0]
}

// step refreshes the views that are due for who and sends what changed. Runs: the player's
// region, each tick, after its mobs have thought.
func (m *debugViews) step(who debugViewer) {
	r := who.entity.Region()
	shapes := m.shapes[:0]
	if r != m.region {
		// A new region or dimension: what the client was sent belongs to the old one.
		for i := range m.slots {
			shapes = m.slots[i].view.clear(shapes)
			m.slots[i].due = 0
		}
		shapes = m.labels.clear(shapes)
		m.region = r
	}
	if r == nil {
		m.flush(shapes)
		return
	}
	m.tick++
	m.sendLeft = debugSendPerTick
	at := who.entity.Position()
	m.who = who
	feet := world.BlockAt(who.feet)
	chunk, sub := [2]int32{int32(feet[0] >> 4), int32(feet[2] >> 4)}, int32(feet[1]>>4) //nolint:gosec // block coordinates fit int32 chunks
	m.moved = chunk != m.chunk || sub != m.sub
	m.chunk, m.sub = chunk, sub
	// The first view to spend the tick's sends turns round, so no view waits on another.
	first := int(m.tick % debugViewCount)
	for n := range debugViewCount {
		s := &m.slots[(first+n)%debugViewCount]
		if s.radius == 0 || m.tick < s.due && (!m.moved || !s.info.OnChunk) && !debugEagerNow(s.view, r) {
			continue
		}
		var cut bool
		shapes, cut = m.refresh(s, r, at, shapes)
		m.labels.sweep(s.index, m.tick)
		s.due = m.tick + max(s.info.Interval, 1)
		if cut {
			s.due = m.tick + 1
		}
	}
	shapes = m.labels.flush(shapes, at, &m.sendLeft, debugMaxLive-m.viewsLive())
	m.flush(shapes)
}

// refresh walks the view's things nearest first, sending what changed within the limits,
// and takes away what it no longer shows. It reports whether changes were left for later.
func (m *debugViews) refresh(s *debugSlot, r *world.Region, at mgl32.Vec3, shapes []protocol.PrimitiveShape) ([]protocol.PrimitiveShape, bool) {
	v := s.view
	// The view may hold what the client has of it, less what the other views hold.
	allow := debugMaxLive - m.liveTotal() + v.live()
	m.things = v.gather(m, r, at, s.radius, m.things[:0])
	slices.SortFunc(m.things, debugNearer)
	used, cut := 0, false
	for i := range m.things {
		cost, changed, ok := v.prepare(&m.things[i])
		if !ok || used+cost > allow {
			// Not shown: the sweep takes it away if it was.
			continue
		}
		used += cost
		switch {
		case !changed:
			v.keep(m.tick)
		case cut || cost > m.sendLeft:
			// Out of sends this tick: what the client has stays until the next refresh.
			cut = true
			v.keep(m.tick)
		default:
			n := len(shapes)
			shapes = v.send(m.tick, shapes)
			m.sendLeft -= len(shapes) - n
		}
	}
	clear(m.things)
	return v.sweep(m.tick, shapes), cut
}

// liveTotal is how many debug shapes the client has over all views and labels.
func (m *debugViews) liveTotal() int {
	return m.viewsLive() + m.labels.live()
}

// viewsLive is how many debug shapes the client has of the views' own, labels left out.
func (m *debugViews) viewsLive() int {
	n := 0
	for i := range m.slots {
		n += m.slots[i].view.live()
	}
	return n
}

// debugNearer orders debug things nearest first.
func debugNearer(a, b debugThing) int { return cmp.Compare(a.dist, b.dist) }

// gatherEntities appends the entities other than the player's own within radius blocks of
// at, with their squared distance.
func (m *debugViews) gatherEntities(r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	m.near = r.AppendEntitiesIn(m.near[:0], at[0]-radius, at[2]-radius, at[0]+radius, at[2]+radius)
	for _, e := range m.near {
		if e == m.who.entity {
			continue
		}
		d := e.Position().Sub(at)
		if dist := d.Dot(d); dist <= radius*radius {
			dst = append(dst, debugThing{e: e, dist: dist})
		}
	}
	clear(m.near)
	return dst
}

// debugRemove is the shape that takes the shape with the ID away: one sent with no type.
func debugRemove(id uint64) protocol.PrimitiveShape {
	return protocol.PrimitiveShape{NetworkID: id, ExtraShapeData: &protocol.LastShape{}}
}
