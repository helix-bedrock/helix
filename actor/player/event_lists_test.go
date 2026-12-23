package player

import "testing"

// Every On function registers into the list the frozen gameplay fires, and turning the
// plugin off silences each one: no event is left out when the Setup is frozen.
func TestEveryEventFires(t *testing.T) {
	s, err := NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	ps := s.As("test")
	ran := map[string]int{}
	must := func(name string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	must("OnAnvil", OnAnvil(ps, func(*AnvilEvent) { ran["OnAnvil"]++ }, Normal))
	must("OnArmorEquip", OnArmorEquip(ps, func(*ArmorEquipEvent) { ran["OnArmorEquip"]++ }, Normal))
	must("OnAttack", OnAttack(ps, func(*AttackEvent) { ran["OnAttack"]++ }, Normal))
	must("OnBedEnter", OnBedEnter(ps, func(*BedEnterEvent) { ran["OnBedEnter"]++ }, Normal))
	must("OnBedLeave", OnBedLeave(ps, func(*BedLeaveEvent) { ran["OnBedLeave"]++ }, Normal))
	must("OnBlockBreak", OnBlockBreak(ps, func(*BlockBreakEvent) { ran["OnBlockBreak"]++ }, Normal))
	must("OnBlockBurn", OnBlockBurn(ps, func(*BlockBurnEvent) { ran["OnBlockBurn"]++ }, Normal))
	must("OnBlockDispense", OnBlockDispense(ps, func(*BlockDispenseEvent) { ran["OnBlockDispense"]++ }, Normal))
	must("OnBlockDrops", OnBlockDrops(ps, func(*BlockDropsEvent) { ran["OnBlockDrops"]++ }, Normal))
	must("OnBlockFade", OnBlockFade(ps, func(*BlockFadeEvent) { ran["OnBlockFade"]++ }, Normal))
	must("OnBlockFall", OnBlockFall(ps, func(*BlockFallEvent) { ran["OnBlockFall"]++ }, Normal))
	must("OnBlockFertilize", OnBlockFertilize(ps, func(*BlockFertilizeEvent) { ran["OnBlockFertilize"]++ }, Normal))
	must("OnBlockForm", OnBlockForm(ps, func(*BlockFormEvent) { ran["OnBlockForm"]++ }, Normal))
	must("OnBlockFromTo", OnBlockFromTo(ps, func(*BlockFromToEvent) { ran["OnBlockFromTo"]++ }, Normal))
	must("OnBlockGrow", OnBlockGrow(ps, func(*BlockGrowEvent) { ran["OnBlockGrow"]++ }, Normal))
	must("OnBlockIgnite", OnBlockIgnite(ps, func(*BlockIgniteEvent) { ran["OnBlockIgnite"]++ }, Normal))
	must("OnBlockPlace", OnBlockPlace(ps, func(*BlockPlaceEvent) { ran["OnBlockPlace"]++ }, Normal))
	must("OnBlockSpread", OnBlockSpread(ps, func(*BlockSpreadEvent) { ran["OnBlockSpread"]++ }, Normal))
	must("OnBlockUse", OnBlockUse(ps, func(*BlockUseEvent) { ran["OnBlockUse"]++ }, Normal))
	must("OnBookEdit", OnBookEdit(ps, func(*BookEditEvent) { ran["OnBookEdit"]++ }, Normal))
	must("OnBreed", OnBreed(ps, func(*BreedEvent) { ran["OnBreed"]++ }, Normal))
	must("OnBrew", OnBrew(ps, func(*BrewEvent) { ran["OnBrew"]++ }, Normal))
	must("OnBucketEmpty", OnBucketEmpty(ps, func(*BucketEmptyEvent) { ran["OnBucketEmpty"]++ }, Normal))
	must("OnBucketEntity", OnBucketEntity(ps, func(*BucketEntityEvent) { ran["OnBucketEntity"]++ }, Normal))
	must("OnBucketFill", OnBucketFill(ps, func(*BucketFillEvent) { ran["OnBucketFill"]++ }, Normal))
	must("OnCampfireCook", OnCampfireCook(ps, func(*CampfireCookEvent) { ran["OnCampfireCook"]++ }, Normal))
	must("OnChestPair", OnChestPair(ps, func(*ChestPairEvent) { ran["OnChestPair"]++ }, Normal))
	must("OnChestSpill", OnChestSpill(ps, func(*ChestSpillEvent) { ran["OnChestSpill"]++ }, Normal))
	must("OnChunkLoad", OnChunkLoad(ps, func(*ChunkLoadEvent) { ran["OnChunkLoad"]++ }, Normal))
	must("OnChunkUnload", OnChunkUnload(ps, func(*ChunkUnloadEvent) { ran["OnChunkUnload"]++ }, Normal))
	must("OnCombust", OnCombust(ps, func(*CombustEvent) { ran["OnCombust"]++ }, Normal))
	must("OnCommand", OnCommand(ps, func(*CommandEvent) { ran["OnCommand"]++ }, Normal))
	must("OnContainerClose", OnContainerClose(ps, func(*ContainerCloseEvent) { ran["OnContainerClose"]++ }, Normal))
	must("OnContainerItem", OnContainerItem(ps, func(*ContainerItemEvent) { ran["OnContainerItem"]++ }, Normal))
	must("OnContainerTransfer", OnContainerTransfer(ps, func(*ContainerTransferEvent) { ran["OnContainerTransfer"]++ }, Normal))
	must("OnContainerPickup", OnContainerPickup(ps, func(*ContainerPickupEvent) { ran["OnContainerPickup"]++ }, Normal))
	must("OnContainerOpen", OnContainerOpen(ps, func(*ContainerOpenEvent) { ran["OnContainerOpen"]++ }, Normal))
	must("OnCraft", OnCraft(ps, func(*CraftEvent) { ran["OnCraft"]++ }, Normal))
	must("OnCraftRepair", OnCraftRepair(ps, func(*CraftRepairEvent) { ran["OnCraftRepair"]++ }, Normal))
	must("OnCraftPot", OnCraftPot(ps, func(*CraftPotEvent) { ran["OnCraftPot"]++ }, Normal))
	must("OnDeath", OnDeath(ps, func(*DeathEvent) { ran["OnDeath"]++ }, Normal))
	must("OnDimensionChange", OnDimensionChange(ps, func(*DimensionChangeEvent) { ran["OnDimensionChange"]++ }, Normal))
	must("OnDismount", OnDismount(ps, func(*DismountEvent) { ran["OnDismount"]++ }, Normal))
	must("OnEffect", OnEffect(ps, func(*EffectEvent) { ran["OnEffect"]++ }, Normal))
	must("OnEmote", OnEmote(ps, func(*EmoteEvent) { ran["OnEmote"]++ }, Normal))
	must("OnEnchant", OnEnchant(ps, func(*EnchantEvent) { ran["OnEnchant"]++ }, Normal))
	must("OnEnchantOptions", OnEnchantOptions(ps, func(*EnchantOptionsEvent) { ran["OnEnchantOptions"]++ }, Normal))
	must("OnEntityInteract", OnEntityInteract(ps, func(*EntityInteractEvent) { ran["OnEntityInteract"]++ }, Normal))
	must("OnExperience", OnExperience(ps, func(*ExperienceEvent) { ran["OnExperience"]++ }, Normal))
	must("OnExplosion", OnExplosion(ps, func(*ExplosionEvent) { ran["OnExplosion"]++ }, Normal))
	must("OnExplosionHit", OnExplosionHit(ps, func(*ExplosionHitEvent) { ran["OnExplosionHit"]++ }, Normal))
	must("OnExplosionStart", OnExplosionStart(ps, func(*ExplosionStartEvent) { ran["OnExplosionStart"]++ }, Normal))
	must("OnFirework", OnFirework(ps, func(*FireworkEvent) { ran["OnFirework"]++ }, Normal))
	must("OnFishCatch", OnFishCatch(ps, func(*FishCatchEvent) { ran["OnFishCatch"]++ }, Normal))
	must("OnFly", OnFly(ps, func(*FlyEvent) { ran["OnFly"]++ }, Normal))
	must("OnFood", OnFood(ps, func(*FoodEvent) { ran["OnFood"]++ }, Normal))
	must("OnFurnaceBurn", OnFurnaceBurn(ps, func(*FurnaceBurnEvent) { ran["OnFurnaceBurn"]++ }, Normal))
	must("OnFurnaceSmelt", OnFurnaceSmelt(ps, func(*FurnaceSmeltEvent) { ran["OnFurnaceSmelt"]++ }, Normal))
	must("OnGameMode", OnGameMode(ps, func(*GameModeEvent) { ran["OnGameMode"]++ }, Normal))
	must("OnGlide", OnGlide(ps, func(*GlideEvent) { ran["OnGlide"]++ }, Normal))
	must("OnGrindstone", OnGrindstone(ps, func(*GrindstoneEvent) { ran["OnGrindstone"]++ }, Normal))
	must("OnHangingBreak", OnHangingBreak(ps, func(*HangingBreakEvent) { ran["OnHangingBreak"]++ }, Normal))
	must("OnHangingPlace", OnHangingPlace(ps, func(*HangingPlaceEvent) { ran["OnHangingPlace"]++ }, Normal))
	must("OnHeal", OnHeal(ps, func(*HealEvent) { ran["OnHeal"]++ }, Normal))
	must("OnHeldSlot", OnHeldSlot(ps, func(*HeldSlotEvent) { ran["OnHeldSlot"]++ }, Normal))
	must("OnHit", OnHit(ps, func(*HitEvent) { ran["OnHit"]++ }, Normal))
	must("OnInventoryView", OnInventoryView(ps, func(*InventoryViewEvent) { ran["OnInventoryView"]++ }, Normal))
	must("OnItemBreak", OnItemBreak(ps, func(*ItemBreakEvent) { ran["OnItemBreak"]++ }, Normal))
	must("OnItemDamage", OnItemDamage(ps, func(*ItemDamageEvent) { ran["OnItemDamage"]++ }, Normal))
	must("OnItemDespawn", OnItemDespawn(ps, func(*ItemDespawnEvent) { ran["OnItemDespawn"]++ }, Normal))
	must("OnEntityRemove", OnEntityRemove(ps, func(*EntityRemoveEvent) { ran["OnEntityRemove"]++ }, Normal))
	must("OnItemDrop", OnItemDrop(ps, func(*ItemDropEvent) { ran["OnItemDrop"]++ }, Normal))
	must("OnItemEat", OnItemEat(ps, func(*ItemEatEvent) { ran["OnItemEat"]++ }, Normal))
	must("OnItemLoad", OnItemLoad(ps, func(*ItemLoadEvent) { ran["OnItemLoad"]++ }, Normal))
	must("OnItemMerge", OnItemMerge(ps, func(*ItemMergeEvent) { ran["OnItemMerge"]++ }, Normal))
	must("OnItemPickup", OnItemPickup(ps, func(*ItemPickupEvent) { ran["OnItemPickup"]++ }, Normal))
	must("OnItemSpawn", OnItemSpawn(ps, func(*ItemSpawnEvent) { ran["OnItemSpawn"]++ }, Normal))
	must("OnItemUse", OnItemUse(ps, func(*ItemUseEvent) { ran["OnItemUse"]++ }, Normal))
	must("OnJoin", OnJoin(ps, func(*JoinEvent) { ran["OnJoin"]++ }, Normal))
	must("OnJump", OnJump(ps, func(*JumpEvent) { ran["OnJump"]++ }, Normal))
	must("OnPermissionChange", OnPermissionChange(ps, func(*PermissionChangeEvent) { ran["OnPermissionChange"]++ }, Normal))
	must("OnPermission", OnPermission(ps, func(*PermissionEvent) { ran["OnPermission"]++ }, Normal))
	must("OnKick", OnKick(ps, func(*KickEvent) { ran["OnKick"]++ }, Normal))
	must("OnLeash", OnLeash(ps, func(*LeashEvent) { ran["OnLeash"]++ }, Normal))
	must("OnLightningStrike", OnLightningStrike(ps, func(*LightningStrikeEvent) { ran["OnLightningStrike"]++ }, Normal))
	must("OnLogin", OnLogin(ps, func(*LoginEvent) { ran["OnLogin"]++ }, Normal))
	must("OnLoom", OnLoom(ps, func(*LoomEvent) { ran["OnLoom"]++ }, Normal))
	must("OnMobDeath", OnMobDeath(ps, func(*MobDeathEvent) { ran["OnMobDeath"]++ }, Normal))
	must("OnMobHurt", OnMobHurt(ps, func(*MobHurtEvent) { ran["OnMobHurt"]++ }, Normal))
	must("OnMobSpawn", OnMobSpawn(ps, func(*MobSpawnEvent) { ran["OnMobSpawn"]++ }, Normal))
	must("OnMoistureChange", OnMoistureChange(ps, func(*MoistureChangeEvent) { ran["OnMoistureChange"]++ }, Normal))
	must("OnMount", OnMount(ps, func(*MountEvent) { ran["OnMount"]++ }, Normal))
	must("OnMove", OnMove(ps, func(*MoveEvent) { ran["OnMove"]++ }, Normal))
	must("OnMoveFlag", OnMoveFlag(ps, func(*MoveFlagEvent) { ran["OnMoveFlag"]++ }, Normal))
	must("OnNotePlay", OnNotePlay(ps, func(*NotePlayEvent) { ran["OnNotePlay"]++ }, Normal))
	must("OnPistonExtend", OnPistonExtend(ps, func(*PistonExtendEvent) { ran["OnPistonExtend"]++ }, Normal))
	must("OnPistonRetract", OnPistonRetract(ps, func(*PistonRetractEvent) { ran["OnPistonRetract"]++ }, Normal))
	must("OnPlayerBlock", OnPlayerBlock(ps, func(*PlayerBlockEvent) { ran["OnPlayerBlock"]++ }, Normal))
	must("OnPlayerTotem", OnPlayerTotem(ps, func(*PlayerTotemEvent) { ran["OnPlayerTotem"]++ }, Normal))
	must("OnPortal", OnPortal(ps, func(*PortalEvent) { ran["OnPortal"]++ }, Normal))
	must("OnProjectileHit", OnProjectileHit(ps, func(*ProjectileHitEvent) { ran["OnProjectileHit"]++ }, Normal))
	must("OnProjectileLaunch", OnProjectileLaunch(ps, func(*ProjectileLaunchEvent) { ran["OnProjectileLaunch"]++ }, Normal))
	must("OnQuit", OnQuit(ps, func(*QuitEvent) { ran["OnQuit"]++ }, Normal))
	must("OnRaidStart", OnRaidStart(ps, func(*RaidStartEvent) { ran["OnRaidStart"]++ }, Normal))
	must("OnRaidWave", OnRaidWave(ps, func(*RaidWaveEvent) { ran["OnRaidWave"]++ }, Normal))
	must("OnRaidEnd", OnRaidEnd(ps, func(*RaidEndEvent) { ran["OnRaidEnd"]++ }, Normal))
	must("OnRespawn", OnRespawn(ps, func(*RespawnEvent) { ran["OnRespawn"]++ }, Normal))
	must("OnShieldBanner", OnShieldBanner(ps, func(*ShieldBannerEvent) { ran["OnShieldBanner"]++ }, Normal))
	must("OnSignEdit", OnSignEdit(ps, func(*SignEditEvent) { ran["OnSignEdit"]++ }, Normal))
	must("OnSkinChange", OnSkinChange(ps, func(*SkinChangeEvent) { ran["OnSkinChange"]++ }, Normal))
	must("OnSmith", OnSmith(ps, func(*SmithEvent) { ran["OnSmith"]++ }, Normal))
	must("OnSpawnSet", OnSpawnSet(ps, func(*SpawnSetEvent) { ran["OnSpawnSet"]++ }, Normal))
	must("OnStructureGrow", OnStructureGrow(ps, func(*StructureGrowEvent) { ran["OnStructureGrow"]++ }, Normal))
	must("OnSwing", OnSwing(ps, func(*SwingEvent) { ran["OnSwing"]++ }, Normal))
	must("OnTNTPrime", OnTNTPrime(ps, func(*TNTPrimeEvent) { ran["OnTNTPrime"]++ }, Normal))
	must("OnTame", OnTame(ps, func(*TameEvent) { ran["OnTame"]++ }, Normal))
	must("OnTeleport", OnTeleport(ps, func(*TeleportEvent) { ran["OnTeleport"]++ }, Normal))
	must("OnThunderChange", OnThunderChange(ps, func(*ThunderChangeEvent) { ran["OnThunderChange"]++ }, Normal))
	must("OnTickState", OnTickState(ps, func(*TickStateEvent) { ran["OnTickState"]++ }, Normal))
	must("OnTimeSkip", OnTimeSkip(ps, func(*TimeSkipEvent) { ran["OnTimeSkip"]++ }, Normal))
	must("OnTrade", OnTrade(ps, func(*TradeEvent) { ran["OnTrade"]++ }, Normal))
	must("OnUnleash", OnUnleash(ps, func(*UnleashEvent) { ran["OnUnleash"]++ }, Normal))
	must("OnVehicleDamage", OnVehicleDamage(ps, func(*VehicleDamageEvent) { ran["OnVehicleDamage"]++ }, Normal))
	must("OnVehicleDestroy", OnVehicleDestroy(ps, func(*VehicleDestroyEvent) { ran["OnVehicleDestroy"]++ }, Normal))
	must("OnVoid", OnVoid(ps, func(*VoidEvent) { ran["OnVoid"]++ }, Normal))
	must("OnWeatherChange", OnWeatherChange(ps, func(*WeatherChangeEvent) { ran["OnWeatherChange"]++ }, Normal))
	g, err := s.freezeGameplay()
	if err != nil {
		t.Fatal(err)
	}
	s.h.owners.OnChange(g.refreshPlugins)
	fire := func() {
		g.anvilEv.fire(&AnvilEvent{})
		g.armorEquipEv.fire(&ArmorEquipEvent{})
		g.breakEv.fire(&BlockBreakEvent{})
		g.dropsEv.fire(&BlockDropsEvent{})
		g.blockFallEv.fire(&BlockFallEvent{})
		g.placeEv.fire(&BlockPlaceEvent{})
		g.useEv.fire(&BlockUseEvent{})
		g.brewEv.fire(&BrewEvent{})
		g.campfireCookEv.fire(&CampfireCookEvent{})
		g.chestPairEv.fire(&ChestPairEvent{})
		g.chestSpillEv.fire(&ChestSpillEvent{})
		g.containerCloseEv.fire(&ContainerCloseEvent{})
		g.containerItemEv.fire(&ContainerItemEvent{})
		g.containerTransferEv.fire(&ContainerTransferEvent{})
		g.containerPickupEv.fire(&ContainerPickupEvent{})
		g.containerOpenEv.fire(&ContainerOpenEvent{})
		g.craftEv.fire(&CraftEvent{})
		g.craftRepairEv.fire(&CraftRepairEvent{})
		g.craftPotEv.fire(&CraftPotEvent{})
		g.deathEv.fire(&DeathEvent{})
		g.enchantEv.fire(&EnchantEvent{})
		g.enchantOptionsEv.fire(&EnchantOptionsEvent{})
		g.xpEv.fire(&ExperienceEvent{})
		g.explosionEv.fire(&ExplosionEvent{})
		g.explosionHitEv.fire(&ExplosionHitEvent{})
		g.explosionStartEv.fire(&ExplosionStartEvent{})
		g.fireworkEv.fire(&FireworkEvent{})
		g.fishCatchEv.fire(&FishCatchEvent{})
		g.flyEv.fire(&FlyEvent{})
		g.furnaceBurnEv.fire(&FurnaceBurnEvent{})
		g.furnaceSmeltEv.fire(&FurnaceSmeltEvent{})
		g.gameModeEv.fire(&GameModeEvent{})
		g.permissionEv.fire(&PermissionEvent{})
		g.permissionChangeEv.fire(&PermissionChangeEvent{})
		g.glideEv.fire(&GlideEvent{})
		g.grindstoneEv.fire(&GrindstoneEvent{})
		g.hitEv.fire(&HitEvent{})
		g.inventoryViewEv.fire(&InventoryViewEvent{})
		g.itemDropEv.fire(&ItemDropEvent{})
		g.itemEatEv.fire(&ItemEatEvent{})
		g.itemLoadEv.fire(&ItemLoadEvent{})
		g.itemUseEv.fire(&ItemUseEvent{})
		g.joinEv.fire(&JoinEvent{})
		g.jumpEv.fire(&JumpEvent{})
		g.loomEv.fire(&LoomEvent{})
		g.moveEv.fire(&MoveEvent{})
		g.moveFlagEv.fire(&MoveFlagEvent{})
		g.blockEv.fire(&PlayerBlockEvent{})
		g.totemEv.fire(&PlayerTotemEvent{})
		g.quitEv.fire(&QuitEvent{})
		g.respawnEv.fire(&RespawnEvent{})
		g.shieldBannerEv.fire(&ShieldBannerEvent{})
		g.smithEv.fire(&SmithEvent{})
		g.tntPrimeEv.fire(&TNTPrimeEvent{})
		g.teleportEv.fire(&TeleportEvent{})
		g.voidEv.fire(&VoidEvent{})
		g.loginEv.fire(&LoginEvent{})
		g.kickEv.fire(&KickEvent{})
		g.commandEv.fire(&CommandEvent{})
		g.heldSlotEv.fire(&HeldSlotEvent{})
		g.pickupEv.fire(&ItemPickupEvent{})
		g.attackEv.fire(&AttackEvent{})
		g.interactEv.fire(&EntityInteractEvent{})
		g.swingEv.fire(&SwingEvent{})
		g.bedEnterEv.fire(&BedEnterEvent{})
		g.bedLeaveEv.fire(&BedLeaveEvent{})
		g.signEditEv.fire(&SignEditEvent{})
		g.emoteEv.fire(&EmoteEvent{})
		g.healEv.fire(&HealEvent{})
		g.effectEv.fire(&EffectEvent{})
		g.itemDamageEv.fire(&ItemDamageEvent{})
		g.itemBreakEv.fire(&ItemBreakEvent{})
		g.foodEv.fire(&FoodEvent{})
		g.portalEv.fire(&PortalEvent{})
		g.dimensionEv.fire(&DimensionChangeEvent{})
		g.skinEv.fire(&SkinChangeEvent{})
		g.spawnSetEv.fire(&SpawnSetEvent{})
		g.bookEditEv.fire(&BookEditEvent{})
		g.mobHurtEv.fire(&MobHurtEvent{})
		g.mobDeathEv.fire(&MobDeathEvent{})
		g.mobSpawnEv.fire(&MobSpawnEvent{})
		g.raidStartEv.fire(&RaidStartEvent{})
		g.raidWaveEv.fire(&RaidWaveEvent{})
		g.raidEndEv.fire(&RaidEndEvent{})
		g.projectileLaunchEv.fire(&ProjectileLaunchEvent{})
		g.projectileHitEv.fire(&ProjectileHitEvent{})
		g.itemSpawnEv.fire(&ItemSpawnEvent{})
		g.itemDespawnEv.fire(&ItemDespawnEvent{})
		g.entityRemoveEv.fire(&EntityRemoveEvent{})
		g.itemMergeEv.fire(&ItemMergeEvent{})
		g.lightningEv.fire(&LightningStrikeEvent{})
		g.timeSkipEv.fire(&TimeSkipEvent{})
		g.tickStateEv.fire(&TickStateEvent{})
		g.weatherEv.fire(&WeatherChangeEvent{})
		g.thunderEv.fire(&ThunderChangeEvent{})
		g.blockGrowEv.fire(&BlockGrowEvent{})
		g.blockSpreadEv.fire(&BlockSpreadEvent{})
		g.blockFadeEv.fire(&BlockFadeEvent{})
		g.moistureEv.fire(&MoistureChangeEvent{})
		g.structureGrowEv.fire(&StructureGrowEvent{})
		g.fertilizeEv.fire(&BlockFertilizeEvent{})
		g.igniteEv.fire(&BlockIgniteEvent{})
		g.burnEv.fire(&BlockBurnEvent{})
		g.fromToEv.fire(&BlockFromToEvent{})
		g.formEv.fire(&BlockFormEvent{})
		g.pistonExtendEv.fire(&PistonExtendEvent{})
		g.pistonRetractEv.fire(&PistonRetractEvent{})
		g.notePlayEv.fire(&NotePlayEvent{})
		g.dispenseEv.fire(&BlockDispenseEvent{})
		g.bucketFillEv.fire(&BucketFillEvent{})
		g.bucketEmptyEv.fire(&BucketEmptyEvent{})
		g.bucketEntityEv.fire(&BucketEntityEvent{})
		g.mountEv.fire(&MountEvent{})
		g.leashEv.fire(&LeashEvent{})
		g.unleashEv.fire(&UnleashEvent{})
		g.chunkLoadEv.fire(&ChunkLoadEvent{})
		g.chunkUnloadEv.fire(&ChunkUnloadEvent{})
		g.vehicleDamageEv.fire(&VehicleDamageEvent{})
		g.vehicleDestroyEv.fire(&VehicleDestroyEvent{})
		g.hangingBreakEv.fire(&HangingBreakEvent{})
		g.hangingPlaceEv.fire(&HangingPlaceEvent{})
		g.tameEv.fire(&TameEvent{})
		g.breedEv.fire(&BreedEvent{})
		g.dismountEv.fire(&DismountEvent{})
		g.tradeEv.fire(&TradeEvent{})
		g.combustEv.fire(&CombustEvent{})
	}
	fire()
	if len(ran) != 126 {
		t.Errorf("%d events fired, want 126", len(ran))
	}
	for name, n := range ran {
		if n != 1 {
			t.Errorf("%s: listener ran %d times, want 1", name, n)
		}
	}
	if len(g.events) != 126 {
		t.Errorf("%d event lists frozen, want 126", len(g.events))
	}
	s.h.owners.SetEnabled("test", false)
	fire()
	for name, n := range ran {
		if n != 1 {
			t.Errorf("%s: listener of a disabled plugin ran", name)
		}
	}
}

// Every built-in event but LoginEvent (a player logging in is nowhere yet) happens somewhere,
// so every one can be scoped (InDimension, InArea).
var _ = []Located{
	(*AnvilEvent)(nil),
	(*ArmorEquipEvent)(nil),
	(*AttackEvent)(nil),
	(*BedEnterEvent)(nil),
	(*BedLeaveEvent)(nil),
	(*BlockBreakEvent)(nil),
	(*BlockBurnEvent)(nil),
	(*BlockDispenseEvent)(nil),
	(*BlockDropsEvent)(nil),
	(*BlockFadeEvent)(nil),
	(*BlockFallEvent)(nil),
	(*BlockFertilizeEvent)(nil),
	(*BlockFormEvent)(nil),
	(*BlockFromToEvent)(nil),
	(*BlockGrowEvent)(nil),
	(*BlockIgniteEvent)(nil),
	(*BlockPlaceEvent)(nil),
	(*BlockSpreadEvent)(nil),
	(*BlockUseEvent)(nil),
	(*BookEditEvent)(nil),
	(*BreedEvent)(nil),
	(*BrewEvent)(nil),
	(*BucketEmptyEvent)(nil),
	(*BucketEntityEvent)(nil),
	(*BucketFillEvent)(nil),
	(*CampfireCookEvent)(nil),
	(*ChestPairEvent)(nil),
	(*ChestSpillEvent)(nil),
	(*ChunkLoadEvent)(nil),
	(*ChunkUnloadEvent)(nil),
	(*CombustEvent)(nil),
	(*CommandEvent)(nil),
	(*ContainerCloseEvent)(nil),
	(*ContainerItemEvent)(nil),
	(*ContainerOpenEvent)(nil),
	(*ContainerTransferEvent)(nil),
	(*ContainerPickupEvent)(nil),
	(*CraftEvent)(nil),
	(*CraftRepairEvent)(nil),
	(*CraftPotEvent)(nil),
	(*DeathEvent)(nil),
	(*DimensionChangeEvent)(nil),
	(*DismountEvent)(nil),
	(*EffectEvent)(nil),
	(*EmoteEvent)(nil),
	(*EnchantEvent)(nil),
	(*EnchantOptionsEvent)(nil),
	(*EntityInteractEvent)(nil),
	(*EntityRemoveEvent)(nil),
	(*ExperienceEvent)(nil),
	(*ExplosionEvent)(nil),
	(*ExplosionHitEvent)(nil),
	(*ExplosionStartEvent)(nil),
	(*FireworkEvent)(nil),
	(*FishCatchEvent)(nil),
	(*FlyEvent)(nil),
	(*FoodEvent)(nil),
	(*FurnaceBurnEvent)(nil),
	(*FurnaceSmeltEvent)(nil),
	(*GameModeEvent)(nil),
	(*GlideEvent)(nil),
	(*PermissionChangeEvent)(nil),
	(*GrindstoneEvent)(nil),
	(*HangingBreakEvent)(nil),
	(*HangingPlaceEvent)(nil),
	(*HealEvent)(nil),
	(*HeldSlotEvent)(nil),
	(*HitEvent)(nil),
	(*InventoryViewEvent)(nil),
	(*ItemBreakEvent)(nil),
	(*ItemDamageEvent)(nil),
	(*ItemDespawnEvent)(nil),
	(*ItemDropEvent)(nil),
	(*ItemEatEvent)(nil),
	(*ItemLoadEvent)(nil),
	(*ItemMergeEvent)(nil),
	(*ItemPickupEvent)(nil),
	(*ItemSpawnEvent)(nil),
	(*ItemUseEvent)(nil),
	(*JoinEvent)(nil),
	(*JumpEvent)(nil),
	(*KickEvent)(nil),
	(*LeashEvent)(nil),
	(*LightningStrikeEvent)(nil),
	(*LoomEvent)(nil),
	(*MobDeathEvent)(nil),
	(*MobHurtEvent)(nil),
	(*MobSpawnEvent)(nil),
	(*MoistureChangeEvent)(nil),
	(*MountEvent)(nil),
	(*MoveEvent)(nil),
	(*MoveFlagEvent)(nil),
	(*NotePlayEvent)(nil),
	(*PistonExtendEvent)(nil),
	(*PistonRetractEvent)(nil),
	(*PlayerBlockEvent)(nil),
	(*PlayerTotemEvent)(nil),
	(*PortalEvent)(nil),
	(*ProjectileHitEvent)(nil),
	(*ProjectileLaunchEvent)(nil),
	(*QuitEvent)(nil),
	(*RespawnEvent)(nil),
	(*ShieldBannerEvent)(nil),
	(*SignEditEvent)(nil),
	(*SkinChangeEvent)(nil),
	(*SmithEvent)(nil),
	(*SpawnSetEvent)(nil),
	(*StructureGrowEvent)(nil),
	(*SwingEvent)(nil),
	(*TNTPrimeEvent)(nil),
	(*TameEvent)(nil),
	(*TeleportEvent)(nil),
	(*TradeEvent)(nil),
	(*UnleashEvent)(nil),
	(*VehicleDamageEvent)(nil),
	(*VehicleDestroyEvent)(nil),
	(*VoidEvent)(nil),
}
