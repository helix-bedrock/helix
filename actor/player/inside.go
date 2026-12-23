package player

import (
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Start says what InsidePlayer makes a player and its host from.
type Start struct {
	// Registry holds the blocks and items. It must be set.
	Registry *registry.Registry
	// Dimension is the world the player stands in, nil for none. The fields below need one.
	Dimension *world.Dimension
	// Drops is what each block drops.
	Drops *loot.Table
	// Register adds listeners before the game's systems are frozen, nil for none. It needs no Dimension.
	Register func(*Setup)
	// Owned makes the player's entity found as the player, as the engine finds a real player's.
	Owned bool
	// Machines lets blocks hold on to their neighbours, furnaces burn and copper age.
	Machines bool
	// Fire lets fire burn, with no rules of its own, and light portals.
	Fire bool
}

// What the player of InsidePlayer holds.
const (
	// startEmeralds is how many emeralds it has, in slot startEmeraldSlot.
	startEmeralds, startEmeraldSlot = 64, 2
	// startHelmetSlot is the slot of its helmet, which it does not wear.
	startHelmetSlot = 5
)

// InsidePlayer makes a player without a client for tests, on a host of its own with only the parts
// st asks for, holding a sword, emeralds and a helmet. Its entity is not in the dimension yet, and
// has unique ID 1: the host hands out the IDs after it.
func InsidePlayer(k inside.Key, st Start) (*Player, error) {
	if !k.Valid() {
		return nil, inside.ErrClosed
	}
	s := &Host{redstone: circuit.NewSettings(circuit.DefaultConfig()), reg: st.Registry, log: slog.New(slog.DiscardHandler), level: Level{GameMode: GameModeCreative}}
	s.ruleSet.Store(&gamerule.Rules{DrowningDamage: true, FallDamage: true, FireDamage: true, FreezeDamage: true, DoMobLoot: true, DoTileDrops: true, SendCommandFeedback: true})
	// A world with monsters: a peaceful one, which the zero value is, holds none.
	s.difficulty.Store(DifficultyNormal)
	p := &Player{
		s: s, gameMode: GameModeSurvival, abilities: DefaultAbilities(), attributes: DefaultAttributes(),
		breakSpeed: 1, reachScale: 1, rng: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())), //nolint:gosec // gameplay randomness
	}
	for slot, it := range map[int]ItemStack{
		0:                {Name: itemname.NetheriteSword, Count: 1},
		startEmeraldSlot: {Name: itemname.Emerald, Count: startEmeralds},
		startHelmetSlot:  {Name: itemname.DiamondHelmet, Count: 1},
	} {
		it.netID = s.stackIDs.Add(1)
		p.inventory.main[slot] = it
	}
	if st.Dimension == nil && st.Register == nil {
		return p, nil
	}
	var err error
	if s.chests, err = newChestTable(st.Registry.Blocks); err != nil {
		return nil, err
	}
	s.drops = st.Drops
	setup, err := NewSetup(s.log)
	if err != nil {
		return nil, err
	}
	if st.Register != nil {
		st.Register(setup)
	}
	if s.game, err = setup.freezeGameplay(); err != nil {
		return nil, err
	}
	for _, c := range s.game.changes() {
		c.Run()
	}
	s.tuning, s.foods = newTuningOver(s.game.tuning), foodTable(st.Registry.Items)
	setup.Owners().OnChange(s.game.refreshPlugins)
	setup.Owners().OnChange(s.tuning.server.Refresh)
	setup.freeze()
	if st.Dimension == nil {
		return p, nil
	}
	if st.Fire {
		support, err := attach.New(st.Registry.Blocks)
		if err != nil {
			return nil, err
		}
		s.fire = fire.NewTicker(st.Registry, support, fire.Rules{}, nil, nil)
		blocks, err := portal.NewBlocks(st.Registry.Blocks)
		if err != nil {
			return nil, err
		}
		records, err := portal.LoadRecords(nil, func([]byte) {})
		if err != nil {
			return nil, err
		}
		s.portals = &portal.Portals{Blocks: blocks, Records: records}
	}
	if st.Machines {
		s.coppers = copper.NewTable(st.Registry.Blocks)
		if s.attach, err = attach.New(st.Registry.Blocks); err != nil {
			return nil, err
		}
		if s.furnaces, err = loadFurnaceFacts(); err != nil {
			return nil, err
		}
	}
	st.Dimension.SetBlockEntities(chestEntities{s: s})
	c := world.EntityConfig{UniqueID: s.newUniqueID(), RuntimeID: 1, Pos: mgl32.Vec3{4, 0, 5}}
	if st.Owned {
		c.Owner = p
	}
	p.entity = st.Dimension.NewEntity(c)
	return p, nil
}

