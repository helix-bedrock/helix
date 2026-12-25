// Package view is Helix's own debug drawing in the world, reached through -testcmds' /debug:
// done on the server with the client's debug shapes (PrimitiveShapes), so any client sees it.
// Each player has one Manager that owns every view; a view is off until turned on, and a player
// who never turns one on costs one nil check a tick. The views here ask a Server and draw for a
// Viewer; those that read mobs and the spawner are made in actor/player and handed to New.
//
// API: internal (Helix's own debug drawing).
//
// The manager keeps the client from lagging, the same way for every view:
//   - each view has a range (Info.DefaultRange unless set, clamped to MaxRange);
//   - each view refreshes every Info.Interval ticks: moving things every tick,
//     slow things less often;
//   - a view sends only the shapes of things that changed, and takes away the shapes of
//     things that left its range;
//   - at most maxLive shapes are on the client at once, over all views, and at most
//     sendPerTick are sent a tick. Things are taken nearest first: those past the live
//     cap are not shown, and changes past the send cap wait for the next tick (the view then
//     refreshes again on the next tick, whatever its interval).
//   - text two views put on the same entity or block is one merged label (labels.go),
//     sent after the views' refreshes under the same limits.
package view

import (
	"cmp"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

const (
	// maxLive is how many debug shapes, over all views, a player's client has at most.
	// The client draws each one every frame; 1500 keeps a weak client smooth.
	maxLive = 1500
	// sendPerTick is how many debug shapes (new, changed or taken away for a changed
	// thing) a player is sent at most each tick, so a burst never floods the connection.
	sendPerTick = 250
	// shapeShift places each view's debug shape IDs: view i uses the IDs from
	// (i+1)<<shapeShift on, so views never share an ID and no other sender's shapes
	// are near them.
	shapeShift = 40
)

// The groups of views in the debug menu (Info.Category).
const (
	// CategoryEntities is the views of mobs and other entities.
	CategoryEntities = "Entities"
	// CategoryWorld is the views of chunks, regions, light and blocks.
	CategoryWorld = "World"
	// CategoryRedstone is the views of circuits.
	CategoryRedstone = "Redstone"
)

// What the range of a view counts (Info.Unit).
const (
	// UnitBlocks is a range in blocks.
	UnitBlocks = "blocks"
	// UnitChunks is a range in chunks.
	UnitChunks = "chunks"
)

// The names of the views made outside the manager that others ask for by name.
const (
	// MobInfoName is the mob info view's name in Views.
	MobInfoName = "mobinfo"
	// SpawnsName is the spawns view's name in Views.
	SpawnsName = "spawns"
)

// Info describes one debug view.
type Info struct {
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
	// Unit is what the range counts: UnitBlocks or UnitChunks.
	Unit string
	// Interval is how many ticks pass between the view's refreshes (1 is every tick).
	Interval uint64
	// OnChunk also refreshes the view at once when the player moves into another chunk or
	// sub-chunk.
	OnChunk bool
}

// viewCount is how many debug views there are; their order is Views'.
const viewCount = 11

// Views lists every debug view, in the order /debug shows them. Runs: anywhere.
func Views() []Info {
	return []Info{
		{Name: "hitboxes", Title: "Hitboxes", Category: CategoryEntities, Icon: "textures/items/spyglass", Description: "entity boxes, eye heights and look lines", DefaultRange: 16, MaxRange: 64, Unit: UnitBlocks, Interval: 1},
		{Name: "paths", Title: "Paths & goals", Category: CategoryEntities, Icon: "textures/items/compass_item", Description: "mob paths and goals", DefaultRange: 16, MaxRange: 64, Unit: UnitBlocks, Interval: 1},
		{Name: MobInfoName, Title: "Mob info", Category: CategoryEntities, Icon: "textures/items/name_tag", Description: "a panel of live state over the mob you look at, by tab", DefaultRange: 16, MaxRange: 32, Unit: UnitBlocks, Interval: 4},
		{Name: "chunks", Title: "Chunk borders", Category: CategoryWorld, Icon: "textures/items/map_filled", Description: "chunk borders, sub-chunks, region borders, compass", DefaultRange: 2, MaxRange: 8, Unit: UnitChunks, Interval: 10, OnChunk: true},
		{Name: redstoneName, Title: "Redstone", Category: CategoryRedstone, Icon: "textures/items/redstone_dust", Description: "power levels, scheduled ticks and moving blocks", DefaultRange: 8, MaxRange: 24, Unit: UnitBlocks, Interval: 2},
		{Name: "chunkinfo", Title: "Chunk info", Category: CategoryWorld, Icon: "textures/items/book_normal", Description: "chunk data and the state of nearby chunks", DefaultRange: 2, MaxRange: 6, Unit: UnitChunks, Interval: 10, OnChunk: true},
		{Name: lightName, Title: "Light levels", Category: CategoryWorld, Icon: "textures/blocks/torch_on", Description: "the light on every surface a mob could stand on, by mode", DefaultRange: 8, MaxRange: 24, Unit: UnitBlocks, Interval: 10},
		{Name: SpawnsName, Title: "Spawn tracking", Category: CategoryWorld, Icon: "textures/items/egg", Description: "the natural spawner's spawns and refused attempts, with reasons", DefaultRange: 2, MaxRange: 6, Unit: UnitChunks, Interval: 5},
		{Name: redstoneTicksName, Title: "Redstone ticks", Category: CategoryRedstone, Icon: "textures/items/repeater", Description: "the order circuit parts changed in the last evaluation, by phase, and the ticks waiting on circuit blocks", DefaultRange: 8, MaxRange: 24, Unit: UnitBlocks, Interval: 1},
		{Name: blockInfoName, Title: "Block info", Category: CategoryWorld, Icon: "textures/blocks/command_block", Description: "a panel beside the block you look at: states, layers, light, waiting ticks and a summary of its block entity", DefaultRange: 8, MaxRange: 32, Unit: UnitBlocks, Interval: 4},
		{Name: regionsName, Title: "Regions", Category: CategoryWorld, Icon: "textures/items/clock_item", Description: "the border of your region and its size, TPS and tick time by part of the tick", DefaultRange: 4, MaxRange: 8, Unit: UnitChunks, Interval: 20, OnChunk: true},
	}
}

// View is one debug view: what it shows for each thing near the player. The manager
// gathers the things, sorts them nearest first and walks them with prepare and send, so the
// shared limits apply to every view the same way.
type View interface {
	// gather appends the things the view may show within radius blocks of at.
	Gather(m *Manager, r *world.Region, at mgl32.Vec3, radius float32, dst []Thing) []Thing
	// prepare reads what the view would show for t into the view's scratch, and reports how
	// many shapes it would have on the client (cost), whether they differ from what was
	// sent (changed), and false when the view shows nothing for t.
	Prepare(t *Thing) (cost int, changed, ok bool)
	// keep marks the thing prepare just read as still shown in this refresh, unchanged.
	Keep(tick uint64)
	// send appends the shapes that changed for the thing prepare just read, marking it shown
	// in this refresh.
	Send(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape
	// sweep appends the removal of every thing not shown in the refresh of tick, and forgets
	// it.
	Sweep(tick uint64, dst []protocol.PrimitiveShape) []protocol.PrimitiveShape
	// clear appends the removal of everything shown and forgets it.
	Clear(dst []protocol.PrimitiveShape) []protocol.PrimitiveShape
	// live is how many shapes of the view the client has.
	Live() int
}

// eager is a view that can tell, cheaply, that what it shows changed before its
// interval is up, so it refreshes at once.
type eager interface {
	// eager reports that the view should refresh now.
	eager(r *world.Region) bool
}

// eagerNow reports whether v is a eager that wants a refresh now.
func eagerNow(v View, r *world.Region) bool {
	e, ok := v.(eager)
	return ok && e.eager(r)
}

// Thing is one thing a view may show: an entity, or one shape of a shape set
// (shapes.go).
type Thing struct {
	// e is the entity, nil for a shape.
	Entity *world.Entity
	// i is the shape's index in its set's wanted shapes.
	i int
	// dist is how far it is from the player, squared, in blocks².
	dist float32
}

// slot is one view and its setting.
type slot struct {
	// view is the view.
	view View
	// info is the view's Info.
	info Info
	// radius is the view's range in blocks; 0 is off.
	radius float32
	// due is the manager tick of the view's next refresh.
	due uint64
	// index is the slot's place in Views' order, as labels counts sections by.
	index int
}

// Manager is a player's debug view manager, made the first time a view is turned on.
type Manager struct {
	// slots are the views, in Views' order.
	slots [viewCount]slot
	// on is how many views are on.
	on int
	// region is the region the shown shapes were made in; a new one clears them.
	region *world.Region
	// tick counts the manager's ticks while a view is on.
	tick uint64
	// who is the player the views draw for, set each tick; no view shows its entity.
	who Viewer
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
	// manager's own views; the others are handed to it (MobViews).
	chunks        chunkView
	chunkInfo     chunkInfoView
	redstone      redstoneView
	light         lightView
	redstoneTicks redstoneTicksView
	blockInfo     blockInfoView
	regions       regionView
	// labels are the merged text labels the views put on entities and blocks.
	labels labels
	// near, things and shapes are reused each tick.
	near   []*world.Entity
	things []Thing
	shapes []protocol.PrimitiveShape
}

// MobViews are the views that read mobs and the spawner, made outside the manager with
// their own shape IDs (ShapeBase).
type MobViews struct {
	// hitboxes, paths, mobInfo and spawns are the views of these names.
	Hitboxes, Paths, MobInfo, Spawns View
}

// The numbers of the views' shape IDs (ShapeBase), which stay a view's own.
const (
	ShapesHitboxes = iota + 1
	ShapesPaths
	shapesChunks
	shapesChunkInfo
	shapesRedstone
	ShapesMobInfo
	shapesLight
	ShapesSpawns
	shapesRedstoneTicks
	shapesBlockInfo
	shapesRegions
)

// ShapeBase is the first shape ID of the view with this number.
func ShapeBase(view uint64) uint64 { return view << shapeShift }

// New makes a manager with every view off, which sends through draw.
func New(mobs MobViews, draw func(shapes []protocol.PrimitiveShape)) *Manager {
	m := &Manager{draw: draw}
	m.chunks.Base = ShapeBase(shapesChunks)
	m.chunkInfo.Base = ShapeBase(shapesChunkInfo)
	m.redstone.Base = ShapeBase(shapesRedstone)
	m.light.Base = ShapeBase(shapesLight)
	m.redstoneTicks.Base = ShapeBase(shapesRedstoneTicks)
	m.blockInfo.Base = ShapeBase(shapesBlockInfo)
	m.regions.Base = ShapeBase(shapesRegions)
	m.labels.base = ShapeBase(labelSlot)
	views := [viewCount]View{mobs.Hitboxes, mobs.Paths, mobs.MobInfo, &m.chunks, &m.redstone, &m.chunkInfo, &m.light, mobs.Spawns, &m.redstoneTicks, &m.blockInfo, &m.regions}
	for i, info := range Views() {
		m.slots[i] = slot{view: views[i], info: info, index: i}
	}
	return m
}

// SetLabel puts b, of lines lines at scale, on key's label as section sec, for the refresh
// under way; base is the middle of the top of an entity's box, unused for a block.
func (m *Manager) SetLabel(key LabelKey, sec Section, b []byte, lines int, scale float32, base mgl32.Vec3) {
	m.labels.set(key, sec, b, lines, scale, base, m.tick)
}

// Tick is how many ticks the manager has run with a view on.
func (m *Manager) Tick() uint64 { return m.tick }

// Chunk is the chunk the player stands in.
func (m *Manager) Chunk() (x, z int32) { return m.chunk[0], m.chunk[1] }

// AnyOn reports whether a view is on.
func (m *Manager) AnyOn() bool { return m.on > 0 }

// RefreshSoon asks for the named view's refresh on the next tick.
func (m *Manager) RefreshSoon(name string) {
	if s := m.slot(name); s != nil {
		s.due = 0
	}
}

// slot finds the view by name, nil for an unknown one.
func (m *Manager) slot(name string) *slot {
	for i := range m.slots {
		if m.slots[i].info.Name == name {
			return &m.slots[i]
		}
	}
	return nil
}

// TurnOn turns the named view on within radius blocks (clamped to its MaxRange; 0 or less is
// its DefaultRange), and reports the range set, or false for an unknown view.
func (m *Manager) TurnOn(name string, radius float32) (float32, bool) {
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

// TurnOff turns the named view off for a player whose eyes are at eyes; false for an unknown
// view.
func (m *Manager) TurnOff(name string, eyes mgl32.Vec3) bool {
	s := m.slot(name)
	if s == nil {
		return false
	}
	m.stop(s, eyes)
	return true
}

// TurnAllOff turns every view off.
func (m *Manager) TurnAllOff(eyes mgl32.Vec3) {
	for i := range m.slots {
		m.stop(&m.slots[i], eyes)
	}
}

// RangeOf is the named view's range in blocks, 0 when it is off or unknown.
func (m *Manager) RangeOf(name string) float32 {
	if s := m.slot(name); s != nil {
		return s.radius
	}
	return 0
}

// stop turns the view off and sends the removal of its shapes; the labels it had text in are
// redrawn with the other views' text, or taken away.
func (m *Manager) stop(s *slot, eyes mgl32.Vec3) {
	if s.radius == 0 {
		return
	}
	s.radius = 0
	m.on--
	shapes := s.view.Clear(m.shapes[:0])
	m.labels.drop(s.index)
	// The labels left are redrawn at once, with a tick's worth of sends of their own: the
	// player expects the view's text to go when it turns off; the rest wait for the next tick.
	sends := sendPerTick
	shapes = m.labels.flush(shapes, eyes, &sends, maxLive-m.viewsLive())
	m.flush(shapes)
	if m.on == 0 {
		m.region = nil
	}
}

// flush sends shapes, if any, and keeps the buffer.
func (m *Manager) flush(shapes []protocol.PrimitiveShape) {
	if len(shapes) > 0 {
		// Sent at once: the packet is encoded before the buffer is used again.
		m.draw(shapes)
	}
	clear(shapes)
	m.shapes = shapes[:0]
}

// Step refreshes the views that are due for who and sends what changed. Runs: the player's
// region, each tick, after its mobs have thought.
func (m *Manager) Step(who Viewer) {
	r := who.Entity.Region()
	shapes := m.shapes[:0]
	if r != m.region {
		// A new region or dimension: what the client was sent belongs to the old one.
		for i := range m.slots {
			shapes = m.slots[i].view.Clear(shapes)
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
	m.sendLeft = sendPerTick
	at := who.Entity.Position()
	m.who = who
	feet := world.BlockAt(who.Feet)
	chunk, sub := [2]int32{int32(feet[0] >> 4), int32(feet[2] >> 4)}, int32(feet[1]>>4) //nolint:gosec // block coordinates fit int32 chunks
	m.moved = chunk != m.chunk || sub != m.sub
	m.chunk, m.sub = chunk, sub
	// The first view to spend the tick's sends turns round, so no view waits on another.
	first := int(m.tick % viewCount)
	for n := range viewCount {
		s := &m.slots[(first+n)%viewCount]
		if s.radius == 0 || m.tick < s.due && (!m.moved || !s.info.OnChunk) && !eagerNow(s.view, r) {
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
	shapes = m.labels.flush(shapes, at, &m.sendLeft, maxLive-m.viewsLive())
	m.flush(shapes)
}

// refresh walks the view's things nearest first, sending what changed within the limits,
// and takes away what it no longer shows. It reports whether changes were left for later.
func (m *Manager) refresh(s *slot, r *world.Region, at mgl32.Vec3, shapes []protocol.PrimitiveShape) ([]protocol.PrimitiveShape, bool) {
	v := s.view
	// The view may hold what the client has of it, less what the other views hold.
	allow := maxLive - m.liveTotal() + v.Live()
	m.things = v.Gather(m, r, at, s.radius, m.things[:0])
	slices.SortFunc(m.things, nearer)
	used, cut := 0, false
	for i := range m.things {
		cost, changed, ok := v.Prepare(&m.things[i])
		if !ok || used+cost > allow {
			// Not shown: the sweep takes it away if it was.
			continue
		}
		used += cost
		switch {
		case !changed:
			v.Keep(m.tick)
		case cut || cost > m.sendLeft:
			// Out of sends this tick: what the client has stays until the next refresh.
			cut = true
			v.Keep(m.tick)
		default:
			n := len(shapes)
			shapes = v.Send(m.tick, shapes)
			m.sendLeft -= len(shapes) - n
		}
	}
	clear(m.things)
	return v.Sweep(m.tick, shapes), cut
}

// liveTotal is how many debug shapes the client has over all views and labels.
func (m *Manager) liveTotal() int {
	return m.viewsLive() + m.labels.live()
}

// viewsLive is how many debug shapes the client has of the views' own, labels left out.
func (m *Manager) viewsLive() int {
	n := 0
	for i := range m.slots {
		n += m.slots[i].view.Live()
	}
	return n
}

// nearer orders debug things nearest first.
func nearer(a, b Thing) int { return cmp.Compare(a.dist, b.dist) }

// GatherEntities appends the entities other than the player's own within radius blocks of
// at, with their squared distance.
func (m *Manager) GatherEntities(r *world.Region, at mgl32.Vec3, radius float32, dst []Thing) []Thing {
	m.near = r.AppendEntitiesIn(m.near[:0], at[0]-radius, at[2]-radius, at[0]+radius, at[2]+radius)
	for _, e := range m.near {
		if e == m.who.Entity {
			continue
		}
		d := e.Position().Sub(at)
		if dist := d.Dot(d); dist <= radius*radius {
			dst = append(dst, Thing{Entity: e, dist: dist})
		}
	}
	clear(m.near)
	return dst
}

// Remove is the shape that takes the shape with the ID away: one sent with no type.
func Remove(id uint64) protocol.PrimitiveShape {
	return protocol.PrimitiveShape{NetworkID: id, ExtraShapeData: &protocol.LastShape{}}
}

// Server is what the debug views read of the server.
type Server interface {
	// Blocks are the block states.
	Blocks() *registry.Blocks
	// Shapes are the blocks' boxes.
	Shapes() shape.Shapes
	// Circuits are the questions the redstone views ask.
	Circuits() Circuits
	// LookBlock is the first block a look from from along dir meets within reach blocks, with
	// its state and distance; false for none.
	LookBlock(r *world.Region, from, dir mgl32.Vec3, reach float32) (cube.Pos, uint32, float32, bool)
	// Rain and Thunder are how strong the weather is, 0 to 1.
	Rain(r *world.Region) float32
	Thunder(r *world.Region) float32
	// SkyDarken is how many levels of sky light the time and weather take.
	SkyDarken(r *world.Region) int32
	// BiomeName is the biome at pos; false when it is not loaded.
	BiomeName(r *world.Region, pos cube.Pos) (string, bool)
	// MeanTPS is the mean ticks per second over every region.
	MeanTPS() float64
	// TickTimes are the tick times of every region.
	TickTimes() world.TickTimeStats
}

// Circuits is what the redstone views ask the circuits; a nil one is not answered.
type Circuits struct {
	// IsComponent reports whether a block state is one redstone deals with, for the
	// redstone debug view. Nil means none is.
	IsComponent func(block uint32) bool
	// Signal is the strength of the circuit part at pos, -1 for none: what an armour
	// stand takes its pose from.
	Signal func(r *world.Region, pos cube.Pos) int32
	// Links calls in for each circuit part feeding the one at pos and out for each it
	// feeds, false when pos has none (circuit.Ticker.Links), for the redstone debug view.
	// Nil means no links are shown.
	Links func(r *world.Region, pos cube.Pos, in, out circuit.LinkFn) bool
	// Changes gives the circuit parts of r that changed in its last evaluation, in order,
	// with a count of the evaluations recorded and the region tick of that one
	// (circuit.Ticker.Changes), for the redstone ticks debug view. Nil means none is shown.
	Changes func(r *world.Region) (changes []circuit.PartChange, round uint64, tick int64)
}

// Viewer is the player the views draw for, as it stands this tick.
type Viewer struct {
	// server answers what the views ask.
	Server Server
	// entity is the player's entity, viewer what the region sends it.
	Entity *world.Entity
	Viewer *world.Viewer
	// feet is where the player stands.
	Feet mgl32.Vec3
}
