// Package open opens a server's world and closes it again: the folder and its stores, level.dat, the
// three dimensions with vanilla's block tickers, and everything of the world that is loaded and
// saved with them. It sits above the players, whose Host the block tickers call.
//
// API: internal; plugins reach what it opens through helix.Server.
package open

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/endfight"
	"github.com/helix-bedrock/helix/game/function"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/game/tickingarea"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/server/config"
	"github.com/helix-bedrock/helix/server/pack"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/generator"
	"github.com/helix-bedrock/helix/world/level"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// Storage replaces where the world and its players are kept. Every
// field is optional: by default both live in the world folder, in Helix's
// own format (world/hx), which converts to and from BDS's without loss.
type Storage struct {
	// World replaces the default world store (chunks and level keys)
	// completely. level.dat is still kept in the world folder.
	World mcdb.WorldStore
	// Players replaces the default player store, for example with one
	// database shared by every server of a network.
	Players mcdb.PlayerStore
}

// Config is what a World is opened with. The settings are helix.Config's of the same names,
// where each is explained.
type Config struct {
	// Log takes what the world logs.
	Log *slog.Logger
	// Registry has the blocks, items and biomes, frozen.
	Registry *registry.Registry
	// Host returns what runs the players, nil before the server started them.
	Host func() *player.Host
	// OnPanic takes a panic of the world's own goroutines and where it happened.
	OnPanic func(v any, stack []byte)
	// Redstone is every number redstone runs by, which may change while the world is open.
	Redstone *circuit.Settings

	// WorldsDir is the folder of the worlds, LevelName the world's folder in it.
	WorldsDir, LevelName string
	// Storage replaces where the world and players are kept.
	Storage Storage
	// WorldType names the world type, WorldTypeOptions is its own setting, and Generators are
	// the types there are, nil for the vanilla ones.
	WorldType, WorldTypeOptions string
	Generators                  generator.Types
	// Seed is a new world's seed, nil for a random one.
	Seed *int64
	// Generator, when set, makes the overworld's chunks instead of the world type.
	Generator world.Generator
	// BlockTicker replaces vanilla's block tickers.
	BlockTicker world.BlockTicker
	// TickDistance and EntityViewRadius2 are world.Config's SimulationDistance and
	// EntityViewRadius2.
	TickDistance, EntityViewRadius2 int32
	// MobSpawning, Achievements and AllowCheats are the settings of those names.
	MobSpawning, Achievements, AllowCheats bool
	// Workers tick the regions, together with those of the server's other worlds; nil for
	// goroutines of the world's own, one per CPU.
	Workers *world.Workers
	// SaveAllTimeout is how long /save hold waits for the loaded chunks to be saved. 0 is
	// DefaultSaveAllTimeout.
	SaveAllTimeout time.Duration
	// SprintTimeout is how long /tick sprint may take (world.Scheduler.SetSprintTimeout).
	SprintTimeout time.Duration
	// OverrunLogInterval and SubChunkRate are world.Config's.
	OverrunLogInterval time.Duration
	SubChunkRate       int
	// OverwriteOperatorBlocks is helix.Config's: off, every dimension keeps the blocks only an
	// operator may break (world.Config.Kept).
	OverwriteOperatorBlocks bool
}

