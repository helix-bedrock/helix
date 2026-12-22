package player

import (
	"slices"

	"github.com/google/uuid"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// sherdPotRecipe is the UUID BDS sends the decorated pot recipe under in CraftingData.
var sherdPotRecipe = uuid.UUID{0x68, 0x5a, 0x74, 0x2a, 0xc4, 0x2e, 0x4a, 0x4e, 0x88, 0xea, 0x5e, 0xb8, 0x3f, 0xc9, 0x8e, 0x5b}

// tagPotSherds is the item tag of what may be a side of a decorated pot: the sherds and brick.
const tagPotSherds = "minecraft:decorated_pot_sherds"

// CraftPotFunc is the decorated pot four sherds or bricks crafted together make; no item
// refuses the craft. The grid's items are read from the server's slots.
type CraftPotFunc func(p *Player, grid []ItemStack) ItemStack

// CraftPotEvent fires when a decorated pot craft has passed the CraftPot system. Cancel
// refuses it; changing Result changes what the player gets. Runs: owner of the player's
// entity.
type CraftPotEvent struct {
	Cancellable
	// Player is who crafts.
	Player *Player
	// Sherds are the items of the pot's sides: back, left, right, front.
	Sherds [decoratedPotSherds]string
	// Result is the pot the player gets.
	Result ItemStack
}

// OnCraftPot listens to players crafting decorated pots from sherds and bricks.
func OnCraftPot(s *Setup, fn func(e *CraftPotEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.craftPotEv, fn, p, opts...)
}

// potSides reads a pot's sides from a grid as BDS's recipe does: only a 3x3 grid, a sherd or
// brick in the middle of each edge and nothing in the corners and the centre.
func (p *Player) potSides(grid []ItemStack) (sides [decoratedPotSherds]string, ok bool) {
	if len(grid) != largeGridSize {
		return sides, false
	}
	for i, it := range grid {
		if i%2 == 0 {
			if !it.Empty() {
				return sides, false
			}
			continue
		}
		if it.Empty() || !slices.Contains(p.s.craftItem(it).Tags, tagPotSherds) {
			return sides, false
		}
		sides[i/2] = it.Name
	}
	return sides, true
}

// vanillaCraftPot is BDS's assemble: one pot carrying the names of its sides, or a plain one
// if all four are bricks.
func vanillaCraftPot(p *Player, grid []ItemStack) ItemStack {
	sides, ok := p.potSides(grid)
	if !ok {
		return ItemStack{}
	}
	pot := ItemStack{Name: blockname.DecoratedPot, Count: 1}
	if sides == [...]string{itemname.Brick, itemname.Brick, itemname.Brick, itemname.Brick} {
		return pot
	}
	list := make([]any, len(sides))
	for i, name := range sides {
		list[i] = name
	}
	return withTag(pot, decoratedPotSherdsTag, list)
}

// craftPotResult runs the CraftPot system and its event for a grid, with the stack request
// status.
func (p *Player) craftPotResult(grid []ItemStack) (ItemStack, uint8) {
	g := p.s.game
	result := g.sys.CraftPot(p, grid)
	if result.Empty() {
		return result, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems
	}
	if !g.craftPotEv.Has() {
		return result, protocol.ItemStackResponseStatusOK
	}
	sides, _ := p.potSides(grid)
	e := CraftPotEvent{Player: p, Sherds: sides, Result: result}
	g.craftPotEv.fire(&e)
	return specialEventResult(e.Cancelled(), e.Result)
}