// Inside is the private state and steps of one player and its host, for tests in test/ that start in
// a state the game reaches only by playing. The pointers are to the player's own fields. Runs: the
// player's region.
type Inside struct {
	// GameMode is the player's game mode, set without telling anyone.
	GameMode *int32
	// Flush sends what waits for the client; nil at first, for a player without one.
	Flush *func()
	// UniqueID is the player's unique ID, 0 at first.
	UniqueID *int64
	// Unsent is told of each packet to the player, which has no client; nil at first.
	Unsent *func(pk packet.Packet)
	// RaidOmen is where Raid Omen began, nil without the effect.
	RaidOmen **behavior.Pos

	// Place puts the player's feet at a place, with no teleport, and reports whether it is there.
	Place func(feet mgl32.Vec3) bool
	// PublishState tells the other regions where the player is now, and SetState tells them st.
	PublishState func()
	SetState     func(st PlayerState)
	// SetHealth sets the player's health without telling anyone, so it may be in no world.
	SetHealth func(v float32)
	// RunQueued runs what Player.Run queued, and Queued is how much that is.
	RunQueued func()
	Queued    func() int
	// TickEffects and TickRaidBar are the parts of the player's tick for its effects and a raid's bar.
	TickEffects, TickRaidBar func()
	// RaidOmenExpired is what the end of Raid Omen does.
	RaidOmenExpired func()
	// RaidBarShown reports whether a raid's bar shows. BossBar is the player's own bar: whether it
	// shows, and the unique ID of its stand-in, 0 while the player itself is the boss.
	RaidBarShown func() bool
	BossBar      func() (shown bool, standIn int64)
	// Sleep lies down in the bed with its head at head, as a use of the bed does; ok is false for
	// a refusal that has no BedResult.
	Sleep func(r *world.Region, head cube.Pos, setSpawn bool) (res BedResult, ok bool)
	// PearlLanded is what an ender pearl of the player's does to it where it lands.
	PearlLanded func(at mgl32.Vec3)

	// Vehicle is the boat, minecart or mob the player rides, nil for none; SetVehicle sets the player's half
	// of that (RideInside.Seats is the vehicle's). Riding reports what the client was last shown.
	Vehicle    func() any
	SetVehicle func(v any)
	Riding     func() bool
	// Mount seats the player on a vehicle as a click on it does, and LetOff is the vehicle letting it off.
	Mount, LetOff func(v any)
	// SeatPosition is where its seat puts the player. Apart reports whether it and its vehicle are in
	// different regions.
	SeatPosition func() mgl32.Vec3
	Apart        func() bool
	// GetOff is the player asking to get off, and LeaveVehicle something throwing it off.
	GetOff, LeaveVehicle func()
	// TakeAlong marks the player as on its way after its vehicle, and Leaving as leaving the server.
	TakeAlong, Leaving func()
	// MoveTo moves the player as an input of its client that no check refuses does.
	MoveTo func(pos mgl32.Vec3)
	// Drive is one input of the client that has its vehicle at pos.
	Drive func(vehicle *world.Entity, pos mgl32.Vec3)
	// Cross makes the player's entity a new one at pos that is in no region yet.
	Cross func(pos mgl32.Vec3)

	// OpenedAWhile makes the window as old as one a person takes from, with all take credits.
	OpenedAWhile func()
	// WindowOpen reports whether a window is open, TickWindow is the part of the player's tick for it.
	WindowOpen func() bool
	TickWindow func()
	// StackRequest is what one request of the client for its items does.
	StackRequest func(req protocol.ItemStackRequest) protocol.ItemStackResponse
	// StackPacket is the same for a packet of them, with all the client is sent for it.
	StackPacket func(pk *packet.ItemStackRequest)
	// Cursor is the stack on the cursor.
	Cursor func() ItemStack

	// Abilities are what the player may do.
	Abilities *Abilities
	// RequestPermissions and RequestAbility are the client's packets of these names. JoinPermission settles the level the
	// player joins with; saved is its saved data, nil for a new player.
	RequestPermissions func(pk *packet.RequestPermissions)
	RequestAbility     func(pk *packet.RequestAbility)
	JoinPermission     func(saved map[string]any)
	// Name is the player's name, "" at first.
	Name *string
	// DropAll throws out what the player loses by dying.
	DropAll func()
	// TickSpawnHold is the part of the player's tick for the chunks around its own spawn point, and SpawnHold holds
	// them, nil for none.
	TickSpawnHold func()
	SpawnHold     func() *world.AreaHold
	// DeathText is the message of the player's death by src: its translation key and its parameters.
	DeathText func(src DamageSource) (key string, params []string)
	// AttackMob is the player's hit on a mob, once its click was found right.
	AttackMob func(m *Mob)
	// Transact is what a click of the client with its item, on a block, an entity or the air, does.
	Transact func(d protocol.InventoryTransactionData)
	// TickUsing is the part of the player's tick for the item it eats, draws or loads, and Using reports whether
	// there is one.
	TickUsing func()
	Using     func() bool
	// WearHeld takes n uses off the held item.
	WearHeld func(n int32)
	// UseItemOn is the first click of the use button on the middle of the block's face; false if nothing happened. Runs:
	// the player's region.
	UseItemOn func(clicked cube.Pos, face cube.Face) bool
	// BlockDrops is what the player's break of the block at pos throws out. Runs: r's region.
	BlockDrops func(r *world.Region, pos cube.Pos, block uint32) []BlockDrop
	// Respiration is the level its armour gives the player's breath, UnderwaterHelmet whether its helmet lifts the
	// slow breaking under water.
	Respiration      func() int32
	UnderwaterHelmet func() bool
	// IceLeft is the water the ice at pos leaves when the player mines it, false for none. Runs: r's region.
	IceLeft func(r *world.Region, pos cube.Pos, ice uint32) (water uint32, ok bool)
	// Mend has an item with Mending drink an orb's experience and returns what is left of it.
	Mend func(value int32) (left int32)
	// CartNear is the minecart with that runtime ID near the player, and CartInReach one the player may open; nil for
	// none.
	CartNear, CartInReach func(runtimeID uint64) *Minecart
	// LureTime is a wait of the player's fishing hook at pos for a fish, in ticks. Runs: r's region.
	LureTime func(r *world.Region, pos mgl32.Vec3) int32
	// InWater is whether the player's box is in water, and Spinning reports a Riptide spin.
	InWater  *bool
	Spinning func() bool
	// Lunge is the enchantment Lunge of that level after a jab of the player's spear.
	Lunge func(r *world.Region, level int32)
}

