// Package dragon is what an ender dragon is made of, below the mob that flies it: the graph of
// nodes its goals fly by with the search over it, its flight and sounds, the boxes of its parts, what
// they hit, the crystals that heal it, its experience and the blocks it breaks,
// all as BDS 1.26.70 has them. What the dragon does with them is in actor/mob's dragon.go.
//
// API: internal (one mob's own numbers; actor/mob is the way to a dragon).
package dragon

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
)

// The dragon's node graph: NodeCount nodes on three rings around the origin.
const (
	// NodeCount is how many nodes the graph has.
	NodeCount = 24
	// OuterRing is the first node of the outer ring.
	OuterRing = 0
	// MiddleRing is the first node of the middle ring.
	MiddleRing = 12
	// InnerRing is the first node of the inner ring.
	InnerRing = 20
	// The rings' radii and the height each is raised above the ground.
	outerRadius, middleRadius, innerRadius = 60, 40, 20
	outerRise, middleRise, innerRise       = 5, 15, 5
	// nodeTop is the highest a node goes; nodeFloor is how far above sea level
	// the lowest node goes.
	nodeTop   = 128
	nodeFloor = 10
)

// links are the nodes each node links to, as bit masks over the node indices.
var links = [NodeCount]uint32{
	6146, 8197, 8202, 16404, 32808, 32848, 65696, 131392, 131712, 263424, 526848, 525313,
	1581057, 3166214, 2138120, 6373424, 4358208, 12910976, 9044480, 9706496,
	15216640, 13688832, 11763712, 8257536,
}

// Ground is what the graph reads of the world it stands in.
type Ground interface {
	// ColumnLoaded reports whether the chunk that holds the column x, z is loaded.
	ColumnLoaded(x, z int32) bool
	// AboveTopSolid is the height above the highest solid block of a column.
	AboveTopSolid(x, z int32) int32
	// SeaLevel is the height of the sea.
	SeaLevel() int32
}

// Graph is one dragon's node graph.
type Graph struct {
	// Nodes are where the nodes are, ring after ring from the outside.
	Nodes [NodeCount]behavior.Pos
	// Built is set once the graph is built and Loaded once it was built with every chunk within
	// outerRadius of the origin loaded; until then it is built again each time it is used, so no
	// node keeps the height of ground that was missing.
	Built, Loaded bool
}

// Linked reports whether the dragon flies from node a straight to node b.
func Linked(a, b int) bool { return links[a]&(1<<b) != 0 }

// Build builds the node graph, and builds it again once the ground under every node is
// loaded.
func (g *Graph) Build(w Ground) {
	if g.Built && g.Loaded {
		return
	}
	loaded := groundLoaded(w)
	if g.Built && !loaded {
		return
	}
	for i := range NodeCount {
		var a float64
		var r, rise int32
		switch {
		case i < MiddleRing:
			a, r, rise = float64(float32(i)*0.5235988-6.2831855), outerRadius, outerRise
		case i < InnerRing:
			a, r, rise = float64(float32(i-MiddleRing)*0.7853982-6.2831855), middleRadius, middleRise
		default:
			a, r, rise = float64(float32(i-InnerRing)*1.5707964-6.2831855), innerRadius, innerRise
		}
		x := int32(float32(math.Cos(a)) * float32(r))
		z := int32(float32(math.Sin(a)) * float32(r))
		y := min(int32(nodeTop), max(w.AboveTopSolid(x, z)+rise, w.SeaLevel()+nodeFloor))
		g.Nodes[i] = behavior.Pos{X: x, Y: y, Z: z}
	}
	g.Built, g.Loaded = true, loaded
}

// groundLoaded reports whether every chunk within outerRadius of the world origin is loaded, so
// the ground height under every node is known.
func groundLoaded(w Ground) bool {
	for cx := int32(-outerRadius) >> 4; cx <= outerRadius>>4; cx++ {
		for cz := int32(-outerRadius) >> 4; cz <= outerRadius>>4; cz++ {
			if !w.ColumnLoaded(cx<<4, cz<<4) {
				return false
			}
		}
	}
	return true
}

// firstNode is the first node the dragon may fly to: the outer ring only while
// crystals stand.
func firstNode(crystals int32) int {
	if crystals == 0 {
		return MiddleRing
	}
	return OuterRing
}

// Closest is the node nearest (x, y, z) with so many end crystals standing, node 0 when none is
// nearer than the search.
func (g *Graph) Closest(x, y, z, crystals int32) int {
	best, most := 0, behavior.DefaultDragonFlight().NodeSearch
	for i := firstNode(crystals); i < NodeCount; i++ {
		n := g.Nodes[i]
		dx, dy, dz := float32(n.X-x), float32(n.Y-y), float32(n.Z-z)
		if d := dx*dx + dy*dy + dz*dz; d < most {
			best, most = i, d
		}
	}
	return best
}

// between is the distance between two nodes.
func between(a, b behavior.Pos) float32 {
	dx, dy, dz := float32(a.X-b.X), float32(a.Y-b.Y), float32(a.Z-b.Z)
	return float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
}

// Path is the A* search over the node graph from node from to node to, appended to
// dst and followed by final when hasFinal. When to cannot be reached it is the path to the
// node that came nearest; with end crystals
// standing it keeps to every ring, else to the two inner ones; dst comes back unchanged when there is no path at all.
func (gr *Graph) Path(dst []behavior.Pos, from, to int, final behavior.Pos, hasFinal bool, crystals int32) []behavior.Pos {
	if from < 0 || from >= NodeCount || to < 0 || to >= NodeCount {
		return dst
	}
	nodes := &gr.Nodes
	var g, f [NodeCount]float32
	var came [NodeCount]int8
	var open, closed uint32
	for i := range came {
		came[i] = -1
	}
	end := nodes[to]
	f[from] = between(nodes[from], end)
	open = 1 << from
	closest, least := from, float32(math.MaxFloat32)
	first := firstNode(crystals)
	reached := false
	for open != 0 {
		n := -1
		for i := range NodeCount {
			if open&(1<<i) != 0 && (n < 0 || f[i] < f[n]) { //nolint:gosec // n is a node index once set
				n = i
			}
		}
		open &^= 1 << n
		if n == to {
			closest, reached = n, true
			break
		}
		if d := between(nodes[n], end); d < least {
			closest, least = n, d
		}
		closed |= 1 << n
		for l := first; l < NodeCount; l++ {
			if links[n]&(1<<l) == 0 || closed&(1<<l) != 0 {
				continue
			}
			cost := g[n] + between(nodes[n], nodes[l]) //nolint:gosec // n is a node index
			if open&(1<<l) == 0 || cost < g[l] {
				came[l], g[l] = int8(n), cost //nolint:gosec // node indices are below 24
				f[l] = cost + between(nodes[l], end)
				open |= 1 << l
			}
		}
	}
	if !reached && closest == from {
		return dst
	}
	start := len(dst)
	for n := closest; n >= 0; n = int(came[n]) {
		dst = append(dst, nodes[n])
		if n == from {
			break
		}
	}
	for i, j := start, len(dst)-1; i < j; i, j = i+1, j-1 {
		dst[i], dst[j] = dst[j], dst[i]
	}
	if hasFinal {
		dst = append(dst, final)
	}
	return dst
}
