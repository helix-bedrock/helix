package player

import (
	"log/slog"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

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
	// Queued waits until what was queued for all players, such as one's new abilities, is sent.
	Queued func()
	// MobLog has the host's mobs log to l. Call it before a mob is made.
	MobLog func(l *slog.Logger)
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
	// DueTrader has a wandering trader due in the first of the dimensions, as a roll that hit does,
	// and TickTraders is a tick of every schedule. Global owner only.
	DueTrader, TickTraders func()
	// Maps are the world's maps, and SaveLists writes everything the host itself saves beside the chunks that changed: maps,
	// villages, traders and points of interest.
	Maps      *worldmap.Store
	SaveLists func()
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
		Difficulty: s.difficulty.Store, Overworld: &s.overworld, EntityLoot: &s.entityLoot, SetUpMobs: s.setUpMobs, MobLog: func(l *slog.Logger) { s.mobs.Log = l },
		Queued: func() { s.global.call(func() {}) },
		StartGlobal: func(panicked func(v any, stack []byte)) func() {
			s.global = newGlobal(panicked)
			if s.game != nil {
				s.game.toGlobal.start(s.global.run)
			}
			return s.global.close
		},
		SetOnline: func(ps ...*Player) {
			s.global.list.Store(&ps)
			s.server.roll = roll{}
			for _, p := range ps {
				s.server.roll.add(p)
			}
		},
		Adopt: func(p *Player) { p.s = s }, LoadEntity: s.loadEntity, QueueGlobal: s.queueGlobalForTest,
		Enter: s.enterForTest, FreeMoves: func() { s.handlers.movement = applyMovement }, Rules: s.ruleSet.Load,
		Coppers: func() *copper.Table { return s.coppers }, TuneCount: tuneCount, HoverName: hoverName, EquipSound: equipSound, Charged: crossbowCharged,
		StacksWith: ItemStack.StacksWith, FromNBT: item.FromNBT, LoadedItem: s.loadedItem,
		ToNBT:        func(st ItemStack) map[string]any { return st.NBT(0, false) },
		WithStored:   func(st ItemStack, items []ItemStack) ItemStack { return st.WithStored(s.reg, items) },
		StoredWeight: func(st ItemStack) int { return int(st.HoldsWeight) }, ItemID: func(st ItemStack) (int32, bool) {
			it, ok := s.reg.Items.ByName(st.Name)
			return int32(it.ID), ok
		},
		Level: &s.level, Operators: &s.server.operators, Commands: &s.commands,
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
		Maps: s.maps, SaveLists: s.saveLists,
		TickVillages: func(r *world.Region, pos mcdb.ChunkPos) { s.villages.chunkTick(r, pos) },
		Villages:     func(r *world.Region) *village.Manager { return s.villages.Manager(r) },
		VillageEnv:   func() village.Env { return villageEnv{s.villages} },
		DueTrader: func() {
			if len(s.traders) == 0 { // a host not made by New
				s.setUpTraders()
				s.mobEvents, _ = gamerule.LoadMobEvents(nil)
			}
			t := s.traders[0]
			t.mu.Lock()
			defer t.mu.Unlock()
			for now := int64(0); !t.schedule.Due(); now += daytime.DayLength {
				t.schedule.Tick(now, rolls{s.Rand()})
			}
			t.unsaved = true
		},
		TickTraders: s.traderTick,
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
