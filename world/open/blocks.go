package open

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/bubble"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/connect"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/block/drip"
	"github.com/helix-bedrock/helix/block/egg"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// vanillaTicker builds vanilla's chain of block tickers, each wrapping the next: redstone,
// falling blocks, attached blocks, doors and buttons, connections, portals, bubble columns,
// fire, farming and liquids. It keeps the systems the rest of the server reaches (farm, fire, falling,
// circuits) and returns the outermost.
func (w *World) vanillaTicker(doFireTick bool) (*circuit.Ticker, error) {
	table, err := connect.New(w.conf.Registry.Blocks)
	if err != nil {
		return nil, err
	}
	attached, err := attach.New(w.conf.Registry.Blocks)
	if err != nil {
		return nil, err
	}
	falls, err := fall.New(w.conf.Registry.Blocks, attached.Supports)
	if err != nil {
		return nil, err
	}
	falls.SetSnowSupport(attached.HoldsFull)
	liquids := liquid.New(w.conf.Registry.Blocks)
	liquids.SetDrops(w.popBlock)
	w.Liquids = liquids
	w.Farm = farm.NewTicker(w.conf.Registry, w.fallBlock, liquids)
	w.Farm.SetSupport(attached.Supports)
	rules := fire.Rules{DoFireTick: doFireTick, TNTExplodes: w.Level.Rules.TNTExplodes, Difficulty: w.Level.Difficulty}
	w.Fire = fire.NewTicker(w.conf.Registry, attached, rules, w.primeTNT, w.Farm)
	w.Fire.SetCampfireWet(w.campfireWet)
	w.Fire.SetBurn(w.blockBurned)
	w.Falling = falls

	coppers := copper.NewTicker(copper.NewTable(w.conf.Registry.Blocks), w.ageCopper, w.Fire)
	eggs := egg.NewTurtleTicker(w.conf.Registry.Blocks, hostEggs{w}, coppers)
	snifferEggs := egg.NewSnifferTicker(w.conf.Registry.Blocks, hostEggs{w}, eggs)
	driedGhasts := egg.NewDriedGhastTicker(w.conf.Registry.Blocks, hostEggs{w}, snifferEggs)
	frogSpawn := egg.NewFrogSpawnTicker(w.conf.Registry.Blocks, hostEggs{w}, driedGhasts)
	frosted := liquid.NewFrostedIceTicker(w.conf.Registry.Blocks, hostIce{w}, frogSpawn)
	dripping := drip.NewTicker(w.conf.Registry.Blocks, hostCauldrons{w}, hostDripstone{w: w, attached: attached}, frosted)
	bubbles := bubble.NewTicker(w.conf.Registry.Blocks, dripping)
	portals := portal.NewTicker(w.Portals, w.dimensionOf, bubbles)
	portals.SetSpawn(hostEggs{w}.TickPortal)
	connections := connect.NewTicker(table, portals)
	uses := blockuse.NewTicker(w.conf.Registry.Blocks, connections)
	uses.SetBreak(w.fallBlock)
	uses.SetDoorHold(attached.HoldsDoor)
	attachments := attach.NewTicker(attached, w.fallBlock, uses)
	falling := fall.NewTicker(falls, w.startFalling, w.destroySnow, attachments)
	falling.SetBreak(w.fallBlock)
	// Neighbour changes skip the links that would only hand them on (Helix's own plumbing).
	circuits, err := circuit.NewTicker(w.conf.Registry, attached, w.fallBlock, world.NewChainDispatch(falling, w.conf.Registry.Blocks.Count()))
	if err != nil {
		return nil, err
	}
	circuits.SetSettings(w.conf.Redstone)
	circuits.SetPowerDripleaf(w.Farm.DripleafPowered)
	w.Farm.SetPower(circuits.Powered)
	w.Circuits = circuits
	return circuits, nil
}

// ApplyGameRules hands changed game rules to the systems outside the players' host.
func (w *World) ApplyGameRules(r gamerule.Rules) {
	w.Clock.SetCycle(r.DoDayLightCycle)
	if w.Weather != nil {
		w.Weather.SetCycle(r.DoWeatherCycle)
	}
	if w.Fire != nil {
		w.Fire.EditRules(func(f *fire.Rules) { f.DoFireTick, f.TNTExplodes = r.DoFireTick, r.TNTExplodes })
	}
	w.SetRandomTickSpeed(r.RandomTickSpeed)
}