// World is a server's open world. Its fields are set by Open and only read after it; before
// that they are nil.
type World struct {
	conf Config

	// db is the world folder's database, open even when Storage replaces both stores.
	db *hxdb.DB
	// Store is the store of the chunks and level keys.
	Store mcdb.WorldStore
	// playerStore is the players' store behind PlayerSaves, which nothing else may bypass.
	playerStore mcdb.PlayerStore
	// PlayerSaves is the store of the players, with what the disk did not take yet.
	PlayerSaves *world.PlayerSaves
	// Level is what the players read of level.dat.
	Level player.Level
	// Scheduler ticks the regions of every dimension; Clock is the world's time.
	Scheduler *world.Scheduler
	Clock     *daytime.Clock
	// Overworld, Nether and End are the dimensions.
	Overworld, Nether, End *world.Dimension
	// Fight is the End's dragon fight.
	Fight *endfight.Fight
	// Weather is the world's weather, ChunkWeather the overworld's lightning, ice and snow.
	Weather      *weather.Weather
	ChunkWeather *weather.Ticker

	// Circuits, Fire, Farm, Liquids and Falling are vanilla's redstone, fire, farming, water and
	// lava (also the world's Settler) and falling block rules, nil with a custom BlockTicker.
	Circuits *circuit.Ticker
	// Blocks is the ticker every dimension runs: vanilla's, or the custom one.
	Blocks  world.BlockTicker
	Fire    *fire.Ticker
	Farm    *farm.Ticker
	Liquids *liquid.Liquids
	Falling *fall.Table

	// Portals, Scoreboard, MobEvents (the mob event switches) and TickingAreas are loaded and
	// saved with the world, each in its own level keys.
	Portals      *portal.Portals
	Scoreboard   *scoreboard.Board
	MobEvents    *gamerule.MobEvents
	TickingAreas *tickingarea.Areas
	// Schedule is the functions set to run later, in level keys of their own too.
	Schedule *function.Schedule
	// Packs are the behaviour packs the world uses, the topmost first.
	Packs pack.Stack
	// Saves is what /save works on.
	Saves *HeldSaves
	// levelMu lets one save of level.dat run at a time.
	levelMu sync.Mutex
}

// New returns a World that is not open yet.
func New(c Config) *World {
	w := &World{conf: c}
	w.Saves = &HeldSaves{w: w}
	return w
}

// Dimensions are the open dimensions: the overworld, the Nether and the End.
func (w *World) Dimensions() []*world.Dimension {
	var out []*world.Dimension
	for _, d := range []*world.Dimension{w.Overworld, w.Nether, w.End} {
		if d != nil {
			out = append(out, d)
		}
	}
	return out
}

// Open opens the world folder WorldsDir/LevelName and the stores. A BDS
// world there is converted to Helix's format first (level.Prepare). A new
// world gets LevelName as its name.
func (w *World) Open() error {
	dir := filepath.Join(w.conf.WorldsDir, w.conf.LevelName)
	if err := level.Prepare(w.conf.Log.With("part", "storage"), dir); err != nil {
		return err
	}
	kind, err := level.KindOf(dir)
	if err != nil {
		return err
	}
	isNew := kind == level.None
	db, err := hxdb.Config{Log: w.conf.Log.With("part", "storage"), Blocks: w.conf.Registry.Blocks, SkipBlockEntities: true, LightItems: player.LoadsCold}.Open(dir)
	if err != nil {
		return fmt.Errorf("helix: open world %q: %w", dir, err)
	}
	ldat := db.LevelDat()
	if isNew {
		w.newLevel(ldat)
	}
	w.Weather = weather.New(weather.Levels{Rain: ldat.RainLevel, Thunder: ldat.LightningLevel, RainTime: ldat.RainTime, ThunderTime: ldat.LightningTime},
		ldat.DoWeatherCycle, uint64(ldat.RandomSeed)^uint64(time.Now().UnixNano()), w.broadcastLevelEvent) //nolint:gosec // a seed
	worldType, gt, err := w.worldType(ldat.Generator, isNew)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("helix: open world %q: %w", dir, err)
	}
	ldat.Generator = gt.Level
	w.useStores(db)
	w.openPacks(dir)
	// BDS never saves a count of 0: it starts at -1 and goes down. A Helix world made before
	// Helix kept the count has 0, and its players saved small IDs, which -1 stays clear of.
	if ldat.WorldStartCount == 0 {
		ldat.WorldStartCount = -1
	}
	// Achievements may change level.dat (a new world starts in survival), so they are decided
	// before this run takes its values from it.
	achievements := w.openAchievements(ldat, dir, isNew)
	w.Level = levelOf(ldat)
	w.Level.Achievements = achievements
	// As BDS: this run's entity IDs take the count read, and the next run takes one less.
	ldat.WorldStartCount--
	w.Level.NoMobSpawning = !w.conf.MobSpawning
	w.Level.NoCheats = !w.conf.AllowCheats || w.Level.Achievements
	w.Scheduler = w.newScheduler()
	w.Scheduler.SetPanicHandler(w.conf.OnPanic)
	w.Scheduler.SetSprintTimeout(w.conf.SprintTimeout)
	w.Scheduler.SetCurrentTick(ldat.CurrentTick)
	w.openClock(ldat)
	if err := w.openOverworld(worldType, gt, ldat.RandomSeed, ldat.FlatWorldLayers, ldat.RandomTickSpeed, ldat.DoFireTick, isNew); err != nil {
		w.Scheduler.Close()
		_ = db.Close()
		return fmt.Errorf("helix: open world %q: %w", dir, err)
	}
	if w.Circuits != nil {
		w.Circuits.SetClock(w.Clock)
	}
	if w.Farm != nil {
		w.Farm.SetClock(w.Clock)
	}
	w.conf.Log.Info("World opened", "dir", dir, "name", w.Level.Name, "new", isNew, "type", worldType, "seed", ldat.RandomSeed, "spawn", [2]int32{ldat.SpawnX, ldat.SpawnZ})
	return nil
}