// InsideOf returns the private state of p, or nil for a key that opens nothing.
func InsideOf(k inside.Key, p *Player) *Inside {
	if !k.Valid() {
		return nil
	}
	return &Inside{
		GameMode: &p.gameMode, Flush: &p.flush, UniqueID: &p.uniqueID, Unsent: &p.unsent, RaidOmen: &p.raid.omen,
		Place:        func(feet mgl32.Vec3) bool { return p.entity.Apply(world.Movement{Pos: positionAt(feet)}) },
		PublishState: p.publishState, SetState: p.seen.store,
		SetHealth: func(v float32) { p.attributes.set(attrHealth, v) },
		RunQueued: p.runQueued, Queued: func() int { return len(p.runs.in) },
		TickEffects: p.tickEffects, TickRaidBar: p.tickRaidBar, RaidOmenExpired: func() { raidOmenExpired(p) },
		RaidBarShown: func() bool { return p.raid.shown },
		BossBar:      func() (bool, int64) { return p.bossBar.shown, p.bossBar.standIn },
		Sleep: func(r *world.Region, head cube.Pos, setSpawn bool) (BedResult, bool) {
			i := slices.Index(bedResults[:], p.startSleep(r, head, setSpawn))
			return BedResult(i), i >= 0
		},
		PearlLanded: p.pearlTeleport,

		Vehicle: func() any { return p.vehicle },
		SetVehicle: func(v any) {
			p.vehicle, _ = v.(seatOwner)
		},
		Riding: func() bool { return p.riding },
		Mount: func(v any) {
			if o, ok := v.(seatOwner); ok {
				mount(o, p)
			}
		},
		LetOff: func(v any) {
			if o, ok := v.(seatOwner); ok {
				letOff(o, p)
			}
		},
		SeatPosition: func() mgl32.Vec3 { return p.seatPosition() }, Apart: p.apartFromVehicle,
		GetOff: p.getOff, LeaveVehicle: p.leaveVehicle, TakeAlong: p.takeAlong,
		Leaving: func() {
			p.zone.mu.Lock()
			defer p.zone.mu.Unlock()
			p.leaving = true
		},
		MoveTo: func(pos mgl32.Vec3) { applyMovement(p, moveTo(pos, p.entity.Rotation(), p.entity.Tick())) },
		Drive: func(v *world.Entity, pos mgl32.Vec3) {
			handlePlayerAuthInput(p, &packet.PlayerAuthInput{
				Position: pos, Tick: p.lastInputTick + 1, ClientPredictedVehicle: protocol.Option(v.UniqueID()),
			})
		},
		Cross: func(pos mgl32.Vec3) {
			p.entity = p.entity.Region().Dimension().NewEntity(p.entityConfig(pos, world.Rotation{}))
		},

		OpenedAWhile: func() { p.window.openTicks, p.takeCredits = takeOpenTicks, takeCreditMax },
		WindowOpen:   func() bool { return p.window.open }, TickWindow: p.tickChest,
		StackRequest: p.stackRequest, StackPacket: func(pk *packet.ItemStackRequest) { handleItemStackRequest(p, pk) }, Cursor: func() ItemStack { return p.inventory.ui[cursorSlot] },

		RequestPermissions: func(pk *packet.RequestPermissions) { handleRequestPermissions(p, pk) },
		RequestAbility:     func(pk *packet.RequestAbility) { handleRequestAbility(p, pk) },
		JoinPermission: func(saved map[string]any) {
			p.saved = saved
			p.joinPermission()
		},
		Abilities: &p.abilities, Name: &p.name, DropAll: p.dropAllOnDeath, AttackMob: p.attackMob,
		Transact: func(d protocol.InventoryTransactionData) {
			handleInventoryTransaction(p, &packet.InventoryTransaction{TransactionData: d})
		},
		TickUsing: p.tickUsing, Using: func() bool { return p.using.active }, WearHeld: p.hurtHeld,
		UseItemOn: func(clicked cube.Pos, face cube.Face) bool {
			p.placeCredits = placeCreditMax
			return p.useItemOn(clicked, int32(face), mgl32.Vec3{0.5, 0.5, 0.5}, true)
		},
		BlockDrops: func(r *world.Region, pos cube.Pos, block uint32) []BlockDrop {
			drops, _ := p.blockDrops(r, pos, block)
			return drops
		},
		Respiration: breather{p: p}.Respiration, UnderwaterHelmet: func() bool { return p.s.game.underwaterHelmet(p) },
		LureTime: func(r *world.Region, pos mgl32.Vec3) int32 {
			h := &FishingHook{s: p.s, owner: p}
			h.newLureTime(r, pos)
			return h.untilLured
		},
		InWater: &p.move.inWater, Spinning: func() bool { return p.spin.active }, IceLeft: p.iceLeft, Mend: p.mend, CartNear: p.cartNear, CartInReach: p.cartInReach,
		DeathText: func(src DamageSource) (string, []string) { return deathText(p, src) }, Lunge: p.lunge,
		TickSpawnHold: p.tickSpawnHold, SpawnHold: func() *world.AreaHold { return p.spawnHold },
	}
}

