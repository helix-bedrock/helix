package portal

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// BDS 1.26.60's PortalForcer numbers.
const (
	// SearchRadius is how far on x and z a traveller's arrival looks for a portal.
	SearchRadius = 128
	// buildRadius is how far on x and z it looks for a spot to build one.
	buildRadius = 16
	// A portal built in the open stands at forcedMinY or higher, and forcedTopGap
	// below the top of the dimension or lower.
	forcedMinY   = 70
	forcedTopGap = 10
	// The built frame is frameColumns wide (two portal columns inside) and its
	// rows go from one below the floor to frameTop.
	frameColumns = 4
	frameTop     = 3
	// buildPasses is how many times BDS places the frame, as Java's Teleporter did.
	buildPasses = 4
)

// The End's arrival (TheEndDimension translate,; the platform in).
var (
	// EndArrival is where every traveller into the End lands.
	EndArrival = cube.Pos{100, 50, 0}
)

const (
	endPlatformReach = 2
	endPlatformAir   = 3
)

// Portals are the portal blocks and records of a server.
type Portals struct {
	*Blocks
	Records *Records
}

// Light matches BDS: fire lit at pos in a valid
// empty obsidian frame (along X first, then Z) fills it with portal blocks and records
// it. It reports whether a portal was made. Only in the Overworld and the Nether, as BDS: in
// the End (or any other dimension) the fire stays fire.
func (p *Portals) Light(r *world.Region, dim mcdb.Dimension, pos cube.Pos) bool {
	if dim != mcdb.Overworld && dim != mcdb.Nether {
		return false
	}
	for _, a := range [...]Axis{AxisX, AxisZ} {
		s := p.findShape(r, pos, a)
		if !s.valid() || s.portals != 0 {
			continue
		}
		p.fill(r, s)
		p.Records.Add(dim, s.record())
		return true
	}
	return false
}

// Check is the portal block's neighborChanged: a portal whose frame is no
// longer whole and full breaks into air, and its record goes with it, so nothing comes out
// of it any more.
func (p *Portals) Check(r *world.Region, dim mcdb.Dimension, pos cube.Pos, block uint32) {
	s := p.findShape(r, pos, p.axisOf(block))
	if s.valid() && s.full() {
		return
	}
	if r.SetBlock(pos, 0, p.air) {
		p.Records.Remove(dim, func(rec Record) bool { return rec.holds(pos) })
		r.UpdateNeighbours(pos)
	}
}

// Arrival is where a traveller ends up in a portal.
type Arrival struct {
	// Pos is its feet position.
	Pos mgl32.Vec3
	// Turn is how many degrees it turns to its right, 0 between portals that face the same
	// way. Its motion does not turn.
	Turn float32
}

// Origin is the portal a traveller leaves by. The zero Origin is one without a record.
type Origin struct {
	// Along is how far along the portal's width the traveller is, 0 to 1 inside it.
	Along float32
	// Axis is the axis the portal lies along, 0 when it is not known.
	Axis Axis
}

// turnBetween is the turn of a traveller between portals that face different ways: a quarter
// to the right into the Nether and to the left out of it, whichever way each one faces.
const turnBetween = 90

// Find looks for a portal near pos in dim for a traveller, dropping records whose
// portal is gone (BDS drops them when the block is removed). Its chunk must be loaded.
// The traveller arrives as far along the portal's width as it stood in from, or in the middle
// of its nearest column when from is not known.
func (p *Portals) Find(r *world.Region, dim mcdb.Dimension, pos cube.Pos, from Origin) (Arrival, bool) {
	for {
		rec, col, ok := p.Records.Nearest(dim, pos, SearchRadius)
		if !ok {
			return Arrival{}, false
		}
		if b, loaded := r.Block(col, 0); loaded && !p.IsPortal(b) {
			p.Records.Remove(dim, func(o Record) bool { return o == rec })
			continue
		}
		return rec.arrival(dim, col, from), true
	}
}