// newScheduler is the world's scheduler, on the workers it was given.
func (w *World) newScheduler() *world.Scheduler {
	if w.conf.Workers == nil {
		return world.NewScheduler(0)
	}
	return w.conf.Workers.NewScheduler()
}

// newLevel fills in a new world's level.dat: its name, the configured seed and the
// first weather times.
func (w *World) newLevel(ldat *leveldat.Data) {
	ldat.LevelName = w.conf.LevelName
	// What BDS reads for a world it has never started.
	ldat.WorldStartCount = -1
	ldat.RandomSeed = config.RandomSeed()
	if w.conf.Seed != nil {
		ldat.RandomSeed = *w.conf.Seed
	}
	ldat.RainTime, ldat.LightningTime = weather.NewTimes(uint64(ldat.RandomSeed)) //nolint:gosec // a seed
}

// useStores keeps the open database and the world and player stores on it, unless the
// configuration replaces them.
func (w *World) useStores(db *hxdb.DB) {
	w.db, w.Store, w.playerStore = db, mcdb.WorldStore(db), mcdb.PlayerStore(db)
	if st := w.conf.Storage.World; st != nil {
		w.Store = st
	}
	if st := w.conf.Storage.Players; st != nil {
		w.playerStore = st
	}
	w.PlayerSaves = world.NewPlayerSaves(w.playerStore, w.conf.Log.With("part", "world"))
}

// levelOf is the level.dat values the players read.
func levelOf(ldat *leveldat.Data) player.Level {
	return player.Level{
		Name:       ldat.LevelName,
		Seed:       ldat.RandomSeed,
		StartCount: ldat.WorldStartCount,
		GameMode:   ldat.GameType,
		Difficulty: ldat.Difficulty,
		Spawn:      [3]int32{ldat.SpawnX, ldat.SpawnY, ldat.SpawnZ},
		Generator:  ldat.Generator,
		Rules:      gamerule.Load(ldat),
	}
}

// openAchievements decides whether the world gives achievements ([level.OpenAchievements]). With
// the achievements setting off nothing is looked at and nothing is written. It reports whether the
// world gives them.
func (w *World) openAchievements(ldat *leveldat.Data, dir string, isNew bool) bool {
	if !w.conf.Achievements {
		return false
	}
	if !level.OpenAchievements(ldat, dir, isNew) {
		w.conf.Log.Warn("This world gives no achievements: it has had cheats on or was creative. Only a world that never was can give them", "world", ldat.LevelName)
		return false
	}
	if w.conf.AllowCheats {
		w.conf.Log.Info("Players cannot run cheat commands, because achievements are on")
	}
	return true
}

// worldType picks the world type: the configured one, else the one level.dat
// names, else vanilla for a new world. Its level.dat number is filled in.
func (w *World) worldType(levelType int32, isNew bool) (string, generator.Type, error) {
	types := w.conf.Generators
	if types == nil {
		types = generator.Default()
	}
	name := w.conf.WorldType
	switch {
	case name != "":
	case isNew:
		name = generator.NameVanilla
	default:
		name = generator.ForLevel(levelType)
	}
	t, ok := types[name]
	if !ok || t.New == nil {
		return "", generator.Type{}, fmt.Errorf("unknown world type %q (have %s)", name, strings.Join(types.Names(), ", "))
	}
	if t.Level == 0 {
		t.Level = generator.LevelInfinite
	}
	if !isNew && w.conf.WorldType != "" && t.Level != levelType {
		w.conf.Log.Warn("the world was made as another type: chunks it has not saved yet are made as the configured type", "type", name, "level.dat", generator.ForLevel(levelType))
	}
	return name, t, nil
}