// HostInside is the private state and steps of one host, for tests in test/ that start in a state
// the game reaches only by playing. The pointers are to the host's own fields.
type HostInside struct {
	// Difficulty sets the difficulty without telling anyone.
	Difficulty func(difficulty int32)
	// Overworld is the host's overworld, and EntityLoot are its mobs' loot tables; both nil at first.
	Overworld  **world.Dimension
	EntityLoot **loot.EntityTables
	// SetUpMobs gives the host its mobs and its villages.
	SetUpMobs func()
	// StartGlobal starts the goroutine that owns the player list; panicked is told of its panics, and
	// stop ends it. SetOnline makes ps the players online, after StartGlobal.
	StartGlobal func(panicked func(v any, stack []byte)) (stop func())
	SetOnline   func(ps ...*Player)
	// QueueGlobal keeps what Global listeners are to hear, in place of StartGlobal: tick runs what was handed over so
	// far, as one tick of the global owner does, and reports whether there was any.
	QueueGlobal func() (tick func() bool)
	// Adopt makes a player of another host one of this host's.
	Adopt func(p *Player)
	// Enter puts an adopted player in d at pos with chunk zones, as one with a client, so it goes to another
	// region the way players do; its tick there runs input. leave closes the zones.
	Enter func(p *Player, d *world.Dimension, pos mgl32.Vec3, input func()) (leave func())
	// FreeMoves takes every movement of a client as it is, unchecked.
	FreeMoves func()
	// Rules are the game rules, changed without telling anyone.
	Rules func() *gamerule.Rules
	// TuneCount is how many Tunes there are; every number from 0 below it is one.
	TuneCount Tune
	// HoverName is an item's name as a message shows it, "" for one nobody named.
	HoverName func(st ItemStack) string
	// Charged is what a crossbow has loaded, empty for none.
	Charged func(crossbow ItemStack) ItemStack
	// StacksWith reports whether two stacks join. FromNBT and ToNBT read and write an item as chunks and players save
	// it, and LoadedItem reads one saved in a holder such as a frame.
	StacksWith func(a, b ItemStack) bool
	FromNBT    func(saved map[string]any) ItemStack
	ToNBT      func(st ItemStack) map[string]any
	LoadedItem func(saved map[string]any) ItemStack
	// WithStored is st, a bundle or another item that holds items, with these in it, and StoredWeight what the items
	// in one weigh.
	WithStored   func(st ItemStack, items []ItemStack) ItemStack
	StoredWeight func(st ItemStack) int
	// FrostWalker makes someone on their first tick with Frost Walker; each call of walk is one tick of theirs, with
	// the feet at feet. Runs: r's region.
	FrostWalker func() (walk func(r *world.Region, feet mgl32.Vec3, onGround, riding bool, boots ItemStack))
	// Redstone are the settings of circuits and machines, which the host keeps to at once.
	Redstone func() *circuit.Settings
	// CastDown puts a fishing hook of p's at from, flying down, which has not looked for anything to catch yet. Runs: r's
	// region.
	CastDown func(r *world.Region, p *Player, from mgl32.Vec3) *HookInside
	// PourPowderSnow is a player's bucket of powder snow poured into the block target at pos: false if it may not go
	// there. Runs: r's region.
	PourPowderSnow func(p *Player, r *world.Region, pos cube.Pos, target, snow uint32) bool
	// Level is what the host was told of its world, Operators its operator list and Commands its commands.
	Level     *Level
	Operators **ops.List
	Commands  **command.Manager
	// CommandSource is the source of a command block at pos, and EntityType the type @e finds t by, empty for a player
	// that is no entity's owner.
	CommandSource func(r *world.Region, pos cube.Pos) *CommandBlockSource
	EntityType    func(t EntityTarget) string
	// Motives are the paintings there are. ThrowEnderEye puts an eye of ender at at, which flies nowhere, and CastHook
	// has p throw its fishing hook. Runs: w's or r's region.
	Motives       func() []Motive
	ThrowEnderEye func(w world.Place, at mgl32.Vec3)
	CastHook      func(r *world.Region, p *Player)
	// BuildGolem is what a pumpkin put at head makes of the blocks below it. Runs: r's region.
	BuildGolem func(r *world.Region, head cube.Pos)
	// LoadDiscs lets jukeboxes play, and Farm is what grows, fertilizes and composts.
	LoadDiscs func() error
	Farm      **farm.Ticker
	// HopperPush and HopperPull move one item from the hopper into the block at pos, and out of that block into the
	// hopper; false if none went. Runs: r's region.
	HopperPush, HopperPull func(hopper *Chest, r *world.Region, pos cube.Pos) bool
	// EquipSound is the sound of putting the item of that name on.
	EquipSound func(item string) string
	// ItemID is the network ID of an item, false for one there is not.
	ItemID func(st ItemStack) (int32, bool)
	// Target is e as a selector would have picked it. Runs: e's region.
	Target func(e *world.Entity) EntityTarget
	// Coppers is what each copper block is, nil without any.
	Coppers func() *copper.Table
	// Systems are the steps of the game as the listeners left them.
	Systems func() *Systems
	// GlobalSimulates reports whether the global loop simulates now, counting one of its ticks, and ClockPaused
	// whether clients are told that the clock stands still.
	GlobalSimulates, ClockPaused func() bool
	// RayBlocked reports whether a block is in an explosion's way from one place to another, and Exposure the
	// share of a box that one at that place reaches.
	RayBlocked func(r *world.Region, from, to mgl32.Vec3) bool
	Exposure   func(r *world.Region, at, lo, hi mgl32.Vec3) float32
	// NewBoat makes a boat that is not in the world, and LoadBoat loads one a chunk saved at feet, with extra
	// beside its place and type; nil if none came.
	NewBoat  func(wood int32, chest bool) *Boat
	LoadBoat func(r *world.Region, feet mgl32.Vec3, extra map[string]any) *Boat
	// Shapes are the boxes of the host's blocks.
	Shapes func() shape.Shapes
	// ProjectileSpec is what a projectile's definition says, PlayerArrow what it says of an arrow a player shoots,
	// and NewProjectile makes one that is not in the world yet (ProjectileInside.Add puts it there).
	ProjectileSpec func(id, group string) (ProjectileSpec, bool)
	PlayerArrow    func() (ProjectileSpec, bool)
	NewProjectile  func(spec ProjectileSpec, pos, dir mgl32.Vec3, speed float32, owner *Player) *Projectile
	// LoadEntity makes an entity a chunk was saved with, for Dimension.SetEntityLoader.
	LoadEntity func(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity) bool

	// TickVillages is the village work of a ticking chunk, and Villages the manager of r's villages.
	TickVillages func(r *world.Region, pos mcdb.ChunkPos)
	Villages     func(r *world.Region) *village.Manager
	// VillageEnv is what the managers ask of the host.
	VillageEnv func() village.Env
	// PlayerInVillage is what a spawn rule asks of r: whether a player within dist blocks of from is
	// in a village or within border blocks of one.
	PlayerInVillage func(r *world.Region, from path.Pos, dist, border int32) bool
}