// Exit is Find by the records alone, for a traveller whose way out is worked out before its
// chunk is loaded.
func (p *Portals) Exit(dim mcdb.Dimension, pos cube.Pos, from Origin) (Arrival, bool) {
	rec, col, ok := p.Records.Nearest(dim, pos, SearchRadius)
	if !ok {
		return Arrival{}, false
	}
	return rec.arrival(dim, col, from), true
}

// arrival is where a traveller from from comes out of the portal, whose column nearest to it
// is col, in dim.
func (rec Record) arrival(dim mcdb.Dimension, col cube.Pos, from Origin) Arrival {
	if from.Axis == 0 || rec.Span <= 0 {
		return Arrival{Pos: middle(col)}
	}
	a := Arrival{Pos: rec.at(from.Along)}
	if rec.axis() != from.Axis {
		a.Turn = turnBetween
		if dim == mcdb.Overworld {
			a.Turn = -turnBetween
		}
	}
	return a
}

// axis is the axis the portal lies along.
func (rec Record) axis() Axis {
	if rec.ZA != 0 {
		return AxisZ
	}
	return AxisX
}

// middle is the feet position in the middle of the block at pos.
func middle(pos cube.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]), float32(pos[2]) + 0.5}
}

// holds reports whether pos can be one of the portal's blocks.
func (rec Record) holds(pos cube.Pos) bool {
	if pos[1] < rec.Pos[1] || pos[1] >= rec.Pos[1]+maxHeight {
		return false
	}
	for i := range int(rec.Span) {
		if c := rec.column(i); c[0] == pos[0] && c[2] == pos[2] {
			return true
		}
	}
	return false
}

// low is the end of the portal with the lowest x and z.
func (rec Record) low() cube.Pos {
	if rec.XA < 0 || rec.ZA < 0 {
		return rec.column(int(rec.Span) - 1)
	}
	return rec.Pos
}

// along is how far along the portal's width feet is, 0 at its low end and 1 at the other.
// It goes past them for a traveller that only touches the portal with its side.
func (rec Record) along(feet mgl32.Vec3) float32 {
	low := rec.low()
	if rec.ZA != 0 {
		return (feet[2] - float32(low[2])) / float32(rec.Span)
	}
	return (feet[0] - float32(low[0])) / float32(rec.Span)
}

// at is the feet position as far along the portal's width as along says, in the middle of
// its depth.
func (rec Record) at(along float32) mgl32.Vec3 {
	low := rec.low()
	pos := middle(low)
	if rec.ZA != 0 {
		pos[2] = float32(low[2]) + along*float32(rec.Span)
	} else {
		pos[0] = float32(low[0]) + along*float32(rec.Span)
	}
	return pos
}

// alongReach is how far past the ends of a portal, in blocks, a traveller that touches it can
// stand.
const alongReach = 1

// Origin is the portal near pos that a traveller standing at feet is in, the zero Origin when
// there is no portal record there. A traveller too far past the ends stands in another portal,
// one without a record: carrying that place over would put it in a wall.
func (p *Portals) Origin(dim mcdb.Dimension, pos cube.Pos, feet mgl32.Vec3) Origin {
	rec, _, ok := p.Records.Nearest(dim, pos, maxWidth)
	if !ok || rec.Span <= 0 {
		return Origin{}
	}
	along := rec.along(feet)
	if reach := alongReach / float32(rec.Span); along < -reach || along > 1+reach {
		return Origin{}
	}
	return Origin{Along: along, Axis: rec.axis()}
}