// openOverworld starts the overworld with the world type's generator.
func (w *World) openOverworld(typeName string, gt generator.Type, seed int64, flatLayers string, randomTickSpeed int32, doFireTick, isNew bool) error {
	conf := world.DefaultConfig()
	conf.Log, conf.Dim, conf.Store, conf.PlayerSaves = w.conf.Log.With("part", "world"), mcdb.Overworld, w.Store, w.PlayerSaves
	conf.Blocks, conf.Biomes, conf.SimulationDistance = w.conf.Registry.Blocks, w.conf.Registry.Biomes, w.conf.TickDistance
	conf.EntityViewRadius2 = w.conf.EntityViewRadius2
	conf.OverrunLogInterval, conf.SubChunkRate = w.conf.OverrunLogInterval, w.conf.SubChunkRate
	// Command and structure blocks run whatever else floods their chunk with ticks.
	conf.OperatorTicks = uint64(attach.Operator)
	if !w.conf.OverwriteOperatorBlocks {
		conf.Kept = uint64(attach.OperatorOnly)
	}
	conf.Scheduler, conf.RandomTickSpeed = w.Scheduler, randomTickSpeed
	if shield, ok := w.conf.Registry.Items.ByName(itemname.Shield); ok {
		conf.ShieldID = int32(shield.ID)
	}
	if err := w.openPortals(); err != nil {
		return err
	}
	w.openScoreboard()
	w.openMobEvents()
	w.openTickingAreas()
	w.openSchedule()
	conf.Ticker = w.conf.BlockTicker
	if conf.Ticker == nil {
		circuits, err := w.vanillaTicker(doFireTick)
		if err != nil {
			return err
		}
		conf.Ticker = circuits
		conf.Settler = w.Liquids
		conf.BlockRemoved = func(r *world.Region, pos cube.Pos, old uint32) {
			w.Portals.FrameRemoved(r, pos, old)
			w.Farm.BlockRemoved(r, pos, old)
		}
	}
	w.Blocks = conf.Ticker
	vanilla := conf.BlockRemoved
	conf.BlockRemoved = func(r *world.Region, pos cube.Pos, old uint32) {
		if vanilla != nil {
			vanilla(r, pos, old)
		}
		if h := w.conf.Host(); h != nil {
			h.POIBlockRemoved(r, pos, old)
		}
	}
	r, _ := mcdb.Overworld.Range()
	conf.Generator = w.conf.Generator
	if conf.Generator == nil {
		g, err := gt.New(generator.Context{
			Registry: w.conf.Registry, Seed: seed, Dimension: mcdb.Overworld, Range: r,
			Options: w.conf.WorldTypeOptions, FlatLayers: flatLayers, Log: w.conf.Log,
		})
		if err != nil {
			return fmt.Errorf("world type %s: %w", typeName, err)
		}
		conf.Generator = g
	}
	if isNew {
		w.findSpawn(conf.Generator)
	}
	w.findSurface(conf.Generator, r)
	if w.Farm != nil {
		if v, ok := conf.Generator.(*generator.Vanilla); ok {
			w.Farm.SetTrees(v)
		} else {
			w.Farm.SetTrees(generator.NewBackgroundTrees(w.conf.Registry, seed, w.conf.Log))
		}
	}
	conf.Weather = w.startWeather(conf.Generator)
	conf.Spawner = mobSpawner{w}
	d, err := world.New(conf)
	if err != nil {
		return err
	}
	w.Overworld = d
	conf.Weather = nil
	return w.openOtherDimensions(conf, typeName, seed)
}

// findSpawn puts a new world's spawn on the column its generator picks, kept in
// level.dat; the height stays "find the surface", as BDS leaves it.
func (w *World) findSpawn(gen world.Generator) {
	f, ok := gen.(world.SpawnFinder)
	if !ok {
		return
	}
	x, z := f.FindSpawn()
	ldat := w.db.LevelDat()
	ldat.SpawnX, ldat.SpawnZ = x, z
	w.Level.Spawn[0], w.Level.Spawn[2] = x, z
}

