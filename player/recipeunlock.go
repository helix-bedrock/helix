package player

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// The NBT names of the recipes a player unlocked, as BDS saves them.
const (
	tagRecipeUnlocking = "recipe_unlocking"
	tagUsedContexts    = "used_contexts"
	tagUnlockedRecipes = "unlocked_recipes"
)

// recipeContexts are the things other than items that unlocked a player's recipes: each does so
// once, until a recipe is taken away. The bits are BDS's, which saves them.
type recipeContexts int32

const (
	// contextAlways is what every player has.
	contextAlways recipeContexts = 1 << protocol.RecipeUnlockContextAlwaysUnlocked
	// contextWater is having been in water.
	contextWater recipeContexts = 1 << protocol.RecipeUnlockContextPlayerInWater
	// contextManyItems is having carried crafting.ManyItemSlots stacks.
	contextManyItems recipeContexts = 1 << protocol.RecipeUnlockContextPlayerHasManyItems
)

// recipeUnlocking is which recipes a player unlocked, for its recipe book. Unlocking goes on
// whatever the recipesunlock game rule says, as with BDS: the rule only tells the client whether
// to hide the others. Runs: the player's region.
type recipeUnlocking struct {
	// ids are the unlocked recipes. One the server does not know is kept, as with BDS.
	ids map[string]struct{}
	// used are the contexts that did their work.
	used recipeContexts
	// told is set once the client has the list, after which it is told of changes.
	told bool
	// waiting are slots changed before the client was in the world.
	waiting uint64
	// saved is ids as the save has them, nil when ids changed.
	saved []any
	// found is reused for the recipes one tick unlocks.
	found []int32
}

// loadRecipeUnlocking reads the unlocked recipes from the save.
func (p *Player) loadRecipeUnlocking(data map[string]any) {
	u := &p.unlocking
	tag, ok := data[tagRecipeUnlocking].(map[string]any)
	if !ok {
		return
	}
	used, _ := tag[tagUsedContexts].(int32)
	list, _ := tag[tagUnlockedRecipes].([]any)
	u.used, u.saved, u.ids = recipeContexts(used), nil, make(map[string]struct{}, len(list))
	for _, v := range list {
		if id, ok := v.(string); ok {
			u.ids[id] = struct{}{}
		}
	}
}

// saveRecipeUnlocking writes the unlocked recipes to the save.
func (p *Player) saveRecipeUnlocking(data map[string]any) {
	u := &p.unlocking
	if u.saved == nil {
		u.saved = make([]any, 0, len(u.ids))
		for _, id := range slices.Sorted(maps.Keys(u.ids)) {
			u.saved = append(u.saved, id)
		}
	}
	data[tagRecipeUnlocking] = map[string]any{tagUsedContexts: int32(u.used), tagUnlockedRecipes: u.saved}
}

// add unlocks a recipe, false when it was.
func (u *recipeUnlocking) add(id string) bool {
	if _, had := u.ids[id]; had {
		return false
	}
	if u.ids == nil {
		u.ids = map[string]struct{}{}
	}
	u.ids[id], u.saved = struct{}{}, nil
	return true
}

// unlock unlocks the recipes of table entries, and tells the client of the new ones in a packet
// of type kind. recipes is sorted in place.
func (p *Player) unlock(of *crafting.Unlocks, recipes []int32, kind uint32) {
	slices.Sort(recipes)
	var fresh []string
	for i, r := range recipes {
		if i > 0 && r == recipes[i-1] {
			continue
		}
		if id := of.ID(r); p.unlocking.add(id) {
			fresh = append(fresh, id)
		}
	}
	if len(fresh) > 0 && p.unlocking.told {
		p.send(&packet.UnlockedRecipes{UnlockType: kind, Recipes: fresh})
	}
}

