package player

import (
	"math"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/worldgen/end"
)

// How a new outer end gateway is found, matching BDS 1.26.70. From the gateway that needs
// a partner, a point 1024 blocks out on the same heading is tried; the point walks back in
// by 16 blocks while the generator puts land in its chunk, then out by 16 while it puts
// none, at most 16 steps each. Around that point the nearest end stone fit to stand on is
// looked for (an island is made at height 75 if there is none), and the outer gateway
// goes 10 blocks over the tallest block within 16 of it, in a bedrock frame. The first
// gateway's exit is the nearest spot by the outer one, one block up; the outer one's is
// the nearest spot within 48 of the first.
const (
	// gatewayFar is how far out, in blocks, the search for a partner starts.
	gatewayFar = 1024
	// gatewayStep is the walk's step in blocks; gatewaySteps its most steps each way.
	gatewayStep  = 16
	gatewaySteps = 16
	// gatewaySpotTop is the height the stand-on search scans down from.
	gatewaySpotTop = 127
	// gatewaySpotChunks is the outer stand-on search's reach in chunks of 16 blocks each
	// side; gatewayBackChunks is the reach of the outer gateway's exit search.
	gatewaySpotChunks = 1
	gatewayBackChunks = 3
	// gatewayTallestReach is how far around the spot the tallest block is looked for.
	gatewayTallestReach = 16
	// gatewayRise is how far above that tallest block the outer gateway goes.
	gatewayRise = 10
	// gatewayIslandY is the height of the island made when nothing is fit to stand on.
	gatewayIslandY = 75
	// gatewayLoadWait is how long gateway work waits for its chunks before it gives up. BDS
	// waits for ever; a world that never loads them should not keep the job alive. It is real
	// time and not ticks: chunks load no faster while a tick sprint runs the world ahead.
	gatewayLoadWait = time.Minute
)

// gatewayOrigin is where the search for an outer gateway starts, for a gateway at x, z:
// 1024 blocks out on its heading from 0, 0, walked in over land and out over the void as
// BDS does. A gateway at 0, 0 has no heading and stays there. land is the generator's
// land per chunk; nil is land nowhere.
func gatewayOrigin(x, z int, land func(chunkX, chunkZ int32) bool) (int, int) {
	dx, dz := float32(x), float32(z)
	if l := float32(math.Sqrt(float64(dx*dx + dz*dz))); l < 0.0001 {
		dx, dz = 0, 0
	} else {
		dx, dz = dx/l, dz/l
	}
	px, pz := dx*gatewayFar, dz*gatewayFar
	has := func() bool {
		if land == nil {
			return false
		}
		bx, bz := int32(math.Floor(float64(px))), int32(math.Floor(float64(pz)))
		return land(bx>>4, bz>>4)
	}
	for i := 0; i < gatewaySteps && has(); i++ {
		px, pz = px-dx*gatewayStep, pz-dz*gatewayStep
	}
	for i := 0; i < gatewaySteps && !has(); i++ {
		px, pz = px+dx*gatewayStep, pz+dz*gatewayStep
	}
	return int(math.Floor(float64(px))), int(math.Floor(float64(pz)))
}

// gatewaySolid reports a block an end gateway search counts as solid: one whose
// material stops movement.
func (s *Host) gatewaySolid(b uint32) bool {
	return s.reg.Blocks.Properties(b).MaterialFlags&data.MaterialBlocksMotion != 0
}

// gatewayLiquid reports a block of liquid material, which a spot may not have above it.
func (s *Host) gatewayLiquid(b uint32) bool {
	return s.reg.Blocks.Properties(b).MaterialFlags&data.MaterialLiquid != 0
}

// gatewayTop is the top of the next solid ground at x, z from y down: solid blocks at y
// are passed through first, then the first solid block under them counts. False if there
// is none or the chunk is not loaded here.
func (s *Host) gatewayTop(r *world.Region, x, y, z int) (int, bool) {
	air := s.reg.Blocks.Air()
	top, ok := r.ColumnTop(x, z, func(b, _ uint32) bool { return b != air })
	if !ok {
		return 0, false
	}
	low := r.Dimension().Range().Min()
	if y >= top {
		y = top - 1
	} else {
		for ; y >= low && s.gatewaySolidAt(r, x, y, z); y-- {
		}
	}
	for ; y >= low; y-- {
		if s.gatewaySolidAt(r, x, y, z) {
			return y, true
		}
	}
	return 0, false
}