// findSurface sets the level's surface, where players stand while the spawn has no
// height: the top of a flat world's layers, or the generator's height at the spawn.
func (w *World) findSurface(gen world.Generator, r [2]int) {
	switch g := gen.(type) {
	case world.Flat:
		top := int32(g.Bottom)
		for _, l := range g.Layers {
			top += int32(l.Count) //nolint:gosec // layer counts are small
		}
		w.Level.Surface = top
	case world.Spawner:
		// The spawn is out of range until BDS's spawn search places it, which is not
		// ported: players start on the ground at the spawn column instead.
		if sp := w.Level.Spawn; sp[1] < int32(r[0]) || sp[1] > int32(r[1]) {
			w.Level.Surface = g.SpawnHeight(sp[0], sp[2])
		}
	}
}

// startWeather makes the overworld's chunk weather from the generator's climate and gives
// it to the systems that read it.
func (w *World) startWeather(gen world.Generator) *weather.Ticker {
	climate, _ := gen.(weather.Climate)
	w.ChunkWeather = weather.NewTicker(weather.Config{
		Registry: w.conf.Registry, Weather: w.Weather, Climate: climate, Strike: w.strike, Mobs: w.mobsIn,
		Precipitation: w.precipitation,
	})
	if w.Fire != nil {
		w.Fire.SetWeather(w.ChunkWeather)
	}
	if w.Farm != nil {
		w.Farm.SetWeather(w.Weather, w.ChunkWeather)
	}
	if w.Circuits != nil {
		w.Circuits.SetWeather(w.Weather)
	}
	return w.ChunkWeather
}

// dimensionOf is BDS's number of an open dimension. Runs: anywhere once the world is
// open.
func (w *World) dimensionOf(d *world.Dimension) mcdb.Dimension {
	switch {
	case d != nil && d == w.Nether:
		return mcdb.Nether
	case d != nil && d == w.End:
		return mcdb.End
	}
	return mcdb.Overworld
}

// openPortals loads the portal records from the world's portals key.
func (w *World) openPortals() error {
	blocks, err := portal.NewBlocks(w.conf.Registry.Blocks)
	if err != nil {
		return err
	}
	value, err := w.Store.LoadLevel(dbkey.Portals)
	if err != nil && !errors.Is(err, mcdb.ErrNotFound) {
		return fmt.Errorf("helix: load portals: %w", err)
	}
	store := w.Store
	records, err := portal.LoadRecords(value, func(v []byte) {
		if err := store.StoreLevel(dbkey.Portals, v); err != nil {
			w.conf.Log.Error("save portal records", "err", err)
		}
	})
	if err != nil {
		w.conf.Log.Warn("portal records unreadable; starting without them", "err", err)
	}
	w.Portals = &portal.Portals{Blocks: blocks, Records: records}
	return nil
}

// openOtherDimensions opens the Nether and the End beside the overworld, with the
// overworld's settings. They get vanilla terrain whatever the overworld's type, as a
// BDS flat world still has a normal Nether and End; a void world's are void too.
func (w *World) openOtherDimensions(conf world.Config, typeName string, seed int64) error {
	for _, dim := range []mcdb.Dimension{mcdb.Nether, mcdb.End} {
		r, _ := dim.Range()
		var gen world.Generator = world.Empty{}
		if typeName != generator.NameVoid {
			g, err := generator.Default()[generator.NameVanilla].New(generator.Context{
				Registry: w.conf.Registry, Seed: seed, Dimension: dim, Range: r, Log: w.conf.Log,
			})
			if err != nil {
				return err
			}
			gen = g
		}
		conf.Dim, conf.Generator = dim, gen
		conf.Log = w.conf.Log.With("part", "world", "dimension", dim.String())
		d, err := world.New(conf)
		if err != nil {
			return err
		}
		if dim == mcdb.Nether {
			w.Nether = d
		} else {
			w.End = d
			w.Fight = endfight.New(endfight.Config{
				Log: w.conf.Log, Registry: w.conf.Registry, Store: w.Store, Seed: w.Level.Seed, MobEvents: w.MobEvents,
				Dimension: d, Generator: gen, Host: w.conf.Host,
			})
		}
	}
	return nil
}
