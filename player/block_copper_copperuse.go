package player

import (
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Ageing copper by hand: honeycomb waxes a copper block, an axe takes the wax off a waxed
// one or scrapes one oxidation stage off an unwaxed one. The client shows and sounds each
// from its level event. A copper chest keeps what is in it, a door's halves and a double
// chest's two chests change together. The hand rules are BDS's (read in 1.21.3): honeycomb
// is used up and the axe worn by 1 outside creative, with level event 2030 for waxing, 2031
// for taking wax off and 2032 for scraping, and the block_change game event.

// SetCopper turns the copper block at pos into its kind to, keeping its states and, for a
// chest, its block entity. A door's other half and a double chest's other chest follow.
// Runs: owner of the region.
func (s *Host) SetCopper(r *world.Region, pos cube.Pos, block uint32, to copper.Info) bool {
	if !s.setCopperBlock(r, pos, block, to) {
		return false
	}
	blocks := s.reg.Blocks
	if upper, isDoor := blocks.States(block)[statename.UpperBlockBit].(uint8); isDoor {
		other := pos.Side(cube.FaceUp)
		if upper != 0 {
			other = pos.Side(cube.FaceDown)
		}
		if b, ok := r.Block(other, 0); ok && blocks.Name(b) == blocks.Name(block) {
			s.setCopperBlock(r, other, b, to)
		}
	}
	if c := s.chestAt(r, pos); c != nil && c.paired {
		if b, ok := r.Block(c.partner, 0); ok {
			if in, ok := s.coppers.Of(b); ok && in != to {
				s.setCopperBlock(r, c.partner, b, to)
			}
		}
	}
	return true
}

func (s *Host) setCopperBlock(r *world.Region, pos cube.Pos, block uint32, to copper.Info) bool {
	next, ok := s.coppers.As(block, to)
	if !ok || next == block {
		return false
	}
	c := s.chestAt(r, pos)
	if c != nil {
		c.ageing = true
	}
	done := r.SetBlock(pos, 0, next)
	if c != nil {
		c.ageing = false
	}
	if done {
		r.UpdateNeighbours(pos)
	}
	return done
}

// useOnCopper is honeycomb or an axe used on a copper block. False when the click is not
// one of those, so it goes on (and opens a copper chest).
func (p *Player) useOnCopper(r *world.Region, u *BlockUse) bool {
	in, ok := p.s.coppers.Of(u.Block)
	if !ok {
		return false
	}
	var event int32
	axe := p.holdsAxe()
	switch {
	case p.inventory.Held().Name == itemname.Honeycomb && !in.Waxed:
		in.Waxed, event = true, packet.LevelEventWaxOn
	case axe && in.Waxed:
		in.Waxed, event = false, packet.LevelEventWaxOff
	case axe && in.Stage > 0:
		in.Stage--
		event = packet.LevelEventScrape
	default:
		return false
	}
	if !p.s.SetCopper(r, u.Pos, u.Block, in) {
		return false
	}
	levelEvent(r, u.Pos, blockCenter(u.Pos), event, 0)
	if event != packet.LevelEventScrape {
		p.waxFact(r, u.Block)
	}
	if axe {
		if !p.creative() {
			p.hurtHeld(axeWear)
		}
	} else {
		p.useUpHeld()
	}
	p.s.postBlockGameEvent(r, gameEventBlockChange, u.Pos, p, 0, false)
	p.flush()
	return true
}