// gatewaySolidAt reports a solid block at x, y, z.
func (s *Host) gatewaySolidAt(r *world.Region, x, y, z int) bool {
	b, ok := r.Block(cube.Pos{x, y, z}, 0)
	return ok && s.gatewaySolid(b)
}

// gatewaySpot is the block nearest centre, within chunks*16 across, that one can stand on
// above, as BDS's end gateways look for one. A column's top solid block counts with two
// non-solid blocks above it, or with endStone if it is end stone; under another
// gateway's frame the block below the frame counts instead. A spot of end stone, or under
// a frame, with all eight neighbours filled and no liquid above, beats every other spot.
// With none, lastResort gives the top of the solid ground in the centre column (the
// centre itself if that chunk is not loaded). False if there is no spot.
func (s *Host) gatewaySpot(r *world.Region, centre cube.Pos, endStone bool, chunks int, lastResort bool) (cube.Pos, bool) {
	blocks := s.reg.Blocks
	bedrock, _ := blocks.Block(blockname.Bedrock)
	gateway, _ := blocks.Block(blockname.EndGateway)
	stone, _ := blocks.Block(blockname.EndStone)
	reach := chunks * 16
	var strict, plain cube.Pos
	strictD, plainD := math.Inf(1), math.Inf(1)
	for x := centre[0] - reach; x <= centre[0]+reach; x++ {
		for z := centre[2] - reach; z <= centre[2]+reach; z++ {
			y, ok := s.gatewayTop(r, x, gatewaySpotTop, z)
			if !ok {
				continue
			}
			top, _ := r.Block(cube.Pos{x, y, z}, 0)
			under, _ := r.Block(cube.Pos{x, y - 2, z}, 0)
			frame := top == bedrock && under == gateway
			switch {
			case frame:
				if y, ok = s.gatewayTop(r, x, y-3, z); !ok || !s.gatewayClear(r, cube.Pos{x, y, z}) {
					continue
				}
			case endStone:
				if top != stone {
					continue
				}
			case top == bedrock || !s.gatewayClear(r, cube.Pos{x, y, z}):
				continue
			}
			p := cube.Pos{x, y, z}
			// BDS measures from the middle of the centre block to the corner of the spot.
			d := sqf(float64(x-centre[0])-0.5) + sqf(float64(y-centre[1])-0.5) + sqf(float64(z-centre[2])-0.5)
			if (endStone || frame) && s.gatewayFirm(r, p) {
				if d < strictD {
					strict, strictD = p, d
				}
			} else if d < plainD {
				plain, plainD = p, d
			}
		}
	}
	switch {
	case !math.IsInf(strictD, 1):
		return strict, true
	case !math.IsInf(plainD, 1):
		return plain, true
	case lastResort:
		return s.gatewayGround(r, centre), true
	}
	return cube.Pos{}, false
}

// gatewayFirm reports a spot with no liquid above it and all eight blocks around it at
// its height filled.
func (s *Host) gatewayFirm(r *world.Region, p cube.Pos) bool {
	air := s.reg.Blocks.Air()
	if b, ok := r.Block(p.Add(cube.Pos{0, 1, 0}), 0); !ok || s.gatewayLiquid(b) {
		return false
	}
	for dx := -1; dx <= 1; dx++ {
		for dz := -1; dz <= 1; dz++ {
			if dx == 0 && dz == 0 {
				continue
			}
			if b, ok := r.Block(p.Add(cube.Pos{dx, 0, dz}), 0); !ok || b == air {
				return false
			}
		}
	}
	return true
}

// gatewayGround is the top of the first solid ground up from the bottom of centre's
// column: the last solid block before air. centre itself if its chunk is not loaded or
// the column has no solid block.
func (s *Host) gatewayGround(r *world.Region, centre cube.Pos) cube.Pos {
	rng := r.Dimension().Range()
	air := s.reg.Blocks.Air()
	y := rng.Min()
	for ; y <= rng.Max(); y++ {
		b, ok := r.Block(cube.Pos{centre[0], y, centre[2]}, 0)
		if !ok {
			return centre
		}
		if s.gatewaySolid(b) {
			break
		}
	}
	if y > rng.Max() {
		return centre
	}
	for ; y < rng.Max(); y++ {
		if b, _ := r.Block(cube.Pos{centre[0], y + 1, centre[2]}, 0); b == air {
			break
		}
	}
	return cube.Pos{centre[0], y, centre[2]}
}