// InsideHost returns the private state of s, or nil for a key that opens nothing.
func InsideHost(k inside.Key, s *Host) *HostInside {
	if !k.Valid() {
		return nil
	}
	return &HostInside{
		Difficulty: s.difficulty.Store, Overworld: &s.overworld, EntityLoot: &s.entityLoot, SetUpMobs: s.setUpMobs,
		StartGlobal: func(panicked func(v any, stack []byte)) func() {
			s.global = newGlobal(panicked)
			if s.game != nil {
				s.game.toGlobal.start(s.global.run)
			}
			return s.global.close
		},
		SetOnline: func(ps ...*Player) { s.global.list.Store(&ps) },
		Adopt:     func(p *Player) { p.s = s }, LoadEntity: s.loadEntity, QueueGlobal: s.queueGlobalForTest,
		Enter: s.enterForTest, FreeMoves: func() { s.handlers.movement = applyMovement }, Rules: s.ruleSet.Load,
		Coppers: func() *copper.Table { return s.coppers }, TuneCount: tuneCount, HoverName: hoverName, EquipSound: equipSound, Charged: crossbowCharged,
		StacksWith: ItemStack.stacksWith, FromNBT: itemFromNBT, LoadedItem: s.loadedItem,
		ToNBT:        func(st ItemStack) map[string]any { return st.nbt(0, false) },
		WithStored:   func(st ItemStack, items []ItemStack) ItemStack { return st.withStored(s.reg, items) },
		StoredWeight: func(st ItemStack) int { return int(st.storedWeight) }, ItemID: func(st ItemStack) (int32, bool) {
			it, ok := s.reg.Items.ByName(st.Name)
			return int32(it.ID), ok
		},
		Level: &s.level, Operators: &s.operators, Commands: &s.commands,
		CommandSource: func(r *world.Region, pos cube.Pos) *CommandBlockSource {
			return &CommandBlockSource{h: s, r: r, d: r.Dimension(), pos: pos}
		},
		EntityType:    EntityTarget.entityType,
		Motives:       func() []Motive { return s.game.motives.Get().List },
		ThrowEnderEye: func(w world.Place, at mgl32.Vec3) { (&EnderEye{s: s}).add(w, at) },
		CastHook:      func(r *world.Region, p *Player) { s.castHook(r, p) },
		BuildGolem:    func(r *world.Region, head cube.Pos) { s.buildGolem(r, head) },
		LoadDiscs: func() (err error) {
			s.discs, err = loadDiscs()
			return err
		},
		Farm: &s.farm, HopperPush: (*Chest).pushTo, HopperPull: (*Chest).pullFrom,
		Redstone: func() *circuit.Settings { return s.redstone },
		CastDown: func(r *world.Region, p *Player, from mgl32.Vec3) *HookInside {
			h := &FishingHook{s: s, owner: p, vel: mgl32.Vec3{0, -1, 0}, gravity: true}
			h.entity = r.Dimension().AddEntity(h.config(s.newUniqueID(), s.runtimeIDs.Add(1), from, h.rot))
			return &HookInside{Look: func() Hookable {
				h.target = nil
				h.hitCheck(r, from)
				return h.target
			}, Retrieve: func() { h.retrieve(r) }, Remove: h.remove}
		},
		PourPowderSnow: func(p *Player, r *world.Region, pos cube.Pos, target, snow uint32) bool {
			return s.game.replaceable(p, r, pos, target, snow) && s.placePowderSnow(r, pos, target, snow)
		},
		FrostWalker: func() func(*world.Region, mgl32.Vec3, bool, bool, ItemStack) {
			var f frostWalk
			return func(r *world.Region, feet mgl32.Vec3, onGround, riding bool, boots ItemStack) {
				s.frostWalkStep(r, &f, feet, onGround, riding, boots)
			}
		},
		Target:          func(e *world.Entity) EntityTarget { return EntityTarget{e: e} },
		Systems:         func() *Systems { return &s.game.sys },
		GlobalSimulates: s.globalSimulates, ClockPaused: s.clockPaused, RayBlocked: s.rayBlocked, Exposure: s.exposure,
		NewBoat: s.newBoat, LoadBoat: s.loadBoatForTest, Shapes: s.shapes,
		ProjectileSpec: s.projectileSpec, PlayerArrow: func() (ProjectileSpec, bool) { return s.projectileSpec(nameArrow, arrowGroupPlayer) }, NewProjectile: s.newProjectile,
		TickVillages: func(r *world.Region, pos mcdb.ChunkPos) { s.villages.chunkTick(r, pos) },
		Villages:     func(r *world.Region) *village.Manager { return s.villages.Manager(r) },
		VillageEnv:   func() village.Env { return villageEnv{s.villages} },
		PlayerInVillage: func(r *world.Region, from path.Pos, dist, border int32) bool {
			return (&spawnWorld{s: s, r: r, d: r.Dimension()}).PlayerInVillage(from, dist, border)
		},
	}
}

// queueGlobalForTest is HostInside.QueueGlobal.
func (s *Host) queueGlobalForTest() (tick func() bool) {
	var waiting []func()
	s.game.toGlobal.start(func(fn func()) { waiting = append(waiting, fn) })
	return func() bool {
		n := len(waiting)
		for i := range n {
			waiting[i]()
		}
		waiting = append(waiting[:0], waiting[n:]...)
		return n > 0
	}
}