// HookCircuits connects redstone and the players both ways: what redstone asks the
// players' world (dispensers, entity boxes, pistons pushing, carts, TNT) and what
// players do to redstone blocks. It does nothing without vanilla's redstone.
func (w *World) HookCircuits(host *player.Host) {
	c := w.Circuits
	if c == nil {
		return
	}
	c.SetDispense(host.Dispense)
	c.SetEntityBox(host.EntityBox)
	c.SetPlateBox(host.PlateBox, host.IsArrow)
	c.SetEntityPush(host.PistonPush)
	c.SetPistonBox(host.PistonBox)
	c.SetMovedShape(host.MovedShape)
	c.SetGround(host.PistonGround)
	c.SetCartBox(host.CartBox)
	c.SetBellHeard(host.BellHeard)
	c.SetPowerTNT(host.PowerTNT)
	c.SetPowerStructure(host.PowerStructureBlock)
	c.SetCommandBlocks(host.PowerCommandBlock, host.TickCommandBlock)
	c.SetGuard(host.CircuitGuard)
	c.SetAchievements(circuit.AchievementHooks{HopperChanged: host.AwardSmeltEverything, PistonPulledBack: host.AwardInception})
	host.SetCircuitHooks(player.CircuitHooks{
		ArmAlone:      c.ArmAlone,
		Use:           c.UseBlock,
		Attack:        c.AttackBlock,
		JukeboxPower:  c.SetJukeboxPower,
		RingBell:      c.RingBell,
		WindBell:      c.WindBell,
		HitBell:       c.HitBell,
		SwingBell:     c.SwingBell,
		Destroy:       c.DestroyBlock,
		ChestViewers:  c.SetChestViewers,
		ShulkerOpen:   c.SetShulkerOpen,
		CartOnRail:    c.CartOnRail,
		HitTarget:     c.HitTarget,
		StrikeRod:     c.StrikeRod,
		PulseLectern:  c.PulseLectern,
		ActivateSculk: c.ActivateSculkSensor,
		SculkInput:    c.SculkInput,
		Signal:        c.Signal,
		PowerAt:       c.PowerAt,
		RedstoneTick:  c.RedstoneTick,
		IsComponent:   c.IsComponent,
		Links:         c.Links,
		Changes:       c.Changes,
	})
	c.SetSculk(circuit.SculkHooks{SensorQuiet: host.SculkSensorQuiet, ShriekerTick: host.ShriekerTick, CatalystTick: host.CatalystTick})
	for _, d := range w.Dimensions() {
		d.SetBlockEntities(c.Entities(d.BlockEntityMaker()))
	}
}

// broadcastLevelEvent sends a level event to everyone online, once players can join.
func (w *World) broadcastLevelEvent(event, data int32) {
	if h := w.conf.Host(); h != nil {
		h.BroadcastLevelEvent(event, data)
	}
}

// strike makes a thunderstorm's lightning, once players can join.
func (w *World) strike(r *world.Region, pos mgl32.Vec3) {
	if h := w.conf.Host(); h != nil {
		h.StrikeFor(r, pos, player.LightningWeather)
	}
}

// mobsIn finds what lightning may strike in a chunk.
func (w *World) mobsIn(r *world.Region, pos mcdb.ChunkPos, dst []mgl32.Vec3) []mgl32.Vec3 {
	if h := w.conf.Host(); h != nil {
		return h.MobsIn(r, pos, dst)
	}
	return dst
}

// primeTNT lights the TNT block fire reached, once players can be served.
func (w *World) primeTNT(r *world.Region, pos cube.Pos) {
	if host := w.conf.Host(); host != nil {
		host.PrimeBlock(r, pos, nil)
	}
}

// blockBurned lets the bees out of a hive fire is burning.
func (w *World) blockBurned(r *world.Region, pos cube.Pos, block uint32) {
	if host := w.conf.Host(); host != nil {
		host.BlockBurning(r, pos, block)
	}
}

// campfireWet throws out the food of a campfire that water reached.
func (w *World) campfireWet(r *world.Region, pos cube.Pos) {
	if host := w.conf.Host(); host != nil {
		host.DropCampfireItems(r, pos)
	}
}

// fallBlock breaks a block that lost what held it, once players can be served.
func (w *World) fallBlock(r *world.Region, pos cube.Pos, block uint32) {
	if host := w.conf.Host(); host != nil {
		host.FallBlock(r, pos, block)
	}
}

// precipitation is rain or snow reaching the block at pos: cauldrons fill.
func (w *World) precipitation(r *world.Region, pos cube.Pos, downfall, temperature float32) {
	if host := w.conf.Host(); host != nil {
		host.CauldronPrecipitation(r, pos, downfall, temperature)
	}
}

// startFalling turns a block into a falling block.
func (w *World) startFalling(r *world.Region, pos cube.Pos, block uint32) bool {
	if host := w.conf.Host(); host != nil {
		return host.StartFalling(r, pos, block)
	}
	return false
}

// ageCopper turns a copper block into its next oxidation stage.
func (w *World) ageCopper(r *world.Region, pos cube.Pos, block uint32, to copper.Info) bool {
	if host := w.conf.Host(); host != nil {
		return host.SetCopper(r, pos, block, to)
	}
	return false
}

// destroySnow removes a snow layer with nothing to lie on.
func (w *World) destroySnow(r *world.Region, pos cube.Pos, block uint32) {
	if host := w.conf.Host(); host != nil {
		host.DestroySnow(r, pos, block)
	}
}

