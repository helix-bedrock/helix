package player

import "github.com/helix-bedrock/helix/server/plugin"

// systemsDraft is one owner's view of the Systems while it sets up, so that what it replaced
// is known once another's turn comes.
type systemsDraft struct {
	owner string
	by    *plugin.Owner
	below Systems
	sys   *Systems
}

// Systems returns the steps of the game to replace or wrap. What a plugin replaces is put back
// while the plugin is off, also in the middle of others that wrap it. Not usable after the
// Setup froze, nor after another plugin asked for them.
func (s *Setup) Systems() *Systems {
	if s.h.frozen {
		return &Systems{}
	}
	g := s.h.game
	if s.owner == vanillaOwner {
		g.commitSystems()
		return &g.sys
	}
	if g.draft == nil || g.draft.owner != s.owner {
		g.commitSystems()
		sys := g.sys
		g.draft = &systemsDraft{owner: s.owner, by: s.ownerState(), below: g.sys, sys: &sys}
	}
	return g.draft.sys
}

// commitSystems makes the owner's changes so far what the next one sees.
func (g *gameState) commitSystems() {
	d := g.draft
	if d == nil {
		return
	}
	g.draft = nil
	systemsOver(d.by, d.sys, &d.below)
	if v := d.sys.ItemLifetime; v != d.below.ItemLifetime {
		g.itemLifetime.Set(d.by, "lifetime", func(p *int32) { *p = v })
	}
	g.sys = *d.sys
}

// systemsOver puts the steps a plugin replaced over those below it.
func systemsOver(by *plugin.Owner, s, below *Systems) {
	s.EnchantOptions = over3r(by, s.EnchantOptions, below.EnchantOptions)
	s.EnchantRequire = over3r(by, s.EnchantRequire, below.EnchantRequire)
	s.Bookshelves = over3r(by, s.Bookshelves, below.Bookshelves)
	s.Anvil = over4r(by, s.Anvil, below.Anvil)
	s.AnvilWear = over3(by, s.AnvilWear, below.AnvilWear)
	s.Grindstone = over3r(by, s.Grindstone, below.Grindstone)
	s.Loom = over2r(by, s.Loom, below.Loom)
	s.ShieldBanner = over2r(by, s.ShieldBanner, below.ShieldBanner)
	s.CraftRepair = over2r(by, s.CraftRepair, below.CraftRepair)
	s.CraftPot = over2r(by, s.CraftPot, below.CraftPot)
	s.BlockPermission = over4r(by, s.BlockPermission, below.BlockPermission)
	s.BreakStart = over3r(by, s.BreakStart, below.BreakStart)
	s.BreakTime = over1r(by, s.BreakTime, below.BreakTime)
	s.ToolSpeed = over1r(by, s.ToolSpeed, below.ToolSpeed)
	s.BreakTick = over1(by, s.BreakTick, below.BreakTick)
	s.BreakFinish = over2r(by, s.BreakFinish, below.BreakFinish)
	s.Wear = over1r(by, s.Wear, below.Wear)
	s.Drops = over3rr(by, s.Drops, below.Drops)
	s.PlaceState = over1rr(by, s.PlaceState, below.PlaceState)
	s.PlaceCheck = over1r(by, s.PlaceCheck, below.PlaceCheck)
	s.Place = over1r(by, s.Place, below.Place)
	s.UseBlock = over1r(by, s.UseBlock, below.UseBlock)
	s.MoveFlags = over2(by, s.MoveFlags, below.MoveFlags)
	s.Jump = over1(by, s.Jump, below.Jump)
	s.Fall = over2(by, s.Fall, below.Fall)
	s.FallDamage = over2(by, s.FallDamage, below.FallDamage)
	s.MoveCost = over2r(by, s.MoveCost, below.MoveCost)
	s.StartGlide = over1r(by, s.StartGlide, below.StartGlide)
	s.GlideTick = over1(by, s.GlideTick, below.GlideTick)
	s.GlideCrash = over3(by, s.GlideCrash, below.GlideCrash)
	s.Firework = over2(by, s.Firework, below.Firework)
	s.Hurt = over3r(by, s.Hurt, below.Hurt)
	s.TakeHit = over1r(by, s.TakeHit, below.TakeHit)
	s.HitParts = over1(by, s.HitParts, below.HitParts)
	s.Exhaust = over2(by, s.Exhaust, below.Exhaust)
	s.FoodTick = over1(by, s.FoodTick, below.FoodTick)
	s.Die = over2(by, s.Die, below.Die)
	s.Explode = over3r(by, s.Explode, below.Explode)
	s.Respawn = over2(by, s.Respawn, below.Respawn)
	s.FurnaceFuel = over2r(by, s.FurnaceFuel, below.FurnaceFuel)
	s.FurnaceResult = over2rr(by, s.FurnaceResult, below.FurnaceResult)
	s.FurnaceXP = over2r(by, s.FurnaceXP, below.FurnaceXP)
	s.BrewFuel = over2r(by, s.BrewFuel, below.BrewFuel)
	s.BrewResult = over3rr(by, s.BrewResult, below.BrewResult)
	s.OutOfWorld = over2r(by, s.OutOfWorld, below.OutOfWorld)
	s.Void = over2(by, s.Void, below.Void)
	s.ShieldUp = over1r(by, s.ShieldUp, below.ShieldUp)
	s.ShieldBlock = over3r(by, s.ShieldBlock, below.ShieldBlock)
	s.Totem = over2r(by, s.Totem, below.Totem)
	s.Attack = over2r(by, s.Attack, below.Attack)
	s.AttackParts = over2r(by, s.AttackParts, below.AttackParts)
	s.Knockback = over3(by, s.Knockback, below.Knockback)
	s.UseItem = over2r(by, s.UseItem, below.UseItem)
	s.EquipArmor = over2r(by, s.EquipArmor, below.EquipArmor)
	s.FoodOf = over2rr(by, s.FoodOf, below.FoodOf)
	s.Eat = over3(by, s.Eat, below.Eat)
	s.DropItem = over3r(by, s.DropItem, below.DropItem)
	s.PickUp = over2(by, s.PickUp, below.PickUp)
	s.StructureMob = over3r(by, s.StructureMob, below.StructureMob)
	s.StructureCart = over3r(by, s.StructureCart, below.StructureCart)
}