// gatewayClear reports the two blocks above pos free of solid blocks.
func (s *Host) gatewayClear(r *world.Region, pos cube.Pos) bool {
	for dy := 1; dy <= 2; dy++ {
		if b, ok := r.Block(pos.Add(cube.Pos{0, dy, 0}), 0); ok && s.gatewaySolid(b) {
			return false
		}
	}
	return true
}

// sqf is f squared.
func sqf(f float64) float64 { return f * f }

// gatewayTallest is the highest solid block within reach of centre across that stands
// above centre, the centre column and bedrock counted only with withCentre; centre if
// there is none. Of equal heights the first found, west to east and north to south,
// wins.
func (s *Host) gatewayTallest(r *world.Region, centre cube.Pos, reach int, withCentre bool) cube.Pos {
	bedrock, _ := s.reg.Blocks.Block(blockname.Bedrock)
	air := s.reg.Blocks.Air()
	best := centre
	for x := centre[0] - reach; x <= centre[0]+reach; x++ {
		for z := centre[2] - reach; z <= centre[2]+reach; z++ {
			if !withCentre && x == centre[0] && z == centre[2] {
				continue
			}
			top, ok := r.ColumnTop(x, z, func(b, _ uint32) bool { return b != air })
			if !ok {
				continue
			}
			for y := top - 1; y > best[1]; y-- {
				b, _ := r.Block(cube.Pos{x, y, z}, 0)
				if s.gatewaySolid(b) && (withCentre || b != bedrock) {
					best = cube.Pos{x, y, z}
					break
				}
			}
		}
	}
	return best
}

// placeGatewayFrame builds an end gateway at pos as world generation does: the gateway
// with air around it, a plus of bedrock above and below and one bedrock block on top and
// at the bottom, and gives it exit.
func (s *Host) placeGatewayFrame(r *world.Region, pos, exit cube.Pos) {
	blocks := s.reg.Blocks
	bedrock, _ := blocks.Block(blockname.Bedrock)
	gateway, _ := blocks.Block(blockname.EndGateway)
	air := blocks.Air()
	for dx := -1; dx <= 1; dx++ {
		for dy := -2; dy <= 2; dy++ {
			for dz := -1; dz <= 1; dz++ {
				b := air
				switch {
				case dx == 0 && dy == 0 && dz == 0:
					b = gateway
				case dy == 0:
				case dx == 0 && dz == 0:
					b = bedrock
				case (dx == 0 || dz == 0) && (dy == 1 || dy == -1):
					b = bedrock
				}
				p := pos.Add(cube.Pos{dx, dy, dz})
				if r.SetBlock(p, 0, b) {
					r.UpdateNeighbours(p)
				}
			}
		}
	}
	if g := s.gatewayAt(r, pos); g != nil {
		g.SetExit(r, pos, exit)
	}
}

// gatewayIsland builds the small end island BDS makes centred on pos when nothing near
// a new gateway is fit to stand on: end stone discs from pos down, shrinking each layer.
func (s *Host) gatewayIsland(r *world.Region, pos cube.Pos) {
	stone, ok := s.reg.Blocks.Block(blockname.EndStone)
	if !ok {
		return
	}
	end.GatewayIsland(int32(pos[0]), int32(pos[1]), int32(pos[2]), func(x, y, z int32) { //nolint:gosec // block coordinates fit int32
		p := cube.Pos{int(x), int(y), int(z)}
		if r.SetBlock(p, 0, stone) {
			r.UpdateNeighbours(p)
		}
	})
}

// gatewayChunks is the chunks within reach blocks of x, z.
func gatewayChunks(x, z, reach int) []mcdb.ChunkPos {
	var out []mcdb.ChunkPos
	for cx := (x - reach) >> 4; cx <= (x+reach)>>4; cx++ {
		for cz := (z - reach) >> 4; cz <= (z+reach)>>4; cz++ {
			out = append(out, mcdb.ChunkPos{int32(cx), int32(cz)}) //nolint:gosec // block chunks fit int32
		}
	}
	return out
}

// chunkAt is the chunk holding block pos.
func chunkAt(pos cube.Pos) mcdb.ChunkPos {
	return world.ChunkPos(int32(pos[0]), int32(pos[2])) //nolint:gosec // block coordinates fit int32
}

