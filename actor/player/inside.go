package player

import (
	"log/slog"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Start says what InsidePlayer makes a player and its host from.
type Start struct {
	// Registry holds the blocks and items. It must be set.
	Registry *registry.Registry
	// Dimension is the world the player stands in, nil for none. The fields below need one.
	Dimension *world.Dimension
	// Drops is what each block drops.
	Drops *loot.Table
	// Register adds listeners before the game's systems are frozen, nil for none.
	Register func(*Setup)
	// Owned makes the player's entity found as the player, as the engine finds a real player's.
	Owned bool
	// Machines lets blocks hold on to their neighbours and furnaces burn.
	Machines bool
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
	p := &Player{s: s, gameMode: GameModeSurvival, abilities: DefaultAbilities(), attributes: DefaultAttributes()}
	for slot, it := range map[int]ItemStack{
		0:                {Name: itemname.NetheriteSword, Count: 1},
		startEmeraldSlot: {Name: itemname.Emerald, Count: startEmeralds},
		startHelmetSlot:  {Name: itemname.DiamondHelmet, Count: 1},
	} {
		it.netID = s.stackIDs.Add(1)
		p.inventory.main[slot] = it
	}
	if st.Dimension == nil {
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
	if st.Machines {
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
	// Mount seats the player on a minecart, and Rides reports whether it rides anything.
	Mount func(m *Minecart)
	Rides func() bool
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
		Mount:       func(m *Minecart) { mount(m, p) },
		Rides:       func() bool { return p.vehicle != nil },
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
	// Adopt makes a player of another host one of this host's.
	Adopt func(p *Player)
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
			return s.global.close
		},
		SetOnline: func(ps ...*Player) { s.global.list.Store(&ps) },
		Adopt:     func(p *Player) { p.s = s }, LoadEntity: s.loadEntity,
		TickVillages: func(r *world.Region, pos mcdb.ChunkPos) { s.villages.chunkTick(r, pos) },
		Villages:     func(r *world.Region) *village.Manager { return s.villages.Manager(r) },
		VillageEnv:   func() village.Env { return villageEnv{s.villages} },
		PlayerInVillage: func(r *world.Region, from path.Pos, dist, border int32) bool {
			return (&spawnWorld{s: s, r: r, d: r.Dimension()}).PlayerInVillage(from, dist, border)
		},
	}
}

// MobInside is the private state and steps of one mob in the world, for tests in test/.
type MobInside struct {
	// Brain is the mob as actor/mob runs it.
	Brain *mob.Mob
	// Gone reports whether the mob left the world; a mob that is dying has not.
	Gone func() bool
	// Worn is what it has in an equipment slot (mob.EquipHead and so on).
	Worn func(slot int) ItemStack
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
		Worn: func(slot int) ItemStack { return m.items.stacks[slot] }, LeaveVillage: m.leaveVillage,
	}
}