// Make is BDS's PortalForcer building a portal for a traveller at from (
// Java 1.12's Teleporter.makePortal shape): the nearest spot within 16 blocks where a
// 3 by 4 floor with 4 free blocks above fits, else one where a single row fits, else in
// the open at a clamped height on a built platform with BDS's netherrack ledge. The
// portal is recorded and the traveller's arrival returned, as Find gives it for a traveller that left by origin.
func (p *Portals) Make(r *world.Region, dim mcdb.Dimension, from mgl32.Vec3, origin Origin, rng *rand.Rand) Arrival {
	rg := r.Dimension().Range()
	sp := portalSearch{p: p, r: r, from: from, rg: rg, best: -1, start: rng.IntN(4)}
	sp.fx, sp.fy, sp.fz = int(math.Floor(float64(from[0]))), int(math.Floor(float64(from[1]))), int(math.Floor(float64(from[2])))
	sp.bx, sp.by, sp.bz = sp.fx, sp.fy, sp.fz
	sp.search(4, 3)
	if sp.best < 0 {
		sp.search(2, 1)
	}
	sx, sz := dirSteps(sp.bdir)
	if sp.best < 0 {
		sp.by = min(max(sp.fy, forcedMinY), rg[1]-forcedTopGap)
		p.platform(r, sp.bx, sp.by, sp.bz, sx, sz)
	}
	p.buildFrame(r, sp.bx, sp.by, sp.bz, sx, sz)
	rec := Record{Pos: cube.Pos{sp.bx, sp.by, sp.bz}, Span: 2, XA: int8(sx), ZA: int8(sz)} //nolint:gosec // steps are -1, 0 or 1
	p.Records.Add(dim, rec)
	return rec.arrival(dim, rec.Pos, origin)
}

// portalSearch is Make's look for the nearest spot a portal fits, and the best found.
type portalSearch struct {
	p          *Portals
	r          *world.Region
	from       mgl32.Vec3
	rg         [2]int
	fx, fy, fz int
	start      int
	// best is the squared distance of the best spot, -1 while none was found.
	best       float64
	bx, by, bz int
	bdir       int
}

// at is the block at x, y, z on layer 0.
func (sp *portalSearch) at(x, y, z int) uint32 {
	b, _ := sp.r.Block(cube.Pos{x, y, z}, 0)
	return b
}

// search tries every column within the build radius, from the top down, for a frame
// depth blocks deep in dirs directions, keeping the nearest spot that fits.
func (sp *portalSearch) search(dirs, depth int) {
	for x := sp.fx - buildRadius; x <= sp.fx+buildRadius; x++ {
		for z := sp.fz - buildRadius; z <= sp.fz+buildRadius; z++ {
			sp.searchColumn(x, z, dirs, depth)
		}
	}
}

// searchColumn tries each air floor of the column at x, z.
func (sp *portalSearch) searchColumn(x, z, dirs, depth int) {
	dx := float64(x) + 0.5 - float64(sp.from[0])
	dz := float64(z) + 0.5 - float64(sp.from[2])
	for y := sp.rg[1]; y >= sp.rg[0]; y-- {
		if sp.at(x, y, z) != sp.p.air {
			continue
		}
		for y > sp.rg[0] && sp.at(x, y-1, z) == sp.p.air {
			y--
		}
		for k := sp.start; k < sp.start+dirs; k++ {
			if !sp.fits(x, y, z, k, depth) {
				// BDS gives up on this floor at the first direction that does not fit.
				break
			}
			dy := float64(y) + 0.5 - float64(sp.from[1])
			if d := dx*dx + dy*dy + dz*dz; sp.best < 0 || d < sp.best {
				sp.best, sp.bx, sp.by, sp.bz, sp.bdir = d, x, y, z, k%4
			}
		}
	}
}

// fits reports whether a frame in direction k, depth blocks deep, stands at x, y, z: a
// solid floor under it and air where it goes.
func (sp *portalSearch) fits(x, y, z, k, depth int) bool {
	sx, sz := dirSteps(k)
	for w := range depth {
		for l := range frameColumns {
			for h := -1; h < frameColumns; h++ {
				b := sp.at(x+(l-1)*sx+w*sz, y+h, z+(l-1)*sz-w*sx)
				if (h < 0 && !sp.p.solid(b)) || (h >= 0 && b != sp.p.air) {
					return false
				}
			}
		}
	}
	return true
}