// tickRecipeUnlocking unlocks what the slots changed this tick (a bit for each of the main
// inventory) and the player's surroundings unlock, all in one packet. The first tick looks at
// every slot, since each comes new. Runs: the player's region, at the end of its tick.
func (p *Player) tickRecipeUnlocking(changed uint64) {
	u := &p.unlocking
	if !p.initialised.Load() {
		u.waiting |= changed
		return
	}
	changed |= u.waiting
	u.waiting = 0
	water := u.used&contextWater == 0 && p.InWater()
	if changed == 0 && u.told && u.used&contextAlways != 0 && !water {
		return
	}
	of := p.s.Recipes().Unlocks()
	if u.used&contextAlways == 0 {
		u.used |= contextAlways
		p.unlock(of, append(u.found[:0], of.Always()...), packet.UnlockedRecipesTypeInitiallyUnlocked)
	}
	if !u.told {
		u.told = true
		p.send(&packet.UnlockedRecipes{UnlockType: packet.UnlockedRecipesTypeInitiallyUnlocked, Recipes: slices.Sorted(maps.Keys(u.ids))})
	}
	found := u.found[:0]
	if water {
		u.used |= contextWater
		found = append(found, of.InWater()...)
	}
	if changed != 0 && p.mode() != GameModeSpectator {
		found = p.appendUnlockedByItems(found, of, changed)
	}
	if u.found = found; len(found) > 0 {
		p.unlock(of, found, packet.UnlockedRecipesTypeNewlyUnlocked)
	}
}

// appendUnlockedByItems appends what the stacks in the changed slots of the main inventory unlock,
// and how many slots are filled.
func (p *Player) appendUnlockedByItems(dst []int32, of *crafting.Unlocks, changed uint64) []int32 {
	filled := 0
	for i := range p.inventory.main {
		s := &p.inventory.main[i]
		if s.Empty() {
			continue
		}
		filled++
		if changed&(1<<i) == 0 {
			continue
		}
		if t, ok := p.s.reg.Items.ByName(s.Name); ok {
			dst = of.AppendByItem(dst, crafting.Item{Name: s.Name, Meta: s.Meta, Tags: t.Tags}, int32(t.ID))
		}
	}
	if filled >= crafting.ManyItemSlots && p.unlocking.used&contextManyItems == 0 {
		p.unlocking.used |= contextManyItems
		dst = append(dst, of.ManyItems()...)
	}
	return dst
}

// RecipeUnlocked reports whether the player unlocked the recipe with an ID. Runs: the player's
// region.
func (p *Player) RecipeUnlocked(id string) bool {
	_, ok := p.unlocking.ids[id]
	return ok
}

// UnlockRecipe unlocks a recipe in the player's recipe book, as /recipe give does. It reports
// false when it was unlocked already, and for one that cannot be. Runs: the player's region.
func (p *Player) UnlockRecipe(id string) bool {
	if !p.s.Recipes().Unlocks().Can(id) || !p.unlocking.add(id) {
		return false
	}
	p.sendRecipeUnlock(packet.UnlockedRecipesTypeNewlyUnlocked, id)
	return true
}

// UnlockAllRecipes unlocks every recipe that can be, as /recipe give with a star does. Runs: the
// player's region.
func (p *Player) UnlockAllRecipes() {
	of := p.s.Recipes().Unlocks()
	p.unlock(of, slices.Clone(of.All()), packet.UnlockedRecipesTypeNewlyUnlocked)
}

// LockRecipe takes an unlocked recipe away, as /recipe take does, false when the player does not
// have it. As with BDS, one that every player has comes back at the end of the tick, and one
// unlocked by being somewhere is unlocked again there. Runs: the player's region.
func (p *Player) LockRecipe(id string) bool {
	if !p.RecipeUnlocked(id) {
		return false
	}
	u := &p.unlocking
	delete(u.ids, id)
	u.saved, u.used = nil, 0
	p.sendRecipeUnlock(packet.UnlockedRecipesTypeRemoveUnlocked, id)
	return true
}

// LockAllRecipes takes every unlocked recipe away but those every player has. Runs: the player's
// region.
func (p *Player) LockAllRecipes() {
	u := &p.unlocking
	clear(u.ids)
	u.saved, u.used = nil, 0
	p.sendRecipeUnlock(packet.UnlockedRecipesTypeRemoveAllUnlocked)
}

// sendRecipeUnlock tells the client of recipes unlocked or taken, once it has the list.
func (p *Player) sendRecipeUnlock(kind uint32, ids ...string) {
	if p.unlocking.told {
		p.send(&packet.UnlockedRecipes{UnlockType: kind, Recipes: ids})
	}
}

// mayCraftLocked reports whether the dolimitedcrafting game rule lets the player craft a recipe:
// one it unlocked, or that nothing unlocks. Helix's own rule, beyond BDS, which leaves this to
// the client: the client already refuses such a craft. Creative is let through.
func (p *Player) mayCraftLocked(r *crafting.Recipe) bool {
	if !p.s.rules().DoLimitedCrafting || p.RecipeUnlocked(r.ID) || p.mode() == GameModeCreative {
		return true
	}
	return !p.s.Recipes().Unlocks().Can(r.ID)
}
