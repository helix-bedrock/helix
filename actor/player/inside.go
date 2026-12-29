package player

import (
	"log/slog"
	"math/rand/v2"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/commandblock"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/block/place"
	"github.com/helix-bedrock/helix/game/aimassist"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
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
	// Ticker ticks the blocks of the dimension internal/playertest opens, nil for none.
	Ticker world.BlockTicker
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
	s := (&Host{redstone: circuit.NewSettings(circuit.DefaultConfig()), reg: st.Registry, log: slog.New(slog.DiscardHandler), level: Level{GameMode: GameModeCreative}}).putOn(&Server{})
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
		it.NetID = s.stackIDs.Add(1)
		p.inventory.main[slot] = it
	}
	if st.Dimension == nil && st.Register == nil {
		return p, nil
	}
	var err error
	if s.chests, err = newChestTable(st.Registry.Blocks); err != nil {
		return nil, err
	}
	s.aimAssist = aimassist.NewTable(st.Registry.CameraAimAssist)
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
	s.tuning, s.foods = newTuningOver(s.game.tuning), item.Foods(st.Registry.Items)
	s.mobFoods = mobFoodTable(s.foods)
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
		if s.furnaces, err = container.LoadFurnaceFacts(); err != nil {
			return nil, err
		}
	}
	s.structures = newStructureStore(nil)
	s.commandBlocks = commandblock.NewTable(st.Registry.Blocks)
	if s.place, err = place.New(st.Registry.Blocks, s.attach); err != nil {
		return nil, err
	}
	st.Dimension.SetBlockEntities(chestEntities{s: s})
	c := world.EntityConfig{UniqueID: s.newUniqueID(), RuntimeID: 1, Pos: mgl32.Vec3{4, 0, 5}}
	if st.Owned {
		c.Owner, c.Target = p, targetKind(p)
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