// buildFrame sets the obsidian frame and portal blocks at bx, by, bz along sx, sz. Each
// pass sets every frame and portal block first, as BDS's setBlock with flag 2 (no
// neighbour update), and only then updates the neighbours of all of them in the same
// order (after the pass). A portal told of a neighbour while the frame is
// half built would find it not whole and break.
func (p *Portals) buildFrame(r *world.Region, bx, by, bz, sx, sz int) {
	axis := AxisX
	if sx == 0 {
		axis = AxisZ
	}
	portal := p.portalFor(axis)
	for range buildPasses {
		for l := range frameColumns {
			for h := -1; h <= frameTop; h++ {
				b := portal
				if l == 0 || l == frameColumns-1 || h == -1 || h == frameTop {
					b = p.obsidian
				}
				r.SetBlock(cube.Pos{bx + (l-1)*sx, by + h, bz + (l-1)*sz}, 0, b)
			}
		}
		for l := range frameColumns {
			for h := -1; h <= frameTop; h++ {
				r.UpdateNeighbours(cube.Pos{bx + (l-1)*sx, by + h, bz + (l-1)*sz})
			}
		}
	}
}

// dirSteps is Java's Teleporter direction k: the step along the portal.
func dirSteps(k int) (sx, sz int) {
	sx, sz = k%2, 1-k%2
	if k%4 >= 2 {
		sx, sz = -sx, -sz
	}
	return sx, sz
}

// solid is the floor test of the spot search: a block with a collision box that is
// not a liquid.
func (p *Portals) solid(b uint32) bool {
	props := p.reg.Properties(b)
	return len(props.Collision) > 0
}

// platform builds the open-air floor of a forced portal: obsidian under three rows of
// two blocks across the portal with air above, then netherrack wherever the floor
// around it is air (BDS-only).
func (p *Portals) platform(r *world.Region, x, y, z, sx, sz int) {
	set := func(pos cube.Pos, b uint32) {
		if r.SetBlock(pos, 0, b) {
			r.UpdateNeighbours(pos)
		}
	}
	for across := -1; across <= 1; across++ {
		for l := 1; l < 3; l++ {
			for h := -1; h < frameTop; h++ {
				pos := cube.Pos{x + (l-1)*sx + across*sz, y + h, z + (l-1)*sz - across*sx}
				if h < 0 {
					set(pos, p.obsidian)
				} else {
					set(pos, p.air)
				}
			}
		}
	}
	ledge := func(pos cube.Pos) {
		if b, _ := r.Block(pos, 0); b == p.air {
			set(pos, p.netherrack)
		}
	}
	for across := -2; across <= 2; across++ {
		if across == -2 || across == 2 {
			for l := 0; l < 2; l++ {
				ledge(cube.Pos{x + l*sx + across*sz, y - 1, z + l*sz - across*sx})
			}
			continue
		}
		for l := -1; l <= 2; l++ {
			ledge(cube.Pos{x + l*sx + across*sz, y - 1, z + l*sz - across*sx})
		}
	}
}

// EndPlatform builds the End's arrival platform (dimension 2): obsidian
// 5 by 5 under EndArrival and air three blocks up.
func (p *Portals) EndPlatform(r *world.Region) {
	for dx := -endPlatformReach; dx <= endPlatformReach; dx++ {
		for dz := -endPlatformReach; dz <= endPlatformReach; dz++ {
			for dy := -1; dy < endPlatformAir; dy++ {
				pos := EndArrival.Add(cube.Pos{dx, dy, dz})
				b := p.air
				if dy < 0 {
					b = p.obsidian
				}
				if r.SetBlock(pos, 0, b) {
					r.UpdateNeighbours(pos)
				}
			}
		}
	}
}
