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
			ringFrame{cube.Pos{i, 0, -endRingReach}, "south"}, ringFrame{cube.Pos{i, 0, endRingReach}, "north"},
			ringFrame{cube.Pos{-endRingReach, 0, i}, "east"}, ringFrame{cube.Pos{endRingReach, 0, i}, "west"})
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

// ringDone reports whether all twelve frames around mid have their eye and face mid.
func (p *Portals) ringDone(r *world.Region, mid cube.Pos) bool {
	for _, f := range ringFrames {
		b, ok := r.Block(mid.Add(f.off), 0)
		if !ok {
			return false
		}
		if frame, eye := p.IsFrame(b); !frame || !eye {
			return false
		}
		if facing, _ := p.reg.States(b)[statename.CardinalDirection].(string); facing != f.facing {
			return false
		}
	}
	return true
}
