package helix

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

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
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/endfight"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/game/tickingarea"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/server/config"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/generator"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/mcdb/leveldat"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/world/nbtkey"
)

// StorageConfig replaces where the world and its players are kept. Every
// field is optional: by default both live in the world folder, in Helix's
// own format (world/hx), which converts to and from BDS's without loss.
type StorageConfig struct {
	// World replaces the default world store (chunks and level keys)
	// completely. level.dat is still kept in the world folder.
	World mcdb.WorldStore
	// Players replaces the default player store, for example with one
	// database shared by every server of a network.
	Players mcdb.PlayerStore
}

// openWorld opens the world folder WorldsDir/LevelName and the stores. A BDS
// world there is converted to Helix's format first (worldformat.go). A new
// world gets LevelName as its name.
func (s *Server) openWorld() error {
	dir := filepath.Join(s.conf.WorldsDir, s.conf.LevelName)
	if err := prepareWorld(s.log.With("part", "storage"), dir); err != nil {
		return err
	}
	kind, err := kindOf(dir)
	if err != nil {
		return err
	}
	isNew := kind == worldNone
	db, err := hxdb.Config{Log: s.log.With("part", "storage"), Blocks: s.reg.Blocks, SkipBlockEntities: true, LightItems: player.LoadsCold}.Open(dir)
	if err != nil {
		return fmt.Errorf("helix: open world %q: %w", dir, err)
	}
	ldat := db.LevelDat()
	if isNew {
		s.newLevel(ldat)
	}
	s.weather = weather.New(weather.Levels{Rain: ldat.RainLevel, Thunder: ldat.LightningLevel, RainTime: ldat.RainTime, ThunderTime: ldat.LightningTime},
		ldat.DoWeatherCycle, uint64(ldat.RandomSeed)^uint64(time.Now().UnixNano()), s.broadcastLevelEvent) //nolint:gosec // a seed
	worldType, gt, err := s.worldType(ldat.Generator, isNew)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("helix: open world %q: %w", dir, err)
	}
	ldat.Generator = gt.Level
	s.useStores(db)
	// BDS never saves a count of 0: it starts at -1 and goes down. A Helix world made before
	// Helix kept the count has 0, and its players saved small IDs, which -1 stays clear of.
	if ldat.WorldStartCount == 0 {
		ldat.WorldStartCount = -1
	}
	s.level = levelOf(ldat)
	// As BDS: this run's entity IDs take the count read, and the next run takes one less.
	ldat.WorldStartCount--
	s.level.NoMobSpawning = !s.conf.MobSpawning
	s.openAchievements(ldat, dir, isNew)
	s.level.NoCheats = !s.conf.AllowCheats || s.level.Achievements
	s.ticker = world.NewScheduler(s.conf.TickCores)
	s.ticker.SetPanicHandler(s.panicked)
	s.ticker.SetCurrentTick(ldat.CurrentTick)
	s.clock = daytime.NewClock(s.ticker.CurrentTick, int32(min(ldat.Time, math.MaxInt32)), ldat.DoDayLightCycle) //nolint:gosec // capped
	if err := s.openOverworld(worldType, gt, ldat.RandomSeed, ldat.FlatWorldLayers, ldat.RandomTickSpeed, ldat.DoFireTick, isNew); err != nil {
		s.ticker.Close()
		_ = db.Close()
		return fmt.Errorf("helix: open world %q: %w", dir, err)
	}
	if s.circuits != nil {
		s.circuits.SetClock(s.clock)
	}
	if s.farm != nil {
		s.farm.SetClock(s.clock)
	}
	s.log.Info("World opened", "dir", dir, "name", s.level.Name, "new", isNew, "type", worldType, "seed", ldat.RandomSeed, "spawn", [2]int32{ldat.SpawnX, ldat.SpawnZ})
	return nil
}

