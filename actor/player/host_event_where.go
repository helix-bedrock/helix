package player

import (
	"slices"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Where each built-in event happens (Located), for scoped listeners and for plugins. Each
// reads only what is safe from any goroutine: the event's own fields, a region's dimension
// and a player's State.

// inRegion is pos in r's dimension; nowhere without a region.
func inRegion(r *world.Region, pos cube.Pos) (*world.Dimension, cube.Pos) {
	if r == nil {
		return nil, cube.Pos{}
	}
	return r.Dimension(), pos
}

// dimOf is the dimension p was in at the end of its last tick, nil for none.
func dimOf(p *Player) *world.Dimension {
	if p == nil {
		return nil
	}
	if r := p.State().Region; r != nil {
		return r.Dimension()
	}
	return nil
}

// playerAt is where p was at the end of its last tick: nowhere for none, or before it was in
// the world.
func playerAt(p *Player) (*world.Dimension, cube.Pos) {
	if p == nil {
		return nil, cube.Pos{}
	}
	st := p.State()
	if st.Region == nil {
		return nil, cube.Pos{}
	}
	return st.Region.Dimension(), world.BlockAt(st.Position)
}

// Where is the player's place.
func (e *JoinEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's last place.
func (e *QuitEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player kicked.
func (e *KickEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player sending the command.
func (e *CommandEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player changing slots.
func (e *HeldSlotEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player picking the item up.
func (e *ItemPickupEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player attacking.
func (e *AttackEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player using the entity.
func (e *EntityInteractEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player swinging.
func (e *SwingEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the bed's head.
func (e *BedEnterEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Bed }

// Where is the bed's head.
func (e *BedLeaveEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Bed }

// Where is the place of the player taming the mob.
func (e *TameEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player getting off.
func (e *DismountEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player trading.
func (e *TradeEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the block the parent is in.
func (e *BreedEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the burning entity is in.
func (e *CombustEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the place of the player hanging the painting.
func (e *HangingPlaceEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the block the vehicle is in.
func (e *VehicleDamageEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the vehicle is in.
func (e *VehicleDestroyEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the painting is in.
func (e *HangingBreakEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the chunk's north-west corner, at y 0.
func (e *ChunkLoadEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, chunkCorner(e.Pos))
}

// Where is the chunk's north-west corner, at y 0.
func (e *ChunkUnloadEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, chunkCorner(e.Pos))
}

// Where is the place of the player getting on.
func (e *MountEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player tying the mob.
func (e *LeashEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player untying the mob.
func (e *UnleashEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the block the bucket takes.
func (e *BucketFillEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Pos }

// Where is where the bucket empties.
func (e *BucketEmptyEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Pos }

// Where is the place of the player catching the mob.
func (e *BucketEntityEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the piston.
func (e *PistonExtendEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the piston.
func (e *PistonRetractEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the note block.
func (e *NotePlayEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the dispenser or dropper.
func (e *BlockDispenseEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block the liquid flows into.
func (e *BlockFromToEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.To) }

// Where is the block that forms.
func (e *BlockFormEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block that catches fire.
func (e *BlockIgniteEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block that burns.
func (e *BlockBurnEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block that grows.
func (e *BlockGrowEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block spread onto.
func (e *BlockSpreadEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block that wastes away.
func (e *BlockFadeEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the farmland.
func (e *MoistureChangeEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the sapling.
func (e *StructureGrowEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block the bone meal is used on.
func (e *BlockFertilizeEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block the lightning strikes.
func (e *LightningStrikeEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the item spawns in.
func (e *ItemSpawnEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the item lies in.
func (e *ItemDespawnEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the joined item lies in.
func (e *ItemMergeEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the projectile starts in.
func (e *ProjectileLaunchEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Projectile.Position()))
}

// Where is the block where the projectile hit.
func (e *ProjectileHitEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the mob spawns in.
func (e *MobSpawnEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the mob stands in.
func (e *MobHurtEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block the mob died in.
func (e *MobDeathEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is where the player is.
func (e *FoodEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is where the player is.
func (e *PortalEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is where the player is.
func (e *SkinChangeEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the bed or anchor.
func (e *SpawnSetEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Spawn.Block }

// Where is where the player is.
func (e *BookEditEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is where the player is.
func (e *HealEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is where the player is.
func (e *EffectEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is where the player is.
func (e *ItemDamageEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is where the player is.
func (e *ItemBreakEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is where the player is.
func (e *EmoteEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the sign.
func (e *SignEditEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Pos }

// Where is the place the player died.
func (e *DeathEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place the player died, before it comes back.
func (e *RespawnEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *PermissionChangeEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *GameModeEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the block the player moves to.
func (e *MoveEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), world.BlockAt(e.To) }

// Where is the player's place.
func (e *MoveFlagEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *JumpEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *FlyEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *GlideEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the block the player leaves from.
func (e *TeleportEvent) Where() (*world.Dimension, cube.Pos) {
	return dimOf(e.Player), world.BlockAt(e.From)
}

// Where is the block the entity is in.
func (e *VoidEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the block broken.
func (e *BlockBreakEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Pos }

// Where is the block placed.
func (e *BlockPlaceEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Pos }

// Where is the block used.
func (e *BlockUseEvent) Where() (*world.Dimension, cube.Pos) { return dimOf(e.Player), e.Pos }

// Where is the block broken.
func (e *BlockDropsEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block that falls.
func (e *BlockFallEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the player's place.
func (e *ExperienceEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *ItemUseEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *ItemEatEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the place of the player dropping the item.
func (e *ItemDropEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the block the item is in.
func (e *ItemLoadEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the place of the player fishing.
func (e *FishCatchEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the block the rocket explodes in.
func (e *FireworkEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, world.BlockAt(e.Pos))
}

// Where is the place of the player hurt.
func (e *HitEvent) Where() (*world.Dimension, cube.Pos) {
	if e.Hit == nil {
		return nil, cube.Pos{}
	}
	return playerAt(e.Hit.Target)
}

// Where is the player's place.
func (e *PlayerBlockEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *PlayerTotemEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *ArmorEquipEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the explosion's centre.
func (e *ExplosionEvent) Where() (*world.Dimension, cube.Pos) {
	return explosionAt(e.Region, e.Explosion)
}

// Where is the explosion's centre.
func (e *ExplosionStartEvent) Where() (*world.Dimension, cube.Pos) {
	return explosionAt(e.Region, e.Explosion)
}

// Where is the explosion's centre.
func (e *ExplosionHitEvent) Where() (*world.Dimension, cube.Pos) {
	return explosionAt(e.Region, e.Explosion)
}

// explosionAt is the block at an explosion's centre.
func explosionAt(r *world.Region, x *Explosion) (*world.Dimension, cube.Pos) {
	if x == nil {
		return nil, cube.Pos{}
	}
	return inRegion(r, world.BlockAt(x.Pos))
}

// Where is the TNT block.
func (e *TNTPrimeEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the block the window is at.
func (e *ContainerOpenEvent) Where() (*world.Dimension, cube.Pos) {
	return containerAt(e.Region, e.Player, e.Pos)
}

// Where is the block the window is at.
func (e *ContainerCloseEvent) Where() (*world.Dimension, cube.Pos) {
	return containerAt(e.Region, e.Player, e.Pos)
}

// containerAt is pos in the window's region, or the player's dimension without one.
func containerAt(r *world.Region, p *Player, pos cube.Pos) (*world.Dimension, cube.Pos) {
	if r != nil {
		return r.Dimension(), pos
	}
	return dimOf(p), pos
}

// Where is the player's place.
func (e *ContainerItemEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the container the item leaves.
func (e *ContainerTransferEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, e.FromPos)
}

// Where is the container.
func (e *ContainerPickupEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the player's place.
func (e *InventoryViewEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the chest.
func (e *ChestPairEvent) Where() (*world.Dimension, cube.Pos) {
	if e.Chest == nil {
		return nil, cube.Pos{}
	}
	return inRegion(e.Region, e.Chest.pos)
}

// Where is the chest.
func (e *ChestSpillEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the player's place.
func (e *CraftEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *CraftRepairEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *CraftPotEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *SmithEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *LoomEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *ShieldBannerEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *EnchantOptionsEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *EnchantEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *AnvilEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the player's place.
func (e *GrindstoneEvent) Where() (*world.Dimension, cube.Pos) { return playerAt(e.Player) }

// Where is the furnace.
func (e *FurnaceBurnEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// Where is the furnace.
func (e *FurnaceSmeltEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, e.Pos)
}

// Where is the campfire.
func (e *CampfireCookEvent) Where() (*world.Dimension, cube.Pos) {
	return inRegion(e.Region, e.Pos)
}

// Where is the brewing stand.
func (e *BrewEvent) Where() (*world.Dimension, cube.Pos) { return inRegion(e.Region, e.Pos) }

// The copies Global listeners get keep slices of their own (detacher): the code that fired
// the event may reuse its slices once the event's own listeners are done.

func (e *JoinEvent) detach()           { e.Params = slices.Clone(e.Params) }
func (e *QuitEvent) detach()           { e.Params = slices.Clone(e.Params) }
func (e *BlockDropsEvent) detach()     { e.Drops = slices.Clone(e.Drops) }
func (e *ChestSpillEvent) detach()     { e.Items = slices.Clone(e.Items) }
func (e *CraftEvent) detach()          { e.Results = slices.Clone(e.Results) }
func (e *EnchantOptionsEvent) detach() { e.Options = slices.Clone(e.Options) }
func (e *PlayerTotemEvent) detach()    { e.Effects = slices.Clone(e.Effects) }
func (e *ContainerItemEvent) detach()  { e.InventorySlots = slices.Clone(e.InventorySlots) }

func (e *FishCatchEvent) detach() {
	e.Items, e.Experience = slices.Clone(e.Items), slices.Clone(e.Experience)
}

func (e *InventoryViewEvent) detach() {
	e.Slots, e.Items = slices.Clone(e.Slots), slices.Clone(e.Items)
}

func (e *HitEvent) detach() {
	if e.Hit != nil {
		h := *e.Hit
		h.Bonuses, h.Reductions, h.After = slices.Clone(h.Bonuses), slices.Clone(h.Reductions), slices.Clone(h.After)
		e.Hit = &h
	}
}

func (e *ExplosionEvent) detach() {
	e.Explosion, e.Blocks = copyExplosion(e.Explosion), slices.Clone(e.Blocks)
}

func (e *ExplosionStartEvent) detach() { e.Explosion = copyExplosion(e.Explosion) }
func (e *ExplosionHitEvent) detach()   { e.Explosion = copyExplosion(e.Explosion) }
func (e *TNTPrimeEvent) detach()       { e.Explosion = copyExplosion(e.Explosion) }

// copyExplosion is a copy of x the explosion's own code no longer changes.
func copyExplosion(x *Explosion) *Explosion {
	if x == nil {
		return nil
	}
	c := *x
	return &c
}

// Where is where the player arrived.
func (e *DimensionChangeEvent) Where() (*world.Dimension, cube.Pos) {
	if e.Player == nil {
		return e.To, cube.Pos{}
	}
	return e.To, world.BlockAt(e.Player.Position())
}
