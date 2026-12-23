package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /recipe as BDS 1.26.70 has it: recipe give|take <player> <recipe>, where * is every recipe.

var recipeSpec = command.Spec{
	Name: commandname.Recipe, Permission: command.GameDirectors,
	Overloads: []command.Runnable{recipeGive{}, recipeTake{}},
}

// allRecipes is the word for every recipe.
const allRecipes = "*"

// recipeGiveWord is the word give.
type recipeGiveWord string

// Type is the list's name.
func (recipeGiveWord) Type() string { return commandenum.Give }

// recipeTakeWord is the word take.
type recipeTakeWord string

// Type is the list's name.
func (recipeTakeWord) Type() string { return commandenum.Take }

// unlockableRecipe is a recipe's ID, or allRecipes; any word is read. The server sets its options.
type unlockableRecipe string

// Type is the list's name.
func (unlockableRecipe) Type() string { return command.EnumUnlockableRecipe }

// Dynamic marks a list that may change while the server runs.
func (unlockableRecipe) Dynamic() {}

// recipeGive is /recipe give <player> <recipe>.
type recipeGive struct {
	Give   recipeGiveWord
	Player command.TargetsOrNone
	Recipe unlockableRecipe
}

// recipeTake is /recipe take <player> <recipe>.
type recipeTake struct {
	Take   recipeTakeWord
	Player command.TargetsOrNone
	Recipe unlockableRecipe
}

// Run unlocks the recipe for every player.
func (c recipeGive) Run(src command.Source, out *command.Output) {
	list, ok := recipePlayers(out, c.Player.List)
	if !ok {
		return
	}
	id := string(c.Recipe)
	if id == allRecipes {
		onEach(src, out, list, func(p *player.Player) (string, []string, bool) {
			p.UnlockAllRecipes()
			return messagekey.CommandsRecipesUnlockedAllRecipes, []string{p.Name()}, true
		})
		return
	}
	if !unlockable(src, out, id) {
		return
	}
	onEach(src, out, list, func(p *player.Player) (string, []string, bool) {
		if !p.UnlockRecipe(id) {
			return messagekey.CommandsRecipesPlayerHasRecipe, []string{p.Name(), id}, false
		}
		return messagekey.CommandsRecipesUnlockedRecipe, []string{p.Name(), id}, true
	})
}

// Run takes the recipe away from every player.
func (c recipeTake) Run(src command.Source, out *command.Output) {
	list, ok := recipePlayers(out, c.Player.List)
	if !ok {
		return
	}
	id := string(c.Recipe)
	if id == allRecipes {
		onEach(src, out, list, func(p *player.Player) (string, []string, bool) {
			p.LockAllRecipes()
			return messagekey.CommandsRecipesRemovedAllRecipes, []string{p.Name()}, true
		})
		return
	}
	if !unlockable(src, out, id) {
		return
	}
	onEach(src, out, list, func(p *player.Player) (string, []string, bool) {
		if !p.LockRecipe(id) {
			return messagekey.CommandsRecipesPlayerDoesNotHaveRecipe, []string{p.Name(), id}, false
		}
		return messagekey.CommandsRecipesRemovedRecipe, []string{p.Name(), id}, true
	})
}

// recipePlayers is the command's players; with nobody BDS answers twice.
func recipePlayers(out *command.Output, targets []command.Target) ([]*player.Player, bool) {
	list, ok := onlyPlayers(out, targets)
	if len(targets) == 0 {
		out.Fail(command.KeyNoPlayer)
	}
	return list, ok
}

// unlockable reports whether a recipe can be unlocked, failing with BDS's line when there is
// none with that ID or nothing unlocks it.
func unlockable(src command.Source, out *command.Output, id string) bool {
	h, ok := hostOf(src, out)
	if !ok {
		return false
	}
	table := h.Recipes()
	switch {
	case table.Unlocks().Can(id):
		return true
	case table.Has(id):
		out.Fail(messagekey.CommandsRecipesNotUnlockable)
	default:
		out.Fail(messagekey.CommandsRecipesNotFound)
	}
	return false
}
