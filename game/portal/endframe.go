package portal

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// endRingReach is how far the end portal frame ring is from the middle of the 3 by 3
// portal: the frames stand on the 5 by 5 square's sides, corners left out.
const endRingReach = 2

// ringFrame is one of the twelve frame places around a portal's middle, and the way the
// frame there must face: toward the middle, as the frames of BDS's stronghold portal
// room do and its pattern check wants.
type ringFrame struct {
	off    cube.Pos
	facing string
}

// ringFrames are the twelve frame places around a portal's middle.
var ringFrames = func() []ringFrame {
	var out []ringFrame
	for i := -1; i <= 1; i++ {
		out = append(out,
			ringFrame{cube.Pos{i, 0, -endRingReach}, statename.ValueSouth}, ringFrame{cube.Pos{i, 0, endRingReach}, statename.ValueNorth},
			ringFrame{cube.Pos{-endRingReach, 0, i}, statename.ValueEast}, ringFrame{cube.Pos{endRingReach, 0, i}, statename.ValueWest})
	}
	return out
}()

// IsFrame reports whether block is an end portal frame, and whether it has its eye.
func (p *Portals) IsFrame(block uint32) (frame, eye bool) {
	if p.typeOf(block) != p.frameTy {
		return false, false
	}
	switch v := p.reg.States(block)[statename.EndPortalEyeBit].(type) {
	case uint8:
		return true, v != 0
	case bool:
		return true, v
	}
	return true, false
}

// WithEye is the frame block with its eye in.
func (p *Portals) WithEye(block uint32) (uint32, bool) {
	states := p.reg.States(block)
	next := make(map[string]any, len(states))
	for k, v := range states {
		next[k] = v
	}
	next[statename.EndPortalEyeBit] = uint8(1)
	return p.reg.StateID(blockname.EndPortalFrame, next)
}

// OpenEndPortal is the end portal frame's pattern check (BDS on a 5 by 5
// BlockPattern): when the frame at pos got its eye and it completes a ring of twelve
// frames with eyes, all facing the middle, around a 3 by 3 square, the square becomes
// end portal. It reports whether a portal opened, with the middle of the square.
func (p *Portals) OpenEndPortal(r *world.Region, pos cube.Pos) (cube.Pos, bool) {
	for _, f := range ringFrames {
		mid := pos.Sub(f.off)
		if !p.ringDone(r, mid) {
			continue
		}
		for dx := -1; dx <= 1; dx++ {
			for dz := -1; dz <= 1; dz++ {
				at := mid.Add(cube.Pos{dx, 0, dz})
				if r.SetBlock(at, 0, p.endPortal) {
					r.UpdateNeighbours(at)
				}
			}
		}
		return mid, true
	}
	return cube.Pos{}, false
}

// FrameRemoved is BDS's onRemove of an end portal frame: when old, the block that was at
// pos, stood in a finished ring, every end portal block in the ring's 3 by 3 becomes air at
// once, with no neighbour updates; anything else there stays. The ring counts as it was with
// old in it, so a ring with an eye missing or a frame turned keeps its portal. Any other old
// does nothing. Runs: the owner of r.
func (p *Portals) FrameRemoved(r *world.Region, pos cube.Pos, old uint32) {
	if frame, eye := p.IsFrame(old); !frame || !eye {
		return
	}
	facing := p.frameFacing(old)
	for _, f := range ringFrames {
		if f.facing != facing {
			continue
		}
		mid := pos.Sub(f.off)
		if p.cornerFrame(r, mid, f) || !p.ringDoneBut(r, mid, pos) {
			continue
		}
		for dx := -1; dx <= 1; dx++ {
			for dz := -1; dz <= 1; dz++ {
				at := mid.Add(cube.Pos{dx, 0, dz})
				if b, ok := r.Block(at, 0); ok && p.IsEndPortal(b) {
					r.SetBlock(at, 0, p.air)
				}
			}
		}
		return
	}
}

// cornerFrame reports whether an end portal frame, in any state, stands on the corner of the
// ring around mid that BDS measures the side of f from: the north side's east corner, and
// so on clockwise. BDS then takes that side for a longer one and does not find the ring.
func (p *Portals) cornerFrame(r *world.Region, mid cube.Pos, f ringFrame) bool {
	var corner cube.Pos
	switch f.facing {
	case statename.ValueSouth:
		corner = cube.Pos{endRingReach, 0, -endRingReach}
	case statename.ValueWest:
		corner = cube.Pos{endRingReach, 0, endRingReach}
	case statename.ValueNorth:
		corner = cube.Pos{-endRingReach, 0, endRingReach}
	default:
		corner = cube.Pos{-endRingReach, 0, -endRingReach}
	}
	b, _ := r.Block(mid.Add(corner), 0)
	return p.typeOf(b) == p.frameTy
}

// frameFacing is the way an end portal frame faces.
func (p *Portals) frameFacing(frame uint32) string {
	facing, _ := p.reg.States(frame)[statename.CardinalDirection].(string)
	return facing
}

// ringDone reports whether all twelve frames around mid have their eye and face mid.
func (p *Portals) ringDone(r *world.Region, mid cube.Pos) bool {
	for _, f := range ringFrames {
		if !p.ringFrameDone(r, mid, f) {
			return false
		}
	}
	return true
}

// ringDoneBut is ringDone without looking at the frame place gone.
func (p *Portals) ringDoneBut(r *world.Region, mid, gone cube.Pos) bool {
	for _, f := range ringFrames {
		if mid.Add(f.off) != gone && !p.ringFrameDone(r, mid, f) {
			return false
		}
	}
	return true
}

// ringFrameDone reports whether the frame at f's place around mid has its eye and faces mid.
func (p *Portals) ringFrameDone(r *world.Region, mid cube.Pos, f ringFrame) bool {
	b, ok := r.Block(mid.Add(f.off), 0)
	if !ok {
		return false
	}
	frame, eye := p.IsFrame(b)
	return frame && eye && p.frameFacing(b) == f.facing
}
