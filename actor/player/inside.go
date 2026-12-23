package player

import (
	"log/slog"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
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
	// Difficulty sets the host's difficulty without telling anyone.
	Difficulty func(difficulty int32)
	// Overworld is the host's overworld, and SetUpMobs gives the host its mobs.
	Overworld **world.Dimension
	SetUpMobs func()

	// Place puts the player's feet at a place, with no teleport.
	Place func(feet mgl32.Vec3)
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
		GameMode: &p.gameMode, Flush: &p.flush,
		Difficulty: p.s.difficulty.Store,
		Overworld:  &p.s.overworld, SetUpMobs: p.s.setUpMobs,
		Place: func(feet mgl32.Vec3) { p.entity.Apply(world.Movement{Pos: positionAt(feet)}) },
		Sleep: func(r *world.Region, head cube.Pos, setSpawn bool) (BedResult, bool) {
			i := slices.Index(bedResults[:], p.startSleep(r, head, setSpawn))
			return BedResult(i), i >= 0
		},
		PearlLanded: p.pearlTeleport,
		Mount:       func(m *Minecart) { mount(m, p) },
		Rides:       func() bool { return p.vehicle != nil },
	}
}