// popBlock throws out the drops of a block a liquid replaced.
func (w *World) popBlock(r *world.Region, pos cube.Pos, block uint32) {
	if host := w.conf.Host(); host != nil {
		host.PopBlock(r, pos, block)
	}
}

// mobSpawner runs the players' natural mob spawner on every ticking chunk of every
// dimension, once the players' Host exists.
type mobSpawner struct{ w *World }

// SpawnTick is world.ChunkSpawner's. Runs: owner of the region.
func (m mobSpawner) SpawnTick(r *world.Region, pos mcdb.ChunkPos) {
	if h := m.w.conf.Host(); h != nil {
		h.SpawnTick(r, pos)
	}
}

// PopulationSpawn is world.ChunkSpawner's. Runs: owner of the region.
func (m mobSpawner) PopulationSpawn(r *world.Region, pos mcdb.ChunkPos) {
	if h := m.w.conf.Host(); h != nil {
		h.PopulationSpawn(r, pos)
	}
}

// hostCauldrons hands dripstone's drips to the players' host once it exists.
type hostCauldrons struct{ w *World }

func (c hostCauldrons) DripAccepts(r *world.Region, pos cube.Pos, lava bool) bool {
	if host := c.w.conf.Host(); host != nil {
		return host.DripAccepts(r, pos, lava)
	}
	return false
}

func (c hostCauldrons) Drip(r *world.Region, pos cube.Pos, lava bool) {
	if host := c.w.conf.Host(); host != nil {
		host.Drip(r, pos, lava)
	}
}

// hostDripstone hands pointed dripstone losing its hold to the players' host once it exists.
type hostDripstone struct {
	w        *World
	attached *attach.Table
}

func (d hostDripstone) Supports(block uint32, face cube.Face) bool {
	return d.attached.Supports(block, face)
}

func (d hostDripstone) FallStalactite(r *world.Region, pos cube.Pos, block uint32, hurtPerBlock float32) bool {
	if host := d.w.conf.Host(); host != nil {
		return host.FallStalactite(r, pos, block, hurtPerBlock)
	}
	return false
}

func (d hostDripstone) Break(r *world.Region, pos cube.Pos, block uint32) {
	d.w.fallBlock(r, pos, block)
}

// hostEggs hands turtle and sniffer eggs to the players' host once it exists.
type hostEggs struct{ w *World }

func (e hostEggs) TickEgg(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.w.conf.Host(); host != nil {
		host.TickEgg(r, pos, block)
	}
}

// TickDriedGhast implements egg.DriedGhastBlocks.
func (e hostEggs) TickDriedGhast(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.w.conf.Host(); host != nil {
		host.TickDriedGhast(r, pos, block)
	}
}

func (e hostEggs) TickSnifferEgg(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.w.conf.Host(); host != nil {
		host.TickSnifferEgg(r, pos, block)
	}
}

// FrogSpawnLaid implements egg.FrogSpawnBlocks.
func (e hostEggs) FrogSpawnLaid(r *world.Region, pos cube.Pos) {
	if host := e.w.conf.Host(); host != nil {
		host.FrogSpawnLaid(r, pos)
	}
}

// FrogSpawnStays implements egg.FrogSpawnBlocks.
func (e hostEggs) FrogSpawnStays(r *world.Region, pos cube.Pos, block uint32) bool {
	return e.w.Farm.MayPlace(r, pos, block)
}

// HatchFrogSpawn implements egg.FrogSpawnBlocks.
func (e hostEggs) HatchFrogSpawn(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.w.conf.Host(); host != nil {
		host.HatchFrogSpawn(r, pos, block)
	}
}

// BreakFrogSpawn implements egg.FrogSpawnBlocks.
func (e hostEggs) BreakFrogSpawn(r *world.Region, pos cube.Pos, block uint32) {
	e.w.fallBlock(r, pos, block)
}

// TickPortal is a nether portal block's random tick: the chance of a zombified piglin.
func (e hostEggs) TickPortal(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.w.conf.Host(); host != nil {
		host.TickPortal(r, pos, block)
	}
}

// hostIce is frosted ice's engine side: the player package's crack step and sky.
type hostIce struct{ w *World }

func (e hostIce) CrackFrostedIce(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.w.conf.Host(); host != nil {
		host.CrackFrostedIce(r, pos, block)
	}
}

func (e hostIce) SkyDarken(r *world.Region) int32 {
	if host := e.w.conf.Host(); host != nil {
		return host.SkyDarken(r)
	}
	return 0
}

// SetRandomTickSpeed changes the randomtickspeed game rule in every dimension from the next
// tick on. Runs: anywhere.
func (w *World) SetRandomTickSpeed(speed int32) {
	for _, d := range w.Dimensions() {
		d.SetRandomTickSpeed(speed)
	}
}