// HookInside is a fishing hook of HostInside.CastDown. Runs: its region.
type HookInside struct {
	// Look has the hook look for something to catch where it was cast and is what it caught, nil for nothing.
	Look func() Hookable
	// Retrieve reels it in with its catch, and Remove takes it away.
	Retrieve, Remove func()
}

// MobInside is the private state and steps of one mob in the world, for tests in test/.
type MobInside struct {
	// Brain is the mob as actor/mob runs it.
	Brain *mob.Mob
	// Gone reports whether the mob left the world; a mob that is dying has not.
	Gone func() bool
	// Worn is what it has in an equipment slot (mob.EquipHead and so on).
	Worn func(slot int) ItemStack
	// SetInventorySlot puts st in a slot of the mob's own inventory.
	SetInventorySlot func(slot int, st ItemStack)
	// Apply is the start of its tick, which reads what its components and the world ask of it.
	Apply func()
	// EndWitherSpawn ends the time a new wither only grows in; false for any other mob and before its first tick.
	EndWitherSpawn func() bool
	// SetItem puts st in a slot of what it wears and holds, and shows it.
	SetItem func(slot int, st ItemStack)
	// ClientDriven reports whether the player's client moves it, sitting on it.
	ClientDriven func(p *Player) bool
	// Metadata is what clients are told of it, and Save what a chunk saves of it.
	Metadata func() protocol.EntityMetadata
	Save     func() (chunk.Entity, bool)
	// Wear puts st in an equipment slot of the mob in the world, with its sound.
	Wear func(slot int, st ItemStack)
	// Touch is what fire and the blocks in a box do to the mob, and it to them, as in its tick.
	Touch func(r *world.Region, lo, hi mgl32.Vec3)
	// EnchantArrow gives an arrow the enchantments of the bow it holds, and PushWithWeapon is the push of its
	// weapon's Knockback on a player.
	EnchantArrow   func(t *Projectile)
	PushWithWeapon func(p *Player)
	// LeaveVillage tells its village that the player by killed it, nil for none.
	LeaveVillage func(r *world.Region, by *Player)
}

// InsideMob returns the private state of m, or nil for a key that opens nothing.
func InsideMob(k inside.Key, m *Mob) *MobInside {
	if !k.Valid() {
		return nil
	}
	return &MobInside{
		Brain: m.m, Gone: func() bool { return m.gone },
		Worn: func(slot int) ItemStack { return m.items.stacks[slot] }, LeaveVillage: m.leaveVillage, EnchantArrow: m.enchantArrow, PushWithWeapon: func(p *Player) { m.weaponKnockback(p) },
		SetInventorySlot: func(slot int, st ItemStack) { m.m.SetInventorySlot(slot, mobItem(st)) }, ClientDriven: m.clientDriven,
		Apply: func() { m.apply(m.entity) }, EndWitherSpawn: func() bool {
			if m.wither == nil {
				return false
			}
			m.wither.spawn = 0
			return true
		}, SetItem: m.setItem, Metadata: m.metadata, Save: func() (chunk.Entity, bool) { return m.saveEntity(m.entity) }, Wear: m.wearItem,
		Touch: func(r *world.Region, lo, hi mgl32.Vec3) {
			m.s.tickHazardsFrom(r, m, lo, hi, mgl32.Vec3{}, m.s.touching(r, lo, hi))
		},
	}
}

// enterForTest is HostInside.Enter.
func (s *Host) enterForTest(p *Player, d *world.Dimension, pos mgl32.Vec3, input func()) (leave func()) {
	const radius = 2 // chunks
	p.dim, p.flush = d, func() {}
	p.uniqueID, p.runtimeID = s.newUniqueID(), s.runtimeIDs.Add(1)
	p.viewer = d.AddViewer(func(packet.Packet) {}, func() {})
	p.setRadius(radius)
	p.moveZones(pos)
	c := p.entityConfig(pos, world.Rotation{})
	c.Think, c.Spawn, c.Removed, c.SavePlayer = nil, nil, nil, nil
	c.Input = func(*world.Entity) { input() }
	p.entity = d.NewEntity(c)
	d.Add(p.entity)
	return p.viewer.Close
}

// InsideStackID returns the network ID a client names st by, 0 for a key that opens nothing.
func InsideStackID(k inside.Key, st ItemStack) int32 {
	if !k.Valid() {
		return 0
	}
	return st.netID
}

// ItemInside is the private state and steps of a dropped item, for tests in test/. Runs: its region.
type ItemInside struct {
	// NoClip reports whether its collision is off, while it rises out of closed-in blocks, and Resting whether it lies on
	// something.
	NoClip, Resting func() bool
	// Step is the part of its tick that moves it, from where it is with the speed it has now.
	Step func()
	// Thrower is who dropped it, behavior.NoID for nobody, and Fished whether a rod caught it.
	Thrower *behavior.ID
	Fished  *bool
	// Save is what a chunk saves of it, and Shown the packet that shows it to a client.
	Save  func() (chunk.Entity, bool)
	Shown func() (pk *packet.AddItemActor, ok bool)
}

// InsideItem returns the private state of i, or nil for a key that opens nothing.
func InsideItem(k inside.Key, i *ItemActor) *ItemInside {
	if !k.Valid() {
		return nil
	}
	return &ItemInside{
		NoClip: func() bool { return i.noClip }, Resting: func() bool { return i.onGround },
		Step: func() { i.next = thought{}; i.tick(i.entity) }, Thrower: &i.thrower, Fished: &i.fished,
		Save: func() (chunk.Entity, bool) { return i.saveEntity(i.entity) },
		Shown: func() (*packet.AddItemActor, bool) {
			pk, ok := i.addPacket(i.entity, ItemView{Stack: i.stack}).(*packet.AddItemActor)
			return pk, ok
		},
	}
}

