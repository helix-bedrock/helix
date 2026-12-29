package player

import (
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// BlockPermissionFunc decides whether p may break the block at pos (destroy) or use what it
// holds on the block at pos, clicked on face. Vanilla is BDS's allow, deny and border block
// rules and its operator blocks.
type BlockPermissionFunc func(p *Player, pos cube.Pos, face int32, destroy bool) bool

// vanillaBlockPermission is BDS's block build and break permission check, without the
// deny particle: BDS's game mode checks ask for none. As BDS's destroy, an operator block
// (command and structure blocks) breaks only for a player who may use operator blocks.
func vanillaBlockPermission(p *Player, pos cube.Pos, face int32, destroy bool) bool {
	r := p.entity.Region()
	if r == nil {
		return false
	}
	block, loaded := r.Block(pos, 0)
	if !loaded {
		return false
	}
	blocks := p.s.reg.Blocks
	if destroy && attach.Operator.Of(blocks, block) && !p.operatorBlocks() {
		return false
	}
	ability := AbilityBuild
	if destroy {
		ability = AbilityMine
	}
	if p.worldBuilder() {
		return p.abilities.Flag(ability)
	}
	worldBuilt := attach.WorldBuilder.Of(blocks, block)
	name := blocks.Name(block)
	fallback := p.adventureMay(name, destroy)
	if destroy && fallback && p.s.ignoresDestroyPermission(r, pos, name) {
		return true
	}
	target := pos
	if !destroy {
		if p.s.game.builtOver(name, block) && borderAt(r, pos) {
			return false
		}
		if face >= int32(cube.FaceDown) && face <= int32(cube.FaceEast) {
			target = pos.Side(cube.Face(face))
		}
	}
	if !p.abilities.Flag(ability) || target[1] > r.Dimension().Range()[1] || borderAt(r, target) {
		return false
	}
	switch p.s.columnRule(r, target) {
	case ruleAllow:
		return !destroy || !worldBuilt
	case ruleDeny:
		return false
	}
	return fallback && (!destroy || !worldBuilt)
}

// adventureMay is what the game mode allows with no allow or deny block: anything outside
// adventure mode. In adventure only a privileged builder may, or, as BDS's level setting
// adventure mode overrides is on (LevelData, never off on a server), whoever holds an
// item whose can_place_on (use) or can_destroy (break) list names the block. The list
// decides alone, even against the privileged builder.
func (p *Player) adventureMay(name string, destroy bool) bool {
	if p.mode() != GameModeAdventure {
		return true
	}
	held := p.inventory.Held()
	if held.Empty() {
		return p.abilities.Flag(AbilityPrivilegedBuilder)
	}
	if destroy {
		return item.ListsBlock(held.CanDestroy(), name)
	}
	return item.ListsBlock(held.CanPlaceOn(), name)
}

// ignoresDestroyPermission is BDS's getIgnoresDestroyPermissions: only an item frame holding
// an item (ItemFrameBlock), so hitting the item out of it is not stopped.
func (s *Host) ignoresDestroyPermission(r *world.Region, pos cube.Pos, name string) bool {
	if !isFrameBlock(name) {
		return false
	}
	f, ok := FrameAt(r, pos)
	return ok && !f.item.Empty()
}

// borderAt reports whether pos is in a column walled off by a border block.
func borderAt(r *world.Region, pos cube.Pos) bool {
	border, _ := r.BorderColumn(pos[0], pos[2])
	return border
}

// builtOver reports whether b is a block placing goes into rather than next to (BDS's
// can-be-built-over test as the permission check asks it, with no block being placed).
func (g *gameplay) builtOver(name string, b uint32) bool {
	if rb, ok := g.blocks.Get()[name].(Replaceable); ok {
		return rb.Replaceable(b)
	}
	return g.replaceables[name]
}

// columnRule is what the column decides at pos.
type columnRule uint8

const (
	ruleNone columnRule = iota
	ruleAllow
	ruleDeny
)

// columnRule walks down from pos to the world's floor and returns the first allow or deny
// block found.
func (s *Host) columnRule(r *world.Region, pos cube.Pos) columnRule {
	blocks := s.reg.Blocks
	floor := r.Dimension().Range()[0]
	for y := pos[1]; y >= floor; y-- {
		b, ok := r.Block(cube.Pos{pos[0], y, pos[2]}, 0)
		if !ok {
			continue
		}
		switch blocks.Name(b) {
		case blockname.Allow:
			return ruleAllow
		case blockname.Deny:
			return ruleDeny
		}
	}
	return ruleNone
}

// worldBuilder reports whether the player may change what only the makers of a world change, such as what
// an NPC says: an operator in creative mode (measured on BDS 1.26.70).
func (p *Player) worldBuilder() bool {
	return p.mode() == GameModeCreative && p.abilities.Flag(AbilityOperatorCommands)
}

// operatorBlocks is BDS's check that p may use operator blocks: an operator who builds
// instantly and may run commands. Only such a player places, breaks or edits a command or
// structure block.
func (p *Player) operatorBlocks() bool {
	a := &p.abilities
	return a.Flag(AbilityInstantBuild) && a.CommandPermission != CommandPermissionAny && a.Flag(AbilityOperatorCommands)
}
