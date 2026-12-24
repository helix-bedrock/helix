package item

// The enchantments vanilla's systems read, by the ID an item saves them under. What an enchantment
// does, its levels and what it goes on are its entry in the server's table.
const (
	// EnchantProtection takes a share off every hit.
	EnchantProtection int16 = 0
	// EnchantFireProtection takes a share off fire's damage.
	EnchantFireProtection int16 = 1
	// EnchantFeatherFalling takes a share off a fall's damage.
	EnchantFeatherFalling int16 = 2
	// EnchantBlastProtection takes a share off an explosion's damage.
	EnchantBlastProtection int16 = 3
	// EnchantProjectileProtection takes a share off a projectile's damage.
	EnchantProjectileProtection int16 = 4
	// EnchantThorns hurts who hits the wearer.
	EnchantThorns int16 = 5
	// EnchantRespiration makes air last longer under water.
	EnchantRespiration int16 = 6
	// EnchantDepthStrider makes walking under water faster.
	EnchantDepthStrider int16 = 7
	// EnchantAquaAffinity lifts the slowdown of digging under water.
	EnchantAquaAffinity int16 = 8
	// EnchantSharpness adds damage to every hit.
	EnchantSharpness int16 = 9
	// EnchantSmite adds damage to hits on undead mobs.
	EnchantSmite int16 = 10
	// EnchantBane, Bane of Arthropods, adds damage to hits on arthropods and slows them.
	EnchantBane int16 = 11
	// EnchantKnockback pushes what is hit further.
	EnchantKnockback int16 = 12
	// EnchantFireAspect sets what a sword hits on fire.
	EnchantFireAspect int16 = 13
	// EnchantLooting makes killed mobs drop more.
	EnchantLooting int16 = 14
	// EnchantEfficiency makes a tool dig faster.
	EnchantEfficiency int16 = 15
	// EnchantSilkTouch makes a dug block drop itself.
	EnchantSilkTouch int16 = 16
	// EnchantUnbreaking may keep an item from wearing.
	EnchantUnbreaking int16 = 17
	// EnchantFortune makes dug blocks drop more.
	EnchantFortune int16 = 18
	// EnchantPower adds damage to a bow's arrows.
	EnchantPower int16 = 19
	// EnchantPunch makes a bow's arrows push further.
	EnchantPunch int16 = 20
	// EnchantFlame sets a bow's arrows on fire.
	EnchantFlame int16 = 21
	// EnchantInfinity lets a bow shoot without using up plain arrows.
	EnchantInfinity int16 = 22
	// EnchantLuckOfTheSea makes better catches likelier while fishing.
	EnchantLuckOfTheSea int16 = 23
	// EnchantLure makes fish bite sooner.
	EnchantLure int16 = 24
	// EnchantFrostWalker freezes the water its wearer walks over.
	EnchantFrostWalker int16 = 25
	// EnchantMending repairs an item with the experience picked up.
	EnchantMending int16 = 26
	// EnchantBinding, a curse, keeps worn armour on.
	EnchantBinding int16 = 27
	// EnchantVanishing, a curse, destroys the item when its holder dies.
	EnchantVanishing int16 = 28
	// EnchantImpaling adds damage to a trident's hits.
	EnchantImpaling int16 = 29
	// EnchantRiptide launches the player with the trident.
	EnchantRiptide int16 = 30
	// EnchantLoyalty brings a thrown trident back.
	EnchantLoyalty int16 = 31
	// EnchantChanneling calls lightning where a trident hits in a storm.
	EnchantChanneling int16 = 32
	// EnchantMultishot makes a crossbow shoot three at once.
	EnchantMultishot int16 = 33
	// EnchantPiercing lets a crossbow's arrow go through mobs.
	EnchantPiercing int16 = 34
	// EnchantDensity adds damage to a mace's hit by the height fallen.
	EnchantDensity int16 = 39
	// EnchantBreach makes armour take off less of a mace's hit.
	EnchantBreach int16 = 40
)