// CommandBlockInside is the private state of a command block, for tests in test/. Runs: its region.
type CommandBlockInside struct {
	// Auto lets it run without power, and ConditionMet is what a conditional one last found of the block behind it.
	Auto, ConditionMet *bool
}

// InsideCommandBlock returns the private state of cb, or nil for a key that opens nothing.
func InsideCommandBlock(k inside.Key, cb *CommandBlock) *CommandBlockInside {
	if !k.Valid() {
		return nil
	}
	return &CommandBlockInside{Auto: &cb.auto, ConditionMet: &cb.conditionMet}
}

// HandlersInside are the handlers a Setup ended up with, for tests in test/.
type HandlersInside struct {
	// Handler is the handler of the packets with this ID, nil for none, and Movement the one of movements.
	Handler  func(id uint32) func(p *Player, pk packet.Packet)
	Movement MovementHandler
	// Think runs the think steps for a player with nothing in it.
	Think func()
}

// InsideHandlers ends s and returns its handlers, or nil for a key that opens nothing.
func InsideHandlers(k inside.Key, s *Setup) *HandlersInside {
	if !k.Valid() {
		return nil
	}
	h := s.freeze()
	p := &Player{s: &Host{handlers: h}}
	return &HandlersInside{Handler: h.handler, Movement: h.movement, Think: func() { p.think(nil) }}
}

// LooseInside is the private state and steps of a thing that is no mob and falls or hangs: lit TNT, a falling block, a
// dropped item, an experience orb or a leash knot, for tests in test/. Runs: its region.
type LooseInside struct {
	// Gone reports whether it left the world or was taken.
	Gone func() bool
	// Step is one tick of it.
	Step func(r *world.Region)
	// Velocity is its speed in blocks a tick, nil for a knot.
	Velocity *mgl32.Vec3
}

// InsideLoose returns the private state of v, or nil for a key that opens nothing and for any other thing.
func InsideLoose(k inside.Key, v any) *LooseInside {
	if !k.Valid() {
		return nil
	}
	switch v := v.(type) {
	case *PrimedTNT:
		return &LooseInside{Gone: func() bool { return v.gone }, Velocity: &v.vel, Step: func(r *world.Region) { v.think(v.entity); v.move(r, v.entity) }}
	case *FallingBlock:
		return &LooseInside{Gone: func() bool { return v.gone }, Velocity: &v.vel, Step: func(r *world.Region) { v.think(v.entity); v.move(r, v.entity) }}
	case *ItemActor:
		return &LooseInside{Gone: func() bool { return v.taken }, Velocity: &v.vel, Step: func(*world.Region) { v.tick(v.entity) }}
	case *XPOrb:
		return &LooseInside{Gone: func() bool { return v.taken }, Velocity: &v.body.vel, Step: func(*world.Region) { v.tick(v.entity) }}
	case *LeashKnot:
		return &LooseInside{Gone: func() bool { return v.gone }, Step: func(*world.Region) { v.tick(v.entity) }}
	}
	return nil
}

// JukeboxInside is the private state of a jukebox, for tests in test/. Runs: its region.
type JukeboxInside struct {
	// Record is the disc in it, none for an empty one.
	Record func() ItemStack
	// Playing reports whether clients are told of its song, and Finished whether the song is over.
	Playing, Finished func() bool
	// SongTick is the part of its tick that plays the song.
	SongTick func()
}

// InsideJukebox returns the private state of the jukebox at pos, or nil for a key that opens nothing and for any other
// block. Runs: r's region.
func InsideJukebox(k inside.Key, r *world.Region, pos cube.Pos) *JukeboxInside {
	e, ok := slotBlockAt(r, pos).(*jukeboxEntity)
	if !ok || !k.Valid() {
		return nil
	}
	return &JukeboxInside{
		Record: func() ItemStack { return e.record }, Playing: func() bool { return e.handle != 0 },
		Finished: func() bool { return e.finished }, SongTick: func() { e.songTick(r, pos) },
	}
}

// RideInside is the private state and steps of a vehicle, for tests in test/. Runs: the vehicle's region.
type RideInside struct {
	// Entity is the vehicle's entity, and Seats is who sits on it.
	Entity *world.Entity
	Seats  *ride.Vehicle
	// Away are the unique IDs of the riders out of the game whose seats wait for them.
	Away func() []int64
	// Move moves the vehicle and takes the players on it along. LetOffAll takes everyone off, and Settle lets
	// go of the riders who are gone.
	Move              func(m world.Movement) bool
	LetOffAll, Settle func()
}

// InsideRide returns the private state of the boat, minecart or mob v, or nil for anything else and for a
// key that opens nothing.
func InsideRide(k inside.Key, v any) *RideInside {
	o, ok := v.(seatOwner)
	if !ok || !k.Valid() {
		return nil
	}
	return &RideInside{
		Entity: o.rideEntity(), Seats: o.riders(),
		Away: func() []int64 {
			if keeper, ok := o.(seatKeeper); ok {
				return *keeper.away()
			}
			return nil
		},
		Move:      func(m world.Movement) bool { return moveVehicle(o, m) },
		LetOffAll: func() { letOffAll(o) }, Settle: func() { settleRiders(o) },
	}
}

// MinecartInside is the private state and steps of a minecart, for tests in test/. Runs: its region.
type MinecartInside struct {
	// Cart is its movement.
	Cart *vehicle.Cart
	// Gone reports whether it broke or was removed.
	Gone func() bool
	// Lit reports whether a TNT cart burns, Fuse is the ticks it has left, and Light lights it.
	Lit   func() bool
	Fuse  *int32
	Light func(fuse int32) bool
	// Use is a click of the player on it, and Remove takes it away with no drops.
	Use    func(p *Player)
	Remove func(r *world.Region)
	// Save is what a chunk saves of it.
	Save func() (chunk.Entity, bool)
	// AwaitRiders makes it wait for mobs that rode it when it was saved, by their IDs.
	AwaitRiders func(ids ...int64)
	// Think works out its next move, and Forget drops that move.
	Think, Forget func()
}

