package player

import (
	"fmt"
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Chunk views (debug_view.go), built on debug shape sets (debug_shapes.go):
//
//   - "chunks" draws chunk borders: the chunk the player stands in has its four corner
//     edges, a ring on its walls at each sub-chunk boundary near the player, a 2-block grid
//     on its walls through the player's sub-chunk and a compass label in the middle of each
//     wall; the chunks around within range have their corner edges, and where two chunks
//     belong to different Helix regions a wall is drawn between them.
//   - "chunkinfo" shows a text panel above the middle of the player's chunk (its position,
//     region, state, biome, height, entity counts and light) and a flat square at the
//     player's feet height on each chunk within range, coloured by its state.
//
// Both refresh every 10 ticks and at once when the player enters another chunk or
// sub-chunk; their shapes change only then, or when what they show changes.

const (
	// chunkSubRings is how many sub-chunks above and below the player's get a boundary ring.
	chunkSubRings = 2
	// chunkGridStep is the spacing of the grid on the chunk's walls, in blocks.
	chunkGridStep = 2
	// chunkSquareInset keeps each state square half a block inside its chunk, so squares of
	// neighbouring chunks do not draw over each other.
	chunkSquareInset = 0.5
	// chunkSquareLift raises the state squares off the floor.
	chunkSquareLift = 0.05
	// chunkInfoAbove is how far above the player's eyes the info panel's bottom line is.
	chunkInfoAbove = 1
)

// Shape tags of the chunk views (debugKey.tag).
const (
	// chunkTagOwnCorner is a corner edge of the player's chunk (x, z: corner).
	chunkTagOwnCorner uint8 = iota + 1
	// chunkTagCorner is a corner edge of a chunk around it (x, z: corner).
	chunkTagCorner
	// chunkTagSubRing is a sub-chunk boundary ring (y: sub-chunk index).
	chunkTagSubRing
	// chunkTagGridLine is a vertical grid line (y: wall*8 + step).
	chunkTagGridLine
	// chunkTagGridRing is a horizontal grid ring (y: block height).
	chunkTagGridRing
	// chunkTagRegionX and chunkTagRegionZ are region border walls on a chunk's east and
	// south edge (x, z: chunk).
	chunkTagRegionX
	chunkTagRegionZ
	// chunkTagCompass is a compass label (y: direction).
	chunkTagCompass
	// chunkTagInfo is the chunk info panel.
	chunkTagInfo
	// chunkTagState is a chunk's state square (x, z: chunk).
	chunkTagState
)

var (
	// chunkOwnColour is the player's chunk's corners, chunkSubColour its sub-chunk rings,
	// chunkGridColour its wall grid, chunkNearColour the corners of the chunks around,
	// chunkRegionColour region border walls; all bright.
	chunkOwnColour    = color.RGBA{R: 255, G: 255, B: 85, A: 255}
	chunkSubColour    = color.RGBA{R: 85, G: 255, B: 255, A: 255}
	chunkGridColour   = color.RGBA{R: 255, G: 170, A: 255}
	chunkNearColour   = color.RGBA{R: 255, G: 85, B: 85, A: 255}
	chunkRegionColour = color.RGBA{R: 255, G: 85, B: 255, A: 255}
	// chunkStateColours are the state squares' colours, by chunkState.
	chunkStateColours = [...]color.RGBA{
		chunkTicking: {R: 85, G: 255, B: 85, A: 255},
		chunkLoaded:  {R: 255, G: 255, B: 85, A: 255},
		chunkOther:   {R: 255, G: 85, B: 255, A: 255},
		chunkSent:    {R: 85, G: 255, B: 255, A: 255},
		chunkNone:    {R: 255, G: 85, B: 85, A: 255},
	}
	// chunkCompass are the compass labels: name and axis, the wall's middle as an offset
	// from the chunk's north-west corner (north is -Z, east +X), the wall's outward
	// direction (ox, oz) and the yaw of someone outside looking at it (look); they lie flat
	// on the wall facing out, read from outside the chunk.
	chunkCompass = [...]struct {
		text         string
		x, z, ox, oz float32
		look         float32
	}{
		{"§eNorth §f(-Z)", 8, 0, 0, -1, yawSouth},
		{"§eEast §f(+X)", 16, 8, 1, 0, yawWest},
		{"§eSouth §f(+Z)", 8, 16, 0, 1, yawNorth},
		{"§eWest §f(-X)", 0, 8, -1, 0, yawEast},
	}
)

// chunkState is what a chunk is for the player, as far as its region can tell.
type chunkState uint8

const (
	// chunkTicking is loaded in the player's region and ticked in its last tick.
	chunkTicking chunkState = iota
	// chunkLoaded is loaded in the player's region but not ticking.
	chunkLoaded
	// chunkOther is owned by another region, whose state the player's region cannot read.
	chunkOther
	// chunkSent is loaded by no region but sent to the player's client.
	chunkSent
	// chunkNone is neither loaded here nor sent.
	chunkNone
)

// chunkStateNames are the chunkState names the info panel shows, with § colours.
var chunkStateNames = [...]string{
	chunkTicking: "§aticking",
	chunkLoaded:  "§eloaded, not ticking",
	chunkOther:   "§din another region",
	chunkSent:    "§bsent only",
	chunkNone:    "§cnot loaded",
}

// regionCache keeps the region IDs of sections looked up during one refresh, so each
// section takes the dimension's lock once.
type regionCache struct {
	// d is the dimension; shift turns chunk coordinates into section coordinates.
	d     *world.Dimension
	shift uint
	// secs and ids are the sections looked up and their region IDs.
	secs [][2]int32
	ids  []uint64
}

// reset starts a refresh in d.
func (c *regionCache) reset(d *world.Dimension) {
	c.d, c.secs, c.ids = d, c.secs[:0], c.ids[:0]
	c.shift = 0
	for n := d.SectionChunks(); n > 1; n >>= 1 {
		c.shift++
	}
}

// at is the ID of the region owning the chunk at x, z, 0 for none.
func (c *regionCache) at(x, z int32) uint64 {
	sec := [2]int32{x >> c.shift, z >> c.shift}
	for i, s := range c.secs {
		if s == sec {
			return c.ids[i]
		}
	}
	id := c.d.RegionIDAt(mcdb.ChunkPos{x, z})
	c.secs, c.ids = append(c.secs, sec), append(c.ids, id)
	return id
}

// chunkView is the chunk border debug view of one player.
type chunkView struct {
	debugShapeSet
	// regions are the region IDs of this refresh.
	regions regionCache
	// labelChunk is the chunk the compass labels were placed for, labelY their height: the
	// player's eyes when it entered that chunk or last went more than chunkFollowY away.
	labelChunk [2]int32
	labelY     float32
	labelSet   bool
}

// gather wants the chunk borders around the player, radius in chunks.
func (v *chunkView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.reset()
	d := r.Dimension()
	rng := d.Range()
	lo, hi := float32(rng[0]), float32(rng[1]+1)
	cx, cz, sub := m.chunk[0], m.chunk[1], m.sub
	n := int32(radius)
	x0, z0 := float32(cx)*16, float32(cz)*16
	line := func(x, z float32, c color.RGBA) debugShape {
		return debugShape{kind: protocol.PrimitiveShapeLine, at: mgl32.Vec3{x, lo, z}, size: mgl32.Vec3{x, hi, z}, colour: c}
	}
	// Corner edges: the player's chunk's own, then the chunks' around.
	for i := -n; i <= n+1; i++ {
		for j := -n; j <= n+1; j++ {
			x, z := float32(cx+i)*16, float32(cz+j)*16
			if (i == 0 || i == 1) && (j == 0 || j == 1) {
				dst = v.add(debugKey{tag: chunkTagOwnCorner, x: cx + i, z: cz + j}, line(x, z, chunkOwnColour), at, dst)
				continue
			}
			dst = v.add(debugKey{tag: chunkTagCorner, x: cx + i, z: cz + j}, line(x, z, chunkNearColour), at, dst)
		}
	}
	// Sub-chunk boundary rings near the player.
	for s := sub - chunkSubRings; s <= sub+chunkSubRings+1; s++ {
		y := float32(s) * 16
		if y < lo || y > hi {
			continue
		}
		dst = v.add(debugKey{tag: chunkTagSubRing, x: cx, y: s, z: cz}, debugShape{kind: protocol.PrimitiveShapeBox, at: mgl32.Vec3{x0 + 8, y, z0 + 8}, size: mgl32.Vec3{16, 0, 16}, colour: chunkSubColour}, at, dst)
	}
	// The wall grid through the player's sub-chunk.
	y0 := float32(sub) * 16
	for k := int32(1); k < 16/chunkGridStep; k++ {
		o := float32(k * chunkGridStep)
		for w, p := range [...][2]float32{{x0 + o, z0}, {x0 + o, z0 + 16}, {x0, z0 + o}, {x0 + 16, z0 + o}} {
			dst = v.add(debugKey{tag: chunkTagGridLine, x: cx, y: int32(w)*8 + k, z: cz}, debugShape{kind: protocol.PrimitiveShapeLine, at: mgl32.Vec3{p[0], y0, p[1]}, size: mgl32.Vec3{p[0], y0 + 16, p[1]}, colour: chunkGridColour}, at, dst) //nolint:gosec // four walls
		}
		dst = v.add(debugKey{tag: chunkTagGridRing, x: cx, y: sub*16 + k*chunkGridStep, z: cz}, debugShape{kind: protocol.PrimitiveShapeBox, at: mgl32.Vec3{x0 + 8, y0 + o, z0 + 8}, size: mgl32.Vec3{16, 0, 16}, colour: chunkGridColour}, at, dst)
	}
	// Region borders: a wall through the player's sub-chunk wherever two chunks next to
	// each other belong to different regions.
	v.regions.reset(d)
	for i := -n; i <= n; i++ {
		for j := -n; j <= n; j++ {
			x, z := cx+i, cz+j
			id := v.regions.at(x, z)
			if i < n && v.regions.at(x+1, z) != id {
				dst = v.add(debugKey{tag: chunkTagRegionX, x: x, z: z}, debugShape{kind: protocol.PrimitiveShapeBox, at: mgl32.Vec3{float32(x+1) * 16, y0 + 8, float32(z)*16 + 8}, size: mgl32.Vec3{0, 16, 16}, colour: chunkRegionColour}, at, dst)
			}
			if j < n && v.regions.at(x, z+1) != id {
				dst = v.add(debugKey{tag: chunkTagRegionZ, x: x, z: z}, debugShape{kind: protocol.PrimitiveShapeBox, at: mgl32.Vec3{float32(x)*16 + 8, y0 + 8, float32(z+1) * 16}, size: mgl32.Vec3{16, 16, 0}, colour: chunkRegionColour}, at, dst)
			}
		}
	}
	// Compass labels in the middle of each wall, at the player's eyes on entering the chunk.
	if !v.labelSet || v.labelChunk != m.chunk || chunkFollow(v.labelY, at[1]) {
		v.labelChunk, v.labelY, v.labelSet = m.chunk, at[1], true
	}
	for i, c := range chunkCompass {
		dst = v.add(debugKey{tag: chunkTagCompass, x: cx, y: int32(i), z: cz}, debugShape{kind: protocol.PrimitiveShapeText, at: mgl32.Vec3{x0 + c.x + c.ox*flatWallOut, v.labelY, z0 + c.z + c.oz*flatWallOut}, colour: hitboxColour, text: c.text, flat: true, rot: mgl32.Vec3{0, wallYaw(c.look), 0}, scale: flatWallScale}, at, dst) //nolint:gosec // four labels
	}
	return dst
}

// chunkInfoView is the chunk info debug view of one player.
type chunkInfoView struct {
	debugShapeSet
	// regions are the region IDs of this refresh.
	regions regionCache
	// text is reused to build the panel's text.
	text []byte
	// panelChunk is the chunk the panel was placed for, panelY its height: the player's eyes
	// when it entered that chunk or last went more than chunkFollowY away, so the panel stays
	// put while the player moves a little up or down. panelSet is false until it was placed.
	panelChunk [2]int32
	panelY     float32
	panelSet   bool
}

// gather wants the info panel and the state squares, radius in chunks.
func (v *chunkInfoView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.reset()
	d := r.Dimension()
	v.regions.reset(d)
	cx, cz := m.chunk[0], m.chunk[1]
	feet := world.BlockAt(m.who.feet)
	n := int32(radius)
	y := float32(feet[1]) + chunkSquareLift
	for i := -n; i <= n; i++ {
		for j := -n; j <= n; j++ {
			x, z := cx+i, cz+j
			st := v.state(r, &m.who, x, z)
			dst = v.add(debugKey{tag: chunkTagState, x: x, z: z}, debugShape{kind: protocol.PrimitiveShapeBox, at: mgl32.Vec3{float32(x)*16 + 8, y, float32(z)*16 + 8}, size: mgl32.Vec3{16 - 2*chunkSquareInset, 0, 16 - 2*chunkSquareInset}, colour: chunkStateColours[st]}, at, dst)
		}
	}
	lines := v.panel(r, m, feet)
	key := debugKey{tag: chunkTagInfo}
	text := ""
	if s := v.shown[key]; s != nil && s.shape.text == string(v.text) {
		// Made a string only when it changed.
		text = s.shape.text
	} else {
		text = string(v.text)
	}
	if !v.panelSet || v.panelChunk != m.chunk || chunkFollow(v.panelY, at[1]) {
		v.panelChunk, v.panelY, v.panelSet = m.chunk, at[1], true
	}
	top := v.panelY + chunkInfoAbove + float32(lines)*pathTextLine/2
	return v.add(key, debugShape{kind: protocol.PrimitiveShapeText, at: mgl32.Vec3{float32(cx)*16 + 8, top, float32(cz)*16 + 8}, colour: hitboxColour, text: text}, at, dst)
}

// state is what the chunk at x, z is for the player.
func (v *chunkInfoView) state(r *world.Region, p *debugViewer, x, z int32) chunkState {
	pos := mcdb.ChunkPos{x, z}
	if ticked, loaded := r.ChunkTicked(pos); loaded {
		if ticked {
			return chunkTicking
		}
		return chunkLoaded
	}
	if id := v.regions.at(x, z); id != 0 && id != r.ID() {
		return chunkOther
	}
	if sent, _, _ := r.ViewerChunkZone(p.viewer, pos); sent {
		return chunkSent
	}
	return chunkNone
}

// panel builds the info panel's text into v.text and reports how many lines it has.
func (v *chunkInfoView) panel(r *world.Region, m *debugViews, feet cube.Pos) int {
	p := &m.who
	cx, cz := m.chunk[0], m.chunk[1]
	pos := mcdb.ChunkPos{cx, cz}
	b := v.text[:0]
	b = fmt.Appendf(b, "§eChunk §f%d, %d §esub-chunk §f%d §e(y %d to %d)", cx, cz, m.sub, m.sub*16, m.sub*16+15)
	b = fmt.Appendf(b, "\n§eRegion §f#%d §e%.1f TPS §f%.2f ms", r.ID(), r.TPS(), float64(r.MSPT().Microseconds())/1000)
	b = append(b, "\n§eState "...)
	b = append(b, chunkStateNames[v.state(r, p, cx, cz)]...)
	if sent, sim, ok := r.ViewerChunkZone(p.viewer, pos); ok {
		switch {
		case sim:
			b = append(b, " §f· §asimulation zone"...)
		case sent:
			b = append(b, " §f· §bview zone"...)
		}
		if !sent {
			b = append(b, " §f· §cnot sent"...)
		}
	}
	if name, ok := p.server.BiomeName(r, feet); ok {
		b = fmt.Appendf(b, "\n§eBiome §f%s", name)
	}
	if h, ok := r.Height(feet[0], feet[2]); ok {
		b = fmt.Appendf(b, "\n§eHeight map top §f%d", h)
	}
	x0, z0 := float32(cx)*16, float32(cz)*16
	m.near = r.AppendEntitiesIn(m.near[:0], x0, z0, x0+15.99, z0+15.99)
	entities := 0
	for _, e := range m.near {
		if q := e.Position(); int32(math.Floor(float64(q[0])))>>4 == cx && int32(math.Floor(float64(q[2])))>>4 == cz {
			entities++
		}
	}
	clear(m.near)
	blockEntities := 0
	rng := r.Dimension().Range()
	r.BlockEntitiesIn(cube.Pos{int(cx) * 16, rng[0], int(cz) * 16}, cube.Pos{int(cx)*16 + 15, rng[1], int(cz)*16 + 15}, func(cube.Pos, world.BlockEntity) { blockEntities++ })
	b = fmt.Appendf(b, "\n§eEntities §f%d §eblock entities §f%d", entities, blockEntities)
	if sky, block, ok := r.Light(feet); ok {
		b = fmt.Appendf(b, "\n§eLight §fsky %d §eblock §f%d", sky, block)
	}
	v.text = b
	lines := 1
	for _, c := range b {
		if c == '\n' {
			lines++
		}
	}
	return lines
}

// chunkFollowY is how far, in blocks, the player's eyes may go above or below the chunk
// panel and compass labels before they move to the new height: small moves leave them still,
// climbing a mountain or going down a cave brings them along.
const chunkFollowY = 6

// chunkFollow reports whether text placed at height y should move to the eyes at eyes.
func chunkFollow(y, eyes float32) bool { return eyes-y > chunkFollowY || y-eyes > chunkFollowY }
