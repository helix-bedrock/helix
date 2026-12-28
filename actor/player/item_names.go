package player

import "github.com/helix-bedrock/helix/game/item"

// The names items had in this package before they moved to game/item. They stay for plugins.

// BannerLayer is one pattern on a banner, [item.BannerLayer].
type BannerLayer = item.BannerLayer

// Banner is what a banner shows, [item.Banner].
type Banner = item.Banner

// BannerPattern is a pattern looms can draw, [item.BannerPattern].
type BannerPattern = item.BannerPattern

// BannerTable is what banners and looms read, [item.BannerTable]. Change it in Setup through
// [Setup.EditBanners].
type BannerTable = item.BannerTable

// The type a banner is saved with.
const (
	// BannerTypeTag holds what kind of banner it is: BannerNormal or BannerOminous.
	BannerTypeTag = item.BannerTypeTag
	// BannerNormal is any banner made by players.
	BannerNormal = item.BannerNormal
	// BannerOminous is the illager banner: no loom changes it.
	BannerOminous = item.BannerOminous
)

// StarShape is the shape of a firework star's explosion, [item.StarShape].
type StarShape = item.StarShape

// The shapes of a firework star.
const (
	// StarSmallBall is a small ball.
	StarSmallBall = item.StarSmallBall
	// StarLargeBall is a large ball, made with a fire charge.
	StarLargeBall = item.StarLargeBall
	// StarStar is a star, made with a gold nugget.
	StarStar = item.StarStar
	// StarCreeper is a creeper's face, made with any mob head.
	StarCreeper = item.StarCreeper
	// StarBurst is a burst, made with a feather.
	StarBurst = item.StarBurst
)

// The tags of firework stars and rockets.
const (
	// StarShapeTag holds an explosion's StarShape.
	StarShapeTag = item.StarShapeTag
	// RocketTag is a rocket's own compound.
	RocketTag = item.RocketTag
	// RocketExplosionsTag is the list of explosions in a rocket's compound.
	RocketExplosionsTag = item.RocketExplosionsTag
)

// FoodEffect is an effect a food may give, [item.FoodEffect].
type FoodEffect = item.FoodEffect

// FoodItem is what eating an item does, [item.Food].
type FoodItem = item.Food

// The enchantments vanilla's systems read, by ID.
const (
	// EnchantProtection takes a share off every hit.
	EnchantProtection = item.EnchantProtection
	// EnchantFireProtection takes a share off fire's damage.
	EnchantFireProtection = item.EnchantFireProtection
	// EnchantFeatherFalling takes a share off a fall's damage.
	EnchantFeatherFalling = item.EnchantFeatherFalling
	// EnchantBlastProtection takes a share off an explosion's damage.
	EnchantBlastProtection = item.EnchantBlastProtection
	// EnchantProjectileProtection takes a share off a projectile's damage.
	EnchantProjectileProtection = item.EnchantProjectileProtection
	// EnchantThorns hurts who hits the wearer.
	EnchantThorns = item.EnchantThorns
	// EnchantAquaAffinity lifts the slowdown of digging under water.
	EnchantAquaAffinity = item.EnchantAquaAffinity
	// EnchantSharpness adds damage to every hit.
	EnchantSharpness = item.EnchantSharpness
	// EnchantSmite adds damage to hits on undead mobs.
	EnchantSmite = item.EnchantSmite
	// EnchantBane adds damage to hits on arthropods and slows them.
	EnchantBane = item.EnchantBane
	// EnchantKnockback pushes what is hit further.
	EnchantKnockback = item.EnchantKnockback
	// EnchantFireAspect sets what a sword hits on fire.
	EnchantFireAspect = item.EnchantFireAspect
	// EnchantEfficiency makes a tool dig faster.
	EnchantEfficiency = item.EnchantEfficiency
	// EnchantUnbreaking may keep an item from wearing.
	EnchantUnbreaking = item.EnchantUnbreaking
	// EnchantMending repairs an item with the experience picked up.
	EnchantMending = item.EnchantMending
	// EnchantImpaling adds damage to a trident's hits.
	EnchantImpaling = item.EnchantImpaling
	// EnchantRiptide launches the player with the trident.
	EnchantRiptide = item.EnchantRiptide
	// EnchantChanneling calls lightning where a trident hits in a storm.
	EnchantChanneling = item.EnchantChanneling
	// EnchantMultishot makes a crossbow shoot three at once.
	EnchantMultishot = item.EnchantMultishot
	// EnchantPiercing lets a crossbow's arrow go through mobs.
	EnchantPiercing = item.EnchantPiercing
	// EnchantDensity adds damage to a mace's hit by the height fallen.
	EnchantDensity = item.EnchantDensity
	// EnchantBreach makes armour take off less of a mace's hit.
	EnchantBreach = item.EnchantBreach
)

// ItemStack is a stack of items the server holds, [item.Stack]. The client only ever sees
// copies; what it says it holds is never read back.
type ItemStack = item.Stack

// EnchantLevel is an enchantment and its level on an item, [item.Enchant].
type EnchantLevel = item.Enchant

// ItemContents stores big contents of items on their own, [item.Store].
type ItemContents = item.Store

// ItemLock is how an item is locked, [item.Lock].
type ItemLock = item.Lock

// The item locks.
const (
	// ItemUnlocked is no lock.
	ItemUnlocked = item.Unlocked
	// ItemLockedInSlot keeps the item in its slot.
	ItemLockedInSlot = item.LockedInSlot
	// ItemLockedInInventory keeps the item in the player's own slots.
	ItemLockedInInventory = item.LockedInInventory
)

// loadedItem is a saved item read back with a network ID, its big contents handed to the
// writer. Every holder of items loads through it.
func (s *Host) loadedItem(m map[string]any) ItemStack {
	st := withID(item.FromNBT(m), s.nextStackID)
	s.held.OffloadStack(st)
	return st
}

// withID gives a stack that is not empty a new network ID from ids.
func withID(s ItemStack, ids func() int32) ItemStack {
	if !s.Empty() {
		s.NetID = ids()
	}
	return s
}

// freshStack gives a stack a new network ID, or clears it if it is empty.
func (s *Host) freshStack(it ItemStack) ItemStack {
	if it.Empty() {
		return ItemStack{}
	}
	it.NetID = s.nextStackID()
	return it
}

// cloneTag copies a tag so a change does not reach other copies of the stack.
func cloneTag(tag map[string]any) map[string]any {
	out := make(map[string]any, len(tag)+1)
	for k, v := range tag {
		out[k] = v
	}
	return out
}

// splitOne is one item of s as a stack of its own. Its tags are copied, not shared: the
// item left in the hand is worn and renamed in place, and that must not change the one on
// the stand.
func splitOne(s ItemStack) ItemStack {
	s.Count = 1
	if s.Tag != nil {
		s.Tag = item.CloneTag(s.Tag)
	}
	return s
}