// whenLoaded runs fn on the region of chunks[0] once every one of chunks is loaded there,
// keeping them loaded meanwhile; fn gets false if they were not after
// gatewayLoadWait. Loading happens off the region ticks. Runs: anywhere.
func whenLoaded(d *world.Dimension, chunks []mcdb.ChunkPos, fn func(r *world.Region, ok bool)) {
	t := d.KeepLoaded(world.Chunks(chunks...), false)
	late := time.Now().Add(gatewayLoadWait)
	var try func(r *world.Region)
	try = func(r *world.Region) {
		for _, c := range chunks {
			if !r.ChunkLoaded(c) {
				if time.Now().Before(late) {
					d.RunAt(chunks[0], try)
					return
				}
				t.Release()
				fn(r, false)
				return
			}
		}
		fn(r, true)
		t.Release()
	}
	d.RunAt(chunks[0], try)
}

// LinkEndGateway finds the outer partner of the end gateway at at, builds it in the End
// and links the two, as BDS does for a saved gateway with no exit and for the pair a
// dragon's death adds. With placeMain the gateway at at is built first too, in its
// frame. The generator is read on a goroutine of its own and each side's chunks are
// loaded before that side runs on its region, so no region tick waits. done, if not nil,
// gets the outer gateway's position, or false if the End is closed or its chunks did not
// load; it runs on the main gateway's region. Runs: anywhere.
func (s *Host) LinkEndGateway(at cube.Pos, placeMain bool, done func(outer cube.Pos, ok bool)) {
	finish := func(outer cube.Pos, ok bool) {
		if done != nil {
			done(outer, ok)
		}
	}
	d := s.end
	if d == nil {
		finish(cube.Pos{}, false)
		return
	}
	go func() {
		ox, oz := gatewayOrigin(at[0], at[2], s.endLand)
		whenLoaded(d, gatewayChunks(at[0], at[2], gatewayBackChunks*16), func(r *world.Region, ok bool) {
			if !ok {
				finish(cube.Pos{}, false)
				return
			}
			if placeMain {
				s.placeGatewayFrame(r, at, cube.Pos{})
			}
			back, _ := s.gatewaySpot(r, at, false, gatewayBackChunks, false)
			s.placeOuterGateway(d, at, ox, oz, back, finish)
		})
	}()
}

// placeOuterGateway builds the outer gateway around ox, oz once its chunks are loaded,
// with back as its exit, then gives the main gateway at main its exit beside it.
func (s *Host) placeOuterGateway(d *world.Dimension, main cube.Pos, ox, oz int, back cube.Pos, finish func(cube.Pos, bool)) {
	// The stand-on search reaches 16 blocks from the origin, the tallest block 16 from
	// that, and the main gateway's exit search 16 from the outer gateway.
	reach := 3 * gatewaySpotChunks * 16
	whenLoaded(d, gatewayChunks(ox, oz, reach), func(r *world.Region, ok bool) {
		if !ok {
			d.RunAt(chunkAt(main), func(*world.Region) { finish(cube.Pos{}, false) })
			return
		}
		spot, found := s.gatewaySpot(r, cube.Pos{ox, 0, oz}, true, gatewaySpotChunks, false)
		if !found {
			spot = cube.Pos{ox, gatewayIslandY, oz}
			s.gatewayIsland(r, spot)
		}
		outer := s.gatewayTallest(r, spot, gatewayTallestReach, true).Add(cube.Pos{0, gatewayRise, 0})
		s.placeGatewayFrame(r, outer, back)
		// No spot leaves BDS's empty position, still one block up.
		exit, _ := s.gatewaySpot(r, outer, false, gatewaySpotChunks, false)
		exit = exit.Add(cube.Pos{0, 1, 0})
		d.RunAt(chunkAt(main), func(r *world.Region) {
			if g := s.gatewayAt(r, main); g != nil {
				g.SetExit(r, main, exit)
			}
			finish(outer, true)
		})
	})
}

// gatewayAt is the end gateway block entity at pos, nil if there is none.
func (s *Host) gatewayAt(r *world.Region, pos cube.Pos) *EndGateway {
	be, _ := r.BlockEntity(pos)
	g, _ := be.(*EndGateway)
	return g
}

// The exit check BDS runs on a gateway loaded with an exit: a saved world's exit near the
// origin, from a gateway near it, never checked before, is moved out on the gateway's
// heading first.
const (
	// gatewayBadExit and gatewayBadGateway are the most blocks, x, y and z added, an exit
	// and its gateway may be from the origin for the exit to be moved.
	gatewayBadExit    = 99
	gatewayBadGateway = 299
	// gatewayPartnerReach is how far around the exit the gateway's partner is looked for.
	gatewayPartnerReach = 32
	// gatewayIslandReach is how far an island reaches from its centre, in blocks.
	gatewayIslandReach = 7
)