// newLevel fills in a new world's level.dat: its name, the configured seed and the
// first weather times.
func (s *Server) newLevel(ldat *leveldat.Data) {
	ldat.LevelName = s.conf.LevelName
	// What BDS reads for a world it has never started.
	ldat.WorldStartCount = -1
	ldat.RandomSeed = config.RandomSeed()
	if s.conf.Seed != nil {
		ldat.RandomSeed = *s.conf.Seed
	}
	ldat.RainTime, ldat.LightningTime = weather.NewTimes(uint64(ldat.RandomSeed)) //nolint:gosec // a seed
}

// useStores keeps the open database and the world and player stores on it, unless the
// configuration replaces them.
func (s *Server) useStores(db *hxdb.DB) {
	s.db, s.worldStore, s.playerStore = db, mcdb.WorldStore(db), mcdb.PlayerStore(db)
	if st := s.conf.Storage.World; st != nil {
		s.worldStore = st
	}
	if st := s.conf.Storage.Players; st != nil {
		s.playerStore = st
	}
	s.playerSaves = world.NewPlayerSaves(s.playerStore, s.log.With("part", "world"))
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

// worldType picks the world type: the configured one, else the one level.dat
// names, else vanilla for a new world. Its level.dat number is filled in.
func (s *Server) worldType(level int32, isNew bool) (string, generator.Type, error) {
	types := s.conf.Generators
	if types == nil {
		types = generator.Default()
	}
	name := s.conf.WorldType
	switch {
	case name != "":
	case isNew:
		name = generator.NameVanilla
	default:
		name = generator.ForLevel(level)
	}
	t, ok := types[name]
	if !ok || t.New == nil {
		return "", generator.Type{}, fmt.Errorf("unknown world type %q (have %s)", name, strings.Join(types.Names(), ", "))
	}
	if t.Level == 0 {
		t.Level = generator.LevelInfinite
	}
	if !isNew && s.conf.WorldType != "" && t.Level != level {
		s.log.Warn("the world was made as another type: chunks it has not saved yet are made as the configured type", "type", name, "level.dat", generator.ForLevel(level))
	}
	return name, t, nil
}

// openOverworld starts the overworld with the world type's generator.
func (s *Server) openOverworld(typeName string, gt generator.Type, seed int64, flatLayers string, randomTickSpeed int32, doFireTick, isNew bool) error {
	conf := world.DefaultConfig()
	conf.Log, conf.Dim, conf.Store, conf.PlayerSaves = s.log.With("part", "world"), mcdb.Overworld, s.worldStore, s.playerSaves
	conf.Blocks, conf.Biomes, conf.SimulationDistance = s.reg.Blocks, s.reg.Biomes, s.conf.TickDistance
	conf.EntityViewRadius2 = s.conf.EntityViewRadius2
	conf.Scheduler, conf.RandomTickSpeed = s.ticker, randomTickSpeed
	if shield, ok := s.reg.Items.ByName(itemname.Shield); ok {
		conf.ShieldID = int32(shield.ID)
	}
	if err := s.openPortals(); err != nil {
		return err
	}
	s.openScoreboard()
	s.openMobEvents()
	s.openTickingAreas()
	conf.Ticker = s.conf.BlockTicker
	if conf.Ticker == nil {
		circuits, err := s.vanillaTicker(doFireTick)
		if err != nil {
			return err
		}
		conf.Ticker = circuits
		conf.Settler = s.liquids
		conf.BlockRemoved = s.portals.FrameRemoved
	}
	r, _ := mcdb.Overworld.Range()
	conf.Generator = s.conf.Generator
	if conf.Generator == nil {
		g, err := gt.New(generator.Context{
			Registry: s.reg, Seed: seed, Dimension: mcdb.Overworld, Range: r,
			Options: s.conf.WorldTypeOptions, FlatLayers: flatLayers, Log: s.log,
		})
		if err != nil {
			return fmt.Errorf("world type %s: %w", typeName, err)
		}
		conf.Generator = g
	}
	if isNew {
		s.findSpawn(conf.Generator)
	}
	s.findSurface(conf.Generator, r)
	if s.farm != nil {
		if v, ok := conf.Generator.(*generator.Vanilla); ok {
			s.farm.SetTrees(v)
		} else {
			s.farm.SetTrees(generator.NewBackgroundTrees(s.reg, seed, s.log))
		}
	}
	conf.Weather = s.startWeather(conf.Generator)
	conf.Spawner = mobSpawner{s}
	d, err := world.New(conf)
	if err != nil {
		return err
	}
	s.overworld = d
	conf.Weather = nil
	return s.openOtherDimensions(conf, typeName, seed)
}

// vanillaTicker builds vanilla's chain of block tickers, each wrapping the next: redstone,
// falling blocks, attached blocks, doors and buttons, connections, portals, bubble columns,
// fire, farming and liquids. It keeps the systems the rest of the server reaches (farm, fire, falling,
// circuits) and returns the outermost.
func (s *Server) vanillaTicker(doFireTick bool) (*circuit.Ticker, error) {
	table, err := connect.New(s.reg.Blocks)
	if err != nil {
		return nil, err
	}
	attached, err := attach.New(s.reg.Blocks)
	if err != nil {
		return nil, err
	}
	falls, err := fall.New(s.reg.Blocks, attached.Supports)
	if err != nil {
		return nil, err
	}
	falls.SetSnowSupport(attached.HoldsFull)
	liquids := liquid.New(s.reg.Blocks)
	liquids.SetDrops(s.popBlock)
	s.liquids = liquids
	s.farm = farm.NewTicker(s.reg, s.fallBlock, liquids)
	s.farm.SetSupport(attached.Supports)
	rules := fire.Rules{DoFireTick: doFireTick, TNTExplodes: s.level.Rules.TNTExplodes, Difficulty: s.level.Difficulty}
	s.fire = fire.NewTicker(s.reg, attached, rules, s.primeTNT, s.farm)
	s.fire.SetCampfireWet(s.campfireWet)
	s.fire.SetBurn(s.blockBurned)
	s.falling = falls

	coppers := copper.NewTicker(copper.NewTable(s.reg.Blocks), s.ageCopper, s.fire)
	eggs := egg.NewTurtleTicker(s.reg.Blocks, serverEggs{s}, coppers)
	snifferEggs := egg.NewSnifferTicker(s.reg.Blocks, serverEggs{s}, eggs)
	driedGhasts := egg.NewDriedGhastTicker(s.reg.Blocks, serverEggs{s}, snifferEggs)
	frosted := liquid.NewFrostedIceTicker(s.reg.Blocks, serverIce{s}, driedGhasts)
	dripping := drip.NewTicker(s.reg.Blocks, serverCauldrons{s}, serverDripstone{s: s, attached: attached}, frosted)
	bubbles := bubble.NewTicker(s.reg.Blocks, dripping)
	portals := portal.NewTicker(s.portals, s.dimensionOf, bubbles)
	portals.SetSpawn(serverEggs{s}.TickPortal)
	connections := connect.NewTicker(table, portals)
	uses := blockuse.NewTicker(s.reg.Blocks, connections)
	uses.SetBreak(s.fallBlock)
	uses.SetDoorHold(attached.HoldsDoor)
	attachments := attach.NewTicker(attached, s.fallBlock, uses)
	falling := fall.NewTicker(falls, s.startFalling, s.destroySnow, attachments)
	falling.SetBreak(s.fallBlock)
	// Neighbour changes skip the links that would only hand them on (Helix's own plumbing).
	circuits, err := circuit.NewTicker(s.reg, attached, s.fallBlock, world.NewChainDispatch(falling, s.reg.Blocks.Count()))
	if err != nil {
		return nil, err
	}
	circuits.SetSettings(s.redstone)
	circuits.SetPowerDripleaf(s.farm.DripleafPowered)
	s.farm.SetPower(circuits.Powered)
	s.circuits = circuits
	return circuits, nil
}

// findSpawn puts a new world's spawn on the column its generator picks, kept in
// level.dat; the height stays "find the surface", as BDS leaves it.
func (s *Server) findSpawn(gen world.Generator) {
	f, ok := gen.(world.SpawnFinder)
	if !ok {
		return
	}
	x, z := f.FindSpawn()
	ldat := s.db.LevelDat()
	ldat.SpawnX, ldat.SpawnZ = x, z
	s.level.Spawn[0], s.level.Spawn[2] = x, z
}

// findSurface sets the level's surface, where players stand while the spawn has no
// height: the top of a flat world's layers, or the generator's height at the spawn.
func (s *Server) findSurface(gen world.Generator, r [2]int) {
	switch g := gen.(type) {
	case world.Flat:
		top := int32(g.Bottom)
		for _, l := range g.Layers {
			top += int32(l.Count) //nolint:gosec // layer counts are small
		}
		s.level.Surface = top
	case world.Spawner:
		// The spawn is out of range until BDS's spawn search places it, which is not
		// ported: players start on the ground at the spawn column instead.
		if sp := s.level.Spawn; sp[1] < int32(r[0]) || sp[1] > int32(r[1]) {
			s.level.Surface = g.SpawnHeight(sp[0], sp[2])
		}
	}
}

// startWeather makes the overworld's chunk weather from the generator's climate and gives
// it to the systems that read it.
func (s *Server) startWeather(gen world.Generator) *weather.Ticker {
	climate, _ := gen.(weather.Climate)
	s.chunkWeather = weather.NewTicker(weather.Config{
		Registry: s.reg, Weather: s.weather, Climate: climate, Strike: s.strike, Mobs: s.mobsIn,
		Precipitation: s.precipitation,
	})
	if s.fire != nil {
		s.fire.SetWeather(s.chunkWeather)
	}
	if s.farm != nil {
		s.farm.SetWeather(s.weather, s.chunkWeather)
	}
	if s.circuits != nil {
		s.circuits.SetWeather(s.weather)
	}
	return s.chunkWeather
}

// dimensionOf is BDS's number of an open dimension. Runs: anywhere once the world is
// open.
func (s *Server) dimensionOf(d *world.Dimension) mcdb.Dimension {
	switch {
	case d != nil && d == s.nether:
		return mcdb.Nether
	case d != nil && d == s.end:
		return mcdb.End
	}
	return mcdb.Overworld
}

// openPortals loads the portal records from the world's portals key.
func (s *Server) openPortals() error {
	blocks, err := portal.NewBlocks(s.reg.Blocks)
	if err != nil {
		return err
	}
	value, err := s.worldStore.LoadLevel(dbkey.Portals)
	if err != nil && !errors.Is(err, mcdb.ErrNotFound) {
		return fmt.Errorf("helix: load portals: %w", err)
	}
	store := s.worldStore
	records, err := portal.LoadRecords(value, func(v []byte) {
		if err := store.StoreLevel(dbkey.Portals, v); err != nil {
			s.log.Error("save portal records", "err", err)
		}
	})
	if err != nil {
		s.log.Warn("portal records unreadable; starting without them", "err", err)
	}
	s.portals = &portal.Portals{Blocks: blocks, Records: records}
	return nil
}

// openScoreboard loads the world's scoreboard from its scoreboard key, as BDS keeps it. An
// unreadable one is logged and the world starts with an empty one, which is saved over it
// only once something changes.
func (s *Server) openScoreboard() {
	value, err := s.worldStore.LoadLevel(dbkey.Scoreboard)
	if err != nil && !errors.Is(err, mcdb.ErrNotFound) {
		s.log.Warn("scoreboard unreadable; starting without it", "err", err)
	}
	b, err := scoreboard.Load(value)
	if err != nil {
		s.log.Warn("scoreboard unreadable; starting without it", "err", err)
	}
	s.board = b
}

// saveScoreboard writes the scoreboard to its key if it changed since it was last saved.
func (s *Server) saveScoreboard() error {
	if s.board == nil || s.worldStore == nil || !s.board.Dirty() {
		return nil
	}
	value, err := s.board.Save()
	if err != nil {
		return fmt.Errorf("helix: %w", err)
	}
	if err := s.worldStore.StoreLevel(dbkey.Scoreboard, value); err != nil {
		s.board.Unsaved()
		return fmt.Errorf("helix: save scoreboard: %w", err)
	}
	return nil
}

// openMobEvents loads the mob event switches from their key.
func (s *Server) openMobEvents() {
	value, err := s.worldStore.LoadLevel(dbkey.MobEvents)
	if err != nil && !errors.Is(err, mcdb.ErrNotFound) {
		s.log.Warn("mob events unreadable; all of them are on", "err", err)
	}
	if s.mobEvents, err = gamerule.LoadMobEvents(value); err != nil {
		s.log.Warn("mob events unreadable; all of them are on", "err", err)
	}
}

// saveMobEvents writes the mob event switches to their key if one changed since it was last
// saved.
func (s *Server) saveMobEvents() error {
	if s.mobEvents == nil || s.worldStore == nil || !s.mobEvents.Dirty() {
		return nil
	}
	value, err := s.mobEvents.Save()
	if err != nil {
		return fmt.Errorf("helix: %w", err)
	}
	if err := s.worldStore.StoreLevel(dbkey.MobEvents, value); err != nil {
		s.mobEvents.Unsaved()
		return fmt.Errorf("helix: save mob events: %w", err)
	}
	return nil
}

// openTickingAreas loads the world's ticking areas, one level key each. An unreadable one is
// logged and left out.
func (s *Server) openTickingAreas() {
	var err error
	if s.tickingAreas, err = tickingarea.Load(s.worldStore.ForEachLevel); err != nil {
		s.log.Warn("ticking areas unreadable; starting without them", "err", err)
	}
}

// saveTickingAreas writes the ticking areas added and deletes the ones removed since the last
// save.
func (s *Server) saveTickingAreas() error {
	if s.tickingAreas == nil || s.worldStore == nil || !s.tickingAreas.Dirty() {
		return nil
	}
	return s.tickingAreas.Save(s.worldStore.StoreLevel, s.worldStore.DeleteLevel)
}

// openOtherDimensions opens the Nether and the End beside the overworld, with the
// overworld's settings. They get vanilla terrain whatever the overworld's type, as a
// BDS flat world still has a normal Nether and End; a void world's are void too.
func (s *Server) openOtherDimensions(conf world.Config, typeName string, seed int64) error {
	for _, dim := range []mcdb.Dimension{mcdb.Nether, mcdb.End} {
		r, _ := dim.Range()
		var gen world.Generator = world.Empty{}
		if typeName != generator.NameVoid {
			g, err := generator.Default()[generator.NameVanilla].New(generator.Context{
				Registry: s.reg, Seed: seed, Dimension: dim, Range: r, Log: s.log,
			})
			if err != nil {
				return err
			}
			gen = g
		}
		conf.Dim, conf.Generator = dim, gen
		conf.Log = s.log.With("part", "world", "dimension", dim.String())
		d, err := world.New(conf)
		if err != nil {
			return err
		}
		if dim == mcdb.Nether {
			s.nether = d
		} else {
			s.end = d
			s.fight = endfight.New(endfight.Config{
				Log: s.log, Registry: s.reg, Store: s.worldStore, Seed: s.level.Seed, MobEvents: s.mobEvents,
				Dimension: d, Generator: gen, Host: s.Host,
			})
		}
	}
	return nil
}

// closeWorld saves and closes the stores. Replaced stores are closed too:
// the server owns every store it was given.
func (s *Server) closeWorld() error {
	var errs []error
	var dims []*world.Dimension
	for _, d := range []*world.Dimension{s.overworld, s.nether, s.end} {
		if d != nil {
			dims = append(dims, d)
		}
	}
	errs = append(errs, world.CloseAll(dims...))
	if s.playerSaves != nil {
		errs = append(errs, s.playerSaves.Close())
	}
	if s.ticker != nil {
		// level.dat keeps the world's tick, which saved tick times count in.
		if s.db != nil {
			s.db.LevelDat().CurrentTick = s.ticker.CurrentTick()
			s.saveSettings()
			errs = append(errs, s.saveClock())
		}
		s.ticker.Close()
	}
	errs = append(errs, s.saveScoreboard(), s.saveMobEvents(), s.saveTickingAreas())
	if st := s.conf.Storage.World; st != nil {
		errs = append(errs, st.Close())
	}
	if st, ok := s.conf.Storage.Players.(interface{ Close() error }); ok {
		errs = append(errs, st.Close())
	}
	if s.db != nil {
		errs = append(errs, s.db.Close())
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("helix: close world: %w", err)
	}
	return nil
}

// Scoreboard is the world's scoreboard: objectives, scores and display slots, as /scoreboard
// changes them. Plugins may read and change it from any goroutine; changes reach the players
// at once and are saved with the world. Nil until the world opens.
func (s *Server) Scoreboard() *scoreboard.Board { return s.board }

// WorldStore is the store of the world's chunks and level keys. It is set
// while Run runs.
func (s *Server) WorldStore() mcdb.WorldStore { return s.worldStore }

// PlayerStore is the store of the players' saved data, with what the disk did not take yet. It
// is set while Run runs.
func (s *Server) PlayerStore() mcdb.PlayerStore { return s.playerSaves }

// primeTNT lights the TNT block fire reached, once players can be served.
func (s *Server) primeTNT(r *world.Region, pos cube.Pos) {
	if host := s.players.Load(); host != nil {
		host.PrimeBlock(r, pos, nil)
	}
}

// blockBurned lets the bees out of a hive fire is burning.
func (s *Server) blockBurned(r *world.Region, pos cube.Pos, block uint32) {
	if host := s.players.Load(); host != nil {
		host.BlockBurning(r, pos, block)
	}
}

// campfireWet throws out the food of a campfire that water reached.
func (s *Server) campfireWet(r *world.Region, pos cube.Pos) {
	if host := s.players.Load(); host != nil {
		host.DropCampfireItems(r, pos)
	}
}

// Fire is the vanilla fire ticker: fire, soul fire and lava lighting fire. Nil when the
// server was given its own BlockTicker.
func (s *Server) Fire() *fire.Ticker { return s.fire }

// Farm is the vanilla farming ticker: farmland, crops, stems, bone meal and tilling. Nil when
// the server was given its own BlockTicker.
func (s *Server) Farm() *farm.Ticker { return s.farm }

// fallBlock breaks a block that lost what held it, once players can be served.
func (s *Server) fallBlock(r *world.Region, pos cube.Pos, block uint32) {
	if host := s.players.Load(); host != nil {
		host.FallBlock(r, pos, block)
	}
}

// serverCauldrons hands dripstone's drips to the players' host once it exists.
type serverCauldrons struct{ s *Server }

func (c serverCauldrons) DripAccepts(r *world.Region, pos cube.Pos, lava bool) bool {
	if host := c.s.players.Load(); host != nil {
		return host.DripAccepts(r, pos, lava)
	}
	return false
}

func (c serverCauldrons) Drip(r *world.Region, pos cube.Pos, lava bool) {
	if host := c.s.players.Load(); host != nil {
		host.Drip(r, pos, lava)
	}
}

// serverDripstone hands pointed dripstone losing its hold to the players' host once it exists.
type serverDripstone struct {
	s        *Server
	attached *attach.Table
}

func (d serverDripstone) Supports(block uint32, face cube.Face) bool {
	return d.attached.Supports(block, face)
}

func (d serverDripstone) FallStalactite(r *world.Region, pos cube.Pos, block uint32, hurtPerBlock float32) bool {
	if host := d.s.players.Load(); host != nil {
		return host.FallStalactite(r, pos, block, hurtPerBlock)
	}
	return false
}

func (d serverDripstone) Break(r *world.Region, pos cube.Pos, block uint32) {
	d.s.fallBlock(r, pos, block)
}

// serverEggs hands turtle and sniffer eggs to the players' host once it exists.
type serverEggs struct{ s *Server }

func (e serverEggs) TickEgg(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.s.players.Load(); host != nil {
		host.TickEgg(r, pos, block)
	}
}

// TickDriedGhast implements egg.DriedGhastBlocks.
func (e serverEggs) TickDriedGhast(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.s.players.Load(); host != nil {
		host.TickDriedGhast(r, pos, block)
	}
}

func (e serverEggs) TickSnifferEgg(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.s.players.Load(); host != nil {
		host.TickSnifferEgg(r, pos, block)
	}
}

// serverIce is frosted ice's engine side: the player package's crack step and sky.
type serverIce struct{ s *Server }

func (e serverIce) CrackFrostedIce(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.s.players.Load(); host != nil {
		host.CrackFrostedIce(r, pos, block)
	}
}

func (e serverIce) SkyDarken(r *world.Region) int32 {
	if host := e.s.players.Load(); host != nil {
		return host.SkyDarken(r)
	}
	return 0
}

// precipitation is rain or snow reaching the block at pos: cauldrons fill.
func (s *Server) precipitation(r *world.Region, pos cube.Pos, downfall, temperature float32) {
	if host := s.players.Load(); host != nil {
		host.CauldronPrecipitation(r, pos, downfall, temperature)
	}
}

// startFalling turns a block into a falling block.
func (s *Server) startFalling(r *world.Region, pos cube.Pos, block uint32) bool {
	if host := s.players.Load(); host != nil {
		return host.StartFalling(r, pos, block)
	}
	return false
}

// ageCopper turns a copper block into its next oxidation stage.
func (s *Server) ageCopper(r *world.Region, pos cube.Pos, block uint32, to copper.Info) bool {
	if host := s.players.Load(); host != nil {
		return host.SetCopper(r, pos, block, to)
	}
	return false
}

// destroySnow removes a snow layer with nothing to lie on.
func (s *Server) destroySnow(r *world.Region, pos cube.Pos, block uint32) {
	if host := s.players.Load(); host != nil {
		host.DestroySnow(r, pos, block)
	}
}

// popBlock throws out the drops of a block a liquid replaced.
func (s *Server) popBlock(r *world.Region, pos cube.Pos, block uint32) {
	if host := s.players.Load(); host != nil {
		host.PopBlock(r, pos, block)
	}
}

// saveLevel writes level.dat with the world tick and the time as they are now.
func (s *Server) saveLevel() error {
	s.levelMu.Lock()
	defer s.levelMu.Unlock()
	if err := errors.Join(s.saveScoreboard(), s.saveMobEvents(), s.saveTickingAreas()); err != nil {
		return err
	}
	if s.db == nil {
		return nil
	}
	s.db.LevelDat().CurrentTick = s.ticker.CurrentTick()
	s.saveSettings()
	if s.weather != nil {
		l, ldat := s.weather.Saved(), s.db.LevelDat()
		ldat.RainLevel, ldat.LightningLevel, ldat.RainTime, ldat.LightningTime = l.Rain, l.Thunder, l.RainTime, l.ThunderTime
	}
	if err := s.saveClock(); err != nil {
		return err
	}
	if err := s.db.SaveLevelDat(); err != nil {
		return fmt.Errorf("helix: %w", err)
	}
	return nil
}

// saveSettings puts what commands change of the level into level.dat: the difficulty, the
// game rules, the world's spawn, whether cheats are on and that the achievements are lost.
func (s *Server) saveSettings() {
	h := s.players.Load()
	if h == nil {
		return
	}
	d := s.db.LevelDat()
	d.Difficulty = h.Difficulty()
	h.GameRules().Save(d)
	d.CheatsEnabled, d.CommandsEnabled = h.Cheats(), h.Cheats()
	if h.AchievementsLost() {
		d.HasBeenLoadedInCreative = true
	}
	at := h.WorldSpawn()
	d.SpawnX, d.SpawnY, d.SpawnZ = int32(at[0]), int32(at[1]), int32(at[2]) //nolint:gosec // block coordinates fit int32
}

// applyGameRules hands changed game rules to the systems outside the players' host.
func (s *Server) applyGameRules(r gamerule.Rules) {
	s.clock.SetCycle(r.DoDayLightCycle)
	if s.weather != nil {
		s.weather.SetCycle(r.DoWeatherCycle)
	}
	if s.fire != nil {
		s.fire.EditRules(func(f *fire.Rules) { f.DoFireTick, f.TNTExplodes = r.DoFireTick, r.TNTExplodes })
	}
	s.SetRandomTickSpeed(r.RandomTickSpeed)
}

// saveClock keeps the time as BDS does: the Time in level.dat, which is what it reads back, and
// the WorldClocks key.
func (s *Server) saveClock() error {
	if s.clock == nil {
		return nil
	}
	time := s.clock.Time()
	s.db.LevelDat().Time = int64(time)
	value, err := nbt.MarshalEncoding(map[string]any{"clocks": []any{map[string]any{
		"IsPaused": uint8(0), nbtkey.Name: daytime.OverworldClockName, "Time": time,
	}}}, nbt.LittleEndian)
	if err != nil {
		return fmt.Errorf("helix: encode world clocks: %w", err)
	}
	return s.db.StoreLevel(dbkey.WorldClocks, value)
}

// Weather returns the world's weather. Valid once the world is open. Safe from any goroutine.
func (s *Server) Weather() *weather.Weather { return s.weather }

// ChunkWeather returns the overworld's lightning, ice and snow, nil before the overworld opens.
// Safe from any goroutine once the server runs.
func (s *Server) ChunkWeather() *weather.Ticker { return s.chunkWeather }

// broadcastLevelEvent sends a level event to everyone online, once players can join.
func (s *Server) broadcastLevelEvent(event, data int32) {
	if h := s.players.Load(); h != nil {
		h.BroadcastLevelEvent(event, data)
	}
}

// strike makes a thunderstorm's lightning, once players can join.
func (s *Server) strike(r *world.Region, pos mgl32.Vec3) {
	if h := s.players.Load(); h != nil {
		h.StrikeFor(r, pos, player.LightningWeather)
	}
}

// mobSpawner runs the players' natural mob spawner on every ticking chunk of every
// dimension, once the players' Host exists.
type mobSpawner struct{ s *Server }

// SpawnTick is world.ChunkSpawner's. Runs: owner of the region.
func (m mobSpawner) SpawnTick(r *world.Region, pos mcdb.ChunkPos) {
	if h := m.s.players.Load(); h != nil {
		h.SpawnTick(r, pos)
	}
}

// PopulationSpawn is world.ChunkSpawner's. Runs: owner of the region.
func (m mobSpawner) PopulationSpawn(r *world.Region, pos mcdb.ChunkPos) {
	if h := m.s.players.Load(); h != nil {
		h.PopulationSpawn(r, pos)
	}
}

// mobsIn finds what lightning may strike in a chunk.
func (s *Server) mobsIn(r *world.Region, pos mcdb.ChunkPos, dst []mgl32.Vec3) []mgl32.Vec3 {
	if h := s.players.Load(); h != nil {
		return h.MobsIn(r, pos, dst)
	}
	return dst
}

// TickPortal is a nether portal block's random tick: the chance of a zombified piglin.
func (e serverEggs) TickPortal(r *world.Region, pos cube.Pos, block uint32) {
	if host := e.s.players.Load(); host != nil {
		host.TickPortal(r, pos, block)
	}
}