// InsideMinecart returns the private state of m, or nil for a key that opens nothing.
func InsideMinecart(k inside.Key, m *Minecart) *MinecartInside {
	if !k.Valid() {
		return nil
	}
	return &MinecartInside{
		Cart: &m.cart, Gone: func() bool { return m.gone },
		Lit: func() bool { return m.lit }, Fuse: &m.fuse, Light: m.light,
		Use: m.use, Remove: m.remove, Save: func() (chunk.Entity, bool) { return m.saveEntity(m.entity) },
		AwaitRiders: func(ids ...int64) { m.awayIDs, m.awayTicks = ids, reseatTicks },
		Think:       func() { m.think(m.entity) }, Forget: func() { m.next = thought{} },
	}
}

// loadBoatForTest is HostInside.LoadBoat.
func (s *Host) loadBoatForTest(r *world.Region, feet mgl32.Vec3, extra map[string]any) *Boat {
	pos := feet.Add(mgl32.Vec3{0, vehicle.BoatOffset, 0})
	data := map[string]any{
		nbtkey.Identifier: entityname.Boat,
		nbtkey.Pos:        []any{pos[0], pos[1], pos[2]},
		nbtkey.Rotation:   []any{float32(0), float32(0)},
		nbtkey.Variant:    int32(0),
	}
	maps.Copy(data, extra)
	id := s.newUniqueID()
	if !s.loadBoat(r, mcdb.ChunkPos{}, chunk.Entity{ID: id, Data: data}, entityname.Boat) {
		return nil
	}
	for _, e := range r.AppendEntities(nil) {
		if b, ok := e.Owner().(*Boat); ok && e.UniqueID() == id {
			return b
		}
	}
	return nil
}

// BoatInside is the private state and steps of a boat, for tests in test/. Runs: its region.
type BoatInside struct {
	// Name is the name its item had.
	Name *string
	// Motion is its movement and what bubble columns made of it.
	Motion *vehicle.Boat
	// Buoyancy is the buoyant component its client is told of, false for none, and FlagsTwo its second
	// 64 actor flags.
	Buoyancy func() (data string, ok bool)
	FlagsTwo func() int64
	// Sink is the sink event of a down column.
	Sink func()
	// Use is a click of the player on it.
	Use func(p *Player)
	// LeashHolder is who holds its lead, behavior.NoID for nobody; SetLeashHolder ties it, SavedLeasher is the
	// holder a chunk saves with it, and LeashTick is the lead's part of its tick.
	LeashHolder    func() behavior.ID
	SetLeashHolder func(id behavior.ID)
	SavedLeasher   func() any
	LeashTick      func(r *world.Region)
	// Save is what a chunk saves of it.
	Save func() (chunk.Entity, bool)
	// Think works out its next move, and Forget drops that move.
	Think, Forget func()
}

// InsideBoat returns the private state of b, or nil for a key that opens nothing.
func InsideBoat(k inside.Key, b *Boat) *BoatInside {
	if !k.Valid() {
		return nil
	}
	save := func() (chunk.Entity, bool) { return b.saveEntity(b.entity) }
	return &BoatInside{
		Name: &b.name, Motion: &b.motion, Buoyancy: b.buoyancyData, FlagsTwo: b.flagsTwo, Sink: b.sink, Use: b.use,
		LeashHolder: func() behavior.ID { return b.leashHolder }, SetLeashHolder: b.setLeashHolder,
		SavedLeasher: func() any { saved, _ := save(); return saved.Data[mobKeyLeasher] },
		LeashTick:    func(r *world.Region) { b.leashTick(r, b.entity) },
		Save:         save, Think: func() { b.think(b.entity) }, Forget: func() { b.next = thought{} },
	}
}

// ProjectileInside is the private state and steps of a projectile, for tests in test/.
type ProjectileInside struct {
	// FireTicks is how long it burns.
	FireTicks *int32
	// Start is where it was shot from.
	Start func() mgl32.Vec3
	// Power, Punch and Pierce are what its bow's enchantments of these names give it: Power's level, the push in
	// blocks a tick, and how many more entities it may fly through.
	Power, Pierce *int32
	Punch         *float32
	// Gone reports whether it left the world.
	Gone func() bool
	// Add puts one from HostInside.NewProjectile in w.
	Add func(w world.Place)
	// HitMob is its hit on a mob from the place at, and Fly the part of its tick that moves it and finds what it hits.
	// Runs: r's region.
	HitMob func(m *Mob, at mgl32.Vec3)
	Fly    func(r *world.Region)
	// Deflect is a hit of by that sends it off along dir. Runs: its region.
	Deflect func(dir mgl32.Vec3, by *Player)
	// TeleportOwner is what an ender pearl does to its thrower where it lands. Runs: r's region.
	TeleportOwner func(r *world.Region, at mgl32.Vec3)
}

// InsideProjectile returns the private state of t, or nil for a key that opens nothing.
func InsideProjectile(k inside.Key, t *Projectile) *ProjectileInside {
	if !k.Valid() {
		return nil
	}
	return &ProjectileInside{
		FireTicks: &t.fireTicks, Start: func() mgl32.Vec3 { return t.start }, Power: &t.power, Pierce: &t.pierce, Punch: &t.punch, Gone: func() bool { return t.gone }, Add: t.add, TeleportOwner: t.teleportOwner,
		Deflect: func(dir mgl32.Vec3, by *Player) { t.deflect(dir, by) }, HitMob: t.hitMob, Fly: func(r *world.Region) { t.fly(r, t.entity) },
	}
}
