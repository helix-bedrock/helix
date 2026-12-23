package player

import (
	"strings"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Copper's oxidation stages by name, as BDS 1.26.60's copper blocks hold them (CopperBlock's
// data: the chain of stages, the stage, waxed). Only what lightning needs is here:
// reading a block's stage and stepping it back one. Ageing, scraping with an axe and waxing are
// not built.
const (
	copperExposed   = "exposed_"
	copperWeathered = "weathered_"
	copperOxidized  = "oxidized_"
	copperWaxed     = "minecraft:waxed_"
)

// copperStages are the prefixes of oxidation stages 1 to 3.
var copperStages = [...]string{copperExposed, copperWeathered, copperOxidized}

// copperStage is the oxidation stage of the block called name, 0 to 3, and whether it is a
// copper block that is not waxed at all. A waxed one reports false.
func (s *Host) copperStage(name string) (int, bool) {
	if strings.HasPrefix(name, copperWaxed) {
		return 0, false
	}
	if !identifier.Vanilla(name) {
		return 0, false
	}
	base := identifier.Short(name)
	for i, prefix := range copperStages {
		if strings.HasPrefix(base, prefix) {
			return i + 1, true
		}
	}
	if name == blockname.CopperBlock {
		return 0, true
	}
	_, ok := s.reg.Blocks.Block(identifier.Prefix + copperExposed + base)
	return 0, ok
}

// lessOxidized is the name of the stage before name's, "" for stage 0 or no copper.
func (s *Host) lessOxidized(name string) string {
	stage, ok := s.copperStage(name)
	if !ok || stage == 0 {
		return ""
	}
	if name == blockname.ExposedCopper {
		return blockname.CopperBlock
	}
	base := identifier.Short(name)
	base = strings.TrimPrefix(base, copperStages[stage-1])
	if stage == 1 {
		return identifier.Prefix + base
	}
	return identifier.Prefix + copperStages[stage-2] + base
}

// deoxidize steps the copper block at pos back one oxidation stage, keeping its states, as
// BDS does (a door's two halves together). False if it is no copper that can.
// Runs: owner of the region.
func (s *Host) deoxidize(r *world.Region, pos cube.Pos) bool {
	block, ok := r.Block(pos, 0)
	if !ok {
		return false
	}
	blocks := s.reg.Blocks
	name := s.lessOxidized(blocks.Name(block))
	if name == "" {
		return false
	}
	states := blocks.States(block)
	next, ok := blocks.StateID(name, states)
	if !ok || !r.SetBlock(pos, 0, next) {
		return false
	}
	if upper, isDoor := states[statename.UpperBlockBit].(uint8); isDoor {
		other := pos.Side(cube.FaceUp)
		if upper != 0 {
			other = pos.Side(cube.FaceDown)
		}
		if b, ok := r.Block(other, 0); ok && blocks.Name(b) == blocks.Name(block) {
			if id, ok := blocks.StateID(name, blocks.States(b)); ok && r.SetBlock(other, 0, id) {
				r.UpdateNeighbours(other)
			}
		}
	}
	r.UpdateNeighbours(pos)
	return true
}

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
	p.s.postBlockGameEvent(r, gameevent.BlockChange, u.Pos, p, 0, false)
	p.flush()
	return true
}