// l1 is how far p is from the origin, x, y and z added.
func l1(p cube.Pos) int { return abs(p[0]) + abs(p[1]) + abs(p[2]) }

// gatewayExitFirm reports an exit one can arrive at: it and the block above are neither
// solid nor liquid, and the block below is solid.
func (s *Host) gatewayExitFirm(r *world.Region, e cube.Pos) bool {
	for dy := 0; dy <= 1; dy++ {
		b, ok := r.Block(e.Add(cube.Pos{0, dy, 0}), 0)
		if !ok || s.gatewaySolid(b) || s.gatewayLiquid(b) {
			return false
		}
	}
	return s.gatewaySolidAt(r, e[0], e[1]-1, e[2])
}

// gatewayFirmExit is check unchanged if it is a firm exit, else the nearest end stone to
// stand on around it, an island made at check first if there is none.
func (s *Host) gatewayFirmExit(r *world.Region, check cube.Pos) cube.Pos {
	if s.gatewayExitFirm(r, check) {
		return check
	}
	if spot, ok := s.gatewaySpot(r, check, true, gatewaySpotChunks, false); ok {
		return spot
	}
	s.gatewayIsland(r, check)
	spot, _ := s.gatewaySpot(r, check, true, gatewaySpotChunks, true)
	return spot
}

// VerifyEndGateway checks the exit of the gateway at at, as BDS does once for each gateway
// loaded in the End with an exit, and moves it to firm ground if it is not: the nearest
// end stone to stand on, on an island made there if need be. The gateway's partner, the
// gateway nearest the exit, gets its exit by at checked the same way. With bad the exit
// is first set out on the gateway's heading, as for a gateway with no exit. Each side runs
// on its region once its chunks are loaded. Runs: anywhere.
func (s *Host) VerifyEndGateway(at, exit cube.Pos, bad bool) {
	d := s.end
	if d == nil {
		return
	}
	go func() {
		if bad {
			ox, oz := gatewayOrigin(at[0], at[2], s.endLand)
			exit = cube.Pos{ox, 0, oz}
			d.RunAt(chunkAt(at), func(r *world.Region) {
				if g := s.gatewayAt(r, at); g != nil {
					g.SetExit(r, at, exit)
				}
			})
		}
		whenLoaded(d, gatewayChunks(exit[0], exit[2], gatewayPartnerReach+gatewaySpotChunks*16), func(r *world.Region, ok bool) {
			if !ok {
				return
			}
			firm := s.gatewayFirmExit(r, exit)
			partner, found := s.nearestGateway(r, exit)
			d.RunAt(chunkAt(at), func(r *world.Region) {
				if g := s.gatewayAt(r, at); g != nil && firm != exit {
					g.SetExit(r, at, firm)
				}
				if found {
					s.verifyPartner(d, at, partner)
				}
			})
		})
	}()
}

// verifyPartner checks the exit of partner, the gateway at the far end of the one at at:
// the check is made at at itself, as BDS does, then the partner gets the result.
func (s *Host) verifyPartner(d *world.Dimension, at, partner cube.Pos) {
	whenLoaded(d, gatewayChunks(at[0], at[2], gatewaySpotChunks*16+gatewayIslandReach), func(r *world.Region, ok bool) {
		if !ok {
			return
		}
		firm := s.gatewayFirmExit(r, at)
		d.RunAt(chunkAt(partner), func(r *world.Region) {
			if g := s.gatewayAt(r, partner); g != nil && g.exit != firm {
				g.SetExit(r, partner, firm)
			}
		})
	})
}

// nearestGateway is the end gateway nearest e within gatewayPartnerReach every way.
func (s *Host) nearestGateway(r *world.Region, e cube.Pos) (cube.Pos, bool) {
	reach := cube.Pos{gatewayPartnerReach, gatewayPartnerReach, gatewayPartnerReach}
	var best cube.Pos
	bestD, found := 0, false
	r.BlockEntitiesIn(e.Sub(reach), e.Add(reach), func(pos cube.Pos, be world.BlockEntity) {
		if _, ok := be.(*EndGateway); !ok {
			return
		}
		if d := sq(pos[0]-e[0]) + sq(pos[1]-e[1]) + sq(pos[2]-e[2]); !found || d < bestD {
			best, bestD, found = pos, d, true
		}
	})
	return best, found
}

// sq is n squared.
func sq(n int) int { return n * n }

// abs is v without its sign.
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
