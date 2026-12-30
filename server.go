// Package helix is the Helix server: a Minecraft: Bedrock Edition server
// engine. A Server accepts players over NetherNet and RakNet, logs them in
// the way the Bedrock Dedicated Server does and hands them to the game.
//
// API: stable
package helix

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"net/netip"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/command/vanilla"
	"github.com/helix-bedrock/helix/game/endfight"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/banlist"
	"github.com/helix-bedrock/helix/server/config"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/plugin/manager"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/level"
	"github.com/helix-bedrock/helix/world/open"
	"github.com/helix-bedrock/protocol/auth"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/convert"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Server is a Helix server. Its methods are safe for use by many goroutines
// at once.
type Server struct {
	conf Config
	log  *slog.Logger
	auth *auth.Service
	// operators is the operator list (Config.OperatorsFile).
	operators *ops.List
	// allowlist is who may join while it is on (Config.AllowlistFile).
	allowlist *allowlist.List
	// bans are the ban lists and the VPN list.
	bans *banlist.Lists
	// vpnDownload fetches the owner's lists of VPN ranges on the web; it fetches nothing without.
	vpnDownload *banlist.Download
	// shared is what the worlds share: who is online in any of them, and the settings that change while they run.
	shared   *player.Server
	listener *network.Listener
	serverID int64
	reg      *registry.Registry
	// redstone is every number redstone runs by, now.
	redstone *circuit.Settings
	// world is the world: made by New, opened and closed by Run.
	world *open.World
	// workers tick the regions of every world.
	workers *world.Workers

	// setup is the frozen-at-Run player setup; players runs them once the
	// world is open.
	setup   *player.Setup
	plugins *Plugins
	players atomic.Pointer[player.Host]
	// crash is set by the first recovered panic: Run stops and returns it.
	crash atomic.Pointer[crashError]
	// cancel ends Run, once it runs; Stop calls it.
	cancel    atomic.Pointer[context.CancelFunc]
	crashOnce sync.Once
}

// New returns a Server. It listens on nothing until [Server.Run].
func New(conf Config) (*Server, error) {
	if conf.Log == nil {
		conf.Log = slog.Default()
	}
	if conf.MaxPlayers < 1 {
		return nil, errors.New("helix: MaxPlayers must be at least 1")
	}
	conf.ViewDistance = distance(conf.Log, config.KeyViewDistance, conf.ViewDistance, config.MinViewDistance, math.MaxInt32)
	conf.TickDistance = distance(conf.Log, config.KeyTickDistance, conf.TickDistance, config.MinTickDistance, config.MaxTickDistance)
	if conf.TickCores < 0 {
		return nil, errors.New("helix: TickCores must not be negative")
	}
	if !conf.NetherNet.Enabled && !conf.RakNet.Enabled && len(conf.Transports) == 0 {
		return nil, errors.New("helix: no transport enabled")
	}
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, fmt.Errorf("helix: server ID: %w", err)
	}
	if conf.Redstone == (circuit.Config{}) {
		conf.Redstone = circuit.DefaultConfig()
	}
	s := &Server{conf: conf, log: conf.Log, serverID: int64(binary.LittleEndian.Uint64(id[:])), redstone: circuit.NewSettings(conf.Redstone), workers: world.NewWorkers(conf.TickCores)}
	s.operators = ops.New(ops.Config{Path: conf.OperatorsFile, Log: conf.Log.With("part", "operators"), Trusted: conf.OnlineMode})
	s.allowlist = allowlist.New(allowlist.Config{Path: conf.AllowlistFile, Log: conf.Log.With("part", "allowlist"), Trusted: conf.OnlineMode, On: conf.Allowlist})
	s.bans = newBans(conf)
	s.bans.Allowlisted = s.allowlist.Names
	download, err := newVPNDownload(conf, s.bans)
	if err != nil {
		return nil, err
	}
	s.vpnDownload = download
	s.shared = player.NewServer(player.ServerConfig{
		ViewDistance: conf.ViewDistance, MaxPlayers: conf.MaxPlayers, OnMaxPlayers: s.updateStatus, Stop: s.Stop,
		OnPanic: s.panicked, TracePackets: conf.TracePackets, Operators: s.operators, Allowlist: s.allowlist, Bans: s.bans,
		ReloadPacketLimits: s.ReloadPacketLimits, DefaultPermission: conf.DefaultPermission,
	})
	if err := s.buildRegistry(); err != nil {
		return nil, err
	}
	s.world = open.New(open.Config{
		Log: s.log, Registry: s.reg, Host: s.Host, OnPanic: s.panicked, Redstone: s.redstone,
		WorldsDir: conf.WorldsDir, LevelName: conf.LevelName, Storage: conf.Storage,
		WorldType: conf.WorldType, WorldTypeOptions: conf.WorldTypeOptions, Generators: conf.Generators,
		Seed: conf.Seed, Generator: conf.Generator, BlockTicker: conf.BlockTicker,
		TickDistance: conf.TickDistance, EntityViewRadius2: conf.EntityViewRadius2,
		MobSpawning: conf.MobSpawning, Achievements: conf.Achievements, AllowCheats: conf.AllowCheats,
		Workers: s.workers, SaveAllTimeout: conf.SaveAllTimeout, SprintTimeout: conf.SprintTimeout,
		OverrunLogInterval: conf.OverrunLogInterval, SubChunkRate: conf.SubChunkRate,
		OverwriteOperatorBlocks: conf.OverwriteOperatorBlocks,
	})

	nc := conf.Network
	nc.Log = conf.Log.With("part", "network")
	if shield, ok := s.reg.Items.ByName(itemname.Shield); ok {
		nc.ShieldID = int32(shield.ID)
	}
	if conf.OnlineMode {
		s.auth = auth.New(conf.Auth)
		nc.Verifier = s.auth
	}
	if nc.Steps == nil {
		nc.Steps = network.DefaultSteps()
	}
	nc.Steps = nc.Steps.WithGuests(serverGuests{s})
	l, err := network.New(nc)
	if err != nil {
		return nil, err
	}
	s.listener = l
	if err := s.ReloadPacketLimits(); err != nil {
		s.log.Error("Cannot read the packet limits; the built-in ones hold", "file", conf.PacketLimitsFile, "err", err)
	}
	return s, nil
}

// distance is a distance setting held between lo and hi, as BDS starts with the nearest value it
// allows. The log says when it changed one.
func distance(log *slog.Logger, key config.Key, chunks, lo, hi int32) int32 {
	held := min(max(chunks, lo), hi)
	if held != chunks {
		log.Warn("Setting out of its limits", "setting", key, "value", chunks, "used", held)
	}
	return held
}

// Operators is the operator list (permissions.json): who joins as an operator. Adding,
// removing and reloading give online players their new level at once. Runs: anywhere.
func (s *Server) Operators() *ops.List { return s.operators }

// Bans are the ban lists (banned-players.json, banned-ips.json) and the owner's VPN list. Runs:
// anywhere.
func (s *Server) Bans() *banlist.Lists { return s.bans }

// Allowlist is the allowlist (allowlist.json): who may join while it is on. Runs: anywhere.
func (s *Server) Allowlist() *allowlist.List { return s.allowlist }

// ReloadPacketLimits reads Config.PacketLimitsFile again; the limits it gives hold at once, for
// players online too. On an error the last good ones stay. Runs: anywhere.
func (s *Server) ReloadPacketLimits() error {
	if s.conf.PacketLimitsFile == "" {
		return nil
	}
	return s.listener.LoadPacketLimits(s.conf.PacketLimitsFile)
}

// RunCommand runs a command line as the server console, the server's owner, and returns
// what the console is told. Before Run has started the players there is nothing to run it
// on, and it returns nil. Runs: anywhere.
func (s *Server) RunCommand(line string) *command.Output {
	h := s.Host()
	if h == nil {
		return nil
	}
	return h.RunConsole(line)
}

// RunCommandAndWait is RunCommand for a goroutine that may wait: a command that works on
// blocks, such as /setblock, is answered once the region that holds them has run it, which
// RunCommand does not wait for. Never call it from a listener or anything else that runs on a
// region, which would wait for itself.
func (s *Server) RunCommandAndWait(line string) *command.Output {
	h := s.Host()
	if h == nil {
		return nil
	}
	return h.RunConsoleAndWait(line)
}

// Redstone returns the numbers redstone runs by now. Change a copy and give it to
// [Server.SetRedstone].
func (s *Server) Redstone() circuit.Config { return *s.redstone.Get() }

// SetRedstone changes the numbers redstone runs by while the server runs. Each part reads
// them the next time it needs one: a wait already counting down finishes first. Numbers
// that would stop something working are brought back in range.
func (s *Server) SetRedstone(c circuit.Config) { s.redstone.Set(c) }

// Run opens the world, starts the server and runs it until ctx is
// cancelled or a transport fails to open. It closes every connection, then
// saves and closes the world, before it returns.
func (s *Server) Run(ctx context.Context) (err error) {
	defer s.runDone(&err)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.cancel.Store(&cancel)
	defer s.workers.Close()
	if err := s.world.Open(); err != nil {
		_ = s.listener.Close()
		return err
	}
	defer func() {
		if cerr := s.world.Close(); cerr != nil {
			err = errors.Join(err, cerr)
		}
	}()
	network.StartAuth(ctx, s.auth, s.log)
	go s.vpnDownload.Run(ctx)
	host, err := s.newHost()
	if err != nil {
		_ = s.listener.Close()
		return err
	}
	defer host.Close(packet.DisconnectReasonShutdown)
	stopPeriodic := s.startPeriodic(host)
	defer stopPeriodic()
	defer s.world.Saves.Close()
	s.plugins.m.Start()
	defer s.plugins.m.Stop()
	if err := s.listener.Open(network.Settings{
		NetherNet: s.conf.NetherNet, RakNet: s.conf.RakNet, Transports: s.conf.Transports, Auth: s.auth, Log: s.log,
	}); err != nil {
		_ = s.listener.Close()
		return err
	}
	s.updateStatus()
	// Every listener is open: players can join. BDS logs the same line here, and tools
	// that run Helix (the manager) wait for it.
	s.log.Info("Server started")

	// Players are told first: closing the listener closes the transports, and with them the
	// sockets the players' connections run over, so a disconnect sent after it never arrives.
	stop := context.AfterFunc(ctx, func() {
		s.shared.Shut(packet.DisconnectReasonShutdown)
		_ = s.listener.Close()
	})
	defer stop()
	s.accept(host)
	return nil
}

// Stop shuts the server down as cancelling Run's context does: every player is told and
// disconnected, then the world is saved and closed, and Run returns. It does not wait for that.
// Before Run it does nothing. Runs: anywhere.
func (s *Server) Stop() {
	if cancel := s.cancel.Load(); cancel != nil {
		s.log.Info("Server stop requested")
		(*cancel)()
	}
}

// runDone is deferred by Run: it recovers a panic and adds the crash, if any, to Run's
// error.
func (s *Server) runDone(err *error) {
	if v := recover(); v != nil {
		s.panicked(v, debug.Stack())
	}
	if c := s.crash.Load(); c != nil {
		*err = errors.Join(*err, c)
	}
}

// itemContents is the world store's item contents records, if it keeps them (hxdb).
func (s *Server) itemContents() player.ItemContents {
	if ic, ok := s.world.Store.(player.ItemContents); ok {
		return ic
	}
	return nil
}

// structureFolder is a folder of .mcstructure files seen as the root of a behaviour pack,
// which holds them under "structures", the layout AddStructureSource reads.
type structureFolder struct{ fs.FS }

// Open opens a path under "structures" in the folder itself; any other path is not there.
func (f structureFolder) Open(name string) (fs.File, error) {
	rest, ok := strings.CutPrefix(name, "structures/")
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return f.FS.Open(rest)
}

// newHost makes the player Host over the open world and hooks it to the server's
// systems.
func (s *Server) newHost() (*player.Host, error) {
	host, err := player.NewHost(player.HostConfig{
		Server:             s.shared,
		Log:                s.log.With("part", "players"),
		Registry:           s.reg,
		Overworld:          s.world.Overworld,
		Nether:             s.world.Nether,
		End:                s.world.End,
		Portals:            s.world.Portals,
		OnEnterEnd:         s.world.Fight.Enter,
		OnDragonDeath:      s.world.Fight.DragonDied,
		DragonXP:           s.world.Fight.DragonXP,
		OnEndCrystalPlaced: s.world.Fight.CrystalPlaced,
		OnEndCrystalHurt:   s.world.Fight.CrystalHurt,
		EndLand:            s.world.Fight.Land(),
		OnGameRules:        s.world.ApplyGameRules,
		Store:              s.world.PlayerSaves,
		WorldStore:         s.world.Store,
		Level:              s.world.Level,
		Saves:              s.world.Saves,
		Redstone:           s.redstone,
		Blocks:             s.world.Blocks,
		Farm:               s.world.Farm,
		Fire:               s.world.Fire,
		Liquids:            s.world.Liquids,
		OnTick:             s.globalTick,
		Items:              s.itemContents(),
		Packs:              s.world.Packs,
		Scoreboard:         s.world.Scoreboard,
		MobEvents:          s.world.MobEvents,
		TickingAreas:       s.world.TickingAreas,
		Schedule:           s.world.Schedule,
		Commands:           s.conf.Commands,
	}, s.setup)
	if err != nil {
		return nil, err
	}
	if dir := s.conf.StructuresDir; dir != "" {
		host.AddStructureSource(structureFolder{os.DirFS(dir)})
	}
	host.SetClock(s.world.Clock)
	host.SetTickScheduler(s.world.Scheduler)
	host.SetWeather(s.world.Weather, s.world.ChunkWeather)
	if s.world.Falling != nil {
		host.SetFalling(s.world.Falling)
	}
	s.players.Store(host)
	s.world.HookCircuits(host)
	host.LoadFunctions(s.world.Packs.Files())
	host.LoadDialogues(s.world.Packs.Files())
	host.HoldTickingAreas()
	return host, nil
}

// buildRegistry registers vanilla (the registry and the player setup),
// runs Config.Setup and the plugins' Setup, and freezes the registry. The player setup is frozen
// when Run starts the players. It runs once, in New, before any transport
// can open.
func (s *Server) buildRegistry() error {
	reg := registry.NewSetup(s.log.With("part", "registry"), plugin.OwnerVanilla)
	if err := registry.Vanilla(reg); err != nil {
		return err
	}
	ps, err := player.NewSetup(s.log.With("part", "setup"))
	if err != nil {
		return err
	}
	if err := vanilla.Register(ps); err != nil {
		return fmt.Errorf("helix: commands: %w", err)
	}
	list := vanilla.PluginsCommand{OnPanic: s.panicked, Plugins: func() *manager.Manager {
		if s.plugins == nil {
			return nil
		}
		return s.plugins.m
	}}
	if err := list.Register(ps); err != nil {
		return err
	}
	setup := &Setup{Setup: reg, Player: ps}
	if s.conf.Setup != nil {
		if err := s.conf.Setup(setup.As(plugin.OwnerServer)); err != nil {
			return fmt.Errorf("helix: setup: %w", err)
		}
	}
	if s.plugins, err = newPlugins(s, ps.Owners()); err != nil {
		return err
	}
	if err := s.plugins.setup(setup); err != nil {
		return err
	}
	r, err := reg.Freeze()
	if err != nil {
		return err
	}
	s.reg, s.setup = r, ps
	// Changes to the creative inventory or recipes reach players already
	// online at once. Whether BDS re-sends these packets the same way is
	// still to be checked per packet.
	r.Creative.OnChange(func(p *packet.CreativeContent) { s.shared.Broadcast(p) })
	r.Crafting.OnChange(func(*packet.CraftingData) {
		// Each player gets its own list: some have recipes taken away.
		s.shared.SendRecipes()
	})
	r.Trims.OnChange(func(p *packet.TrimData) { s.shared.Broadcast(p) })
	s.log.Info("Registry frozen", "block states", r.Blocks.Count(), "items", r.Items.Count(),
		"biomes", r.Biomes.Count(), "entity types", r.EntityTypes.Count())
	return nil
}

// Registry is everything built at boot: blocks, items, biomes and entity
// types (frozen), and the creative inventory and recipes (changeable).
func (s *Server) Registry() *registry.Registry { return s.reg }

// Host returns what runs the players, nil until Run started.
func (s *Server) Host() *player.Host { return s.players.Load() }

// Players returns the players online in every world. Empty until Run started.
func (s *Server) Players() []*player.Player { return s.shared.Online() }

// PlayerCount returns how many players are online.
func (s *Server) PlayerCount() int { return len(s.shared.Online()) }

// SetBorderBlocks turns the walls of border blocks on or off in every dimension (see
// world.Dimension.SetBorderBlocks; BDS has no such switch). A restart turns them on again.
// Valid once the world is open. Safe from any goroutine.
func (s *Server) SetBorderBlocks(on bool) {
	for _, d := range s.world.Dimensions() {
		d.SetBorderBlocks(on)
	}
}

// crashError is a panic the server recovered and stopped for.
type crashError struct{ v any }

func (c *crashError) Error() string { return fmt.Sprintf("helix: crashed: %v", c.v) }

// panicked is a panic recovered anywhere in the server. Helix's own choice, as BDS sends
// nothing when it crashes: every player is told the server shut down at once, without
// waiting for a tick, then Run stops and saves what it can. Runs: the goroutine that panicked.
func (s *Server) panicked(v any, stack []byte) {
	s.log.Error("Server crashed; stopping", "panic", v, "stack", string(stack))
	s.crashOnce.Do(func() {
		s.crash.Store(&crashError{v: v})
		s.shared.Shut(packet.DisconnectReasonShutdown)
		if s.listener != nil {
			_ = s.listener.Close()
		}
	})
}

// startPeriodic runs what happens every so often outside any tick: telling clients the time and
// saving level.dat. The func it returns stops it and waits, so closing the world follows it.
func (s *Server) startPeriodic(host *player.Host) (stop func()) {
	quit, done := make(chan struct{}), make(chan struct{})
	go s.periodic(host, quit, done)
	return func() {
		close(quit)
		<-done
	}
}

// periodic is startPeriodic's goroutine: it runs until quit closes, then closes done.
func (s *Server) periodic(host *player.Host, quit <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	defer s.recovered()
	clocks := time.NewTicker(clockSyncTicks * world.TickDuration)
	defer clocks.Stop()
	saves := time.NewTicker(cmp.Or(s.conf.LevelSaveInterval, DefaultLevelSaveInterval))
	defer saves.Stop()
	for {
		select {
		case <-quit:
			return
		case <-clocks.C:
			host.SyncClocks()
			host.Apart(s.operators.ReloadIfChanged)
			host.Apart(s.bans.ReloadIfChanged)
		case <-saves.C:
			if err := s.world.SaveLevel(); err != nil {
				s.log.Error("Save level.dat", "err", err)
			}
		}
	}
}

// recovered is deferred by the server's own goroutines: it recovers a panic and passes it
// to panicked.
func (s *Server) recovered() {
	if v := recover(); v != nil {
		s.panicked(v, debug.Stack())
	}
}

// globalTick is the server's work every tick on the global goroutine: the plugins'
// scheduled tasks, then the dragon fight.
func (s *Server) globalTick() {
	s.plugins.m.Tick()
	s.world.Fight.Tick()
}

// ErrNoEnd is returned for the End's gateway ring while the End is closed or the
// server is not running.
var ErrNoEnd = endfight.ErrNoEnd

// SpawnEndGateway opens the next gateway of the ring around the End's exit portal, as a
// dragon's death does: see [endfight.Fight.SpawnGateway]. It returns the ring gateway's
// position at once; done, if not nil, gets the outer gateway's position once it is built, or
// false if its chunks never loaded. ErrNoEnd while the server is not running. Runs: anywhere.
func (s *Server) SpawnEndGateway(done func(outer cube.Pos, ok bool)) (cube.Pos, error) {
	if s.Host() == nil {
		return cube.Pos{}, ErrNoEnd
	}
	return s.world.Fight.SpawnGateway(done)
}

// accept admits every connection the listener takes until it closes.
func (s *Server) accept(host *player.Host) {
	for {
		c, err := s.listener.Accept()
		if err != nil {
			break
		}
		host.Admit(c, s.updateStatus)
	}
	_ = s.listener.Close()
}

// serverGuests is who is on the server, for the login. Before Run started the players there is
// no one.
type serverGuests struct{ s *Server }

// IsOnline implements network.Guests.
func (g serverGuests) IsOnline(id uuid.UUID) bool {
	_, ok := g.s.shared.Find(id)
	return ok
}

// IsFull implements network.Guests.
func (g serverGuests) IsFull() bool { return g.s.PlayerCount() >= g.s.shared.MaxPlayers() }

// Admits implements network.Guests.
func (g serverGuests) Admits(lg *network.Login) (allowed, pastLimit bool) {
	return g.s.allowlist.Admits(loginIdentity{lg})
}

// loginIdentity is who a login says it is, as the player lists see it.
type loginIdentity struct{ login *network.Login }

// Name implements playerlist.Identity.
func (i loginIdentity) Name() string { return i.login.Identity.DisplayName }

// XUID implements playerlist.Identity.
func (i loginIdentity) XUID() string { return i.login.Identity.XUID }

// Authenticated implements playerlist.Identity.
func (i loginIdentity) Authenticated() bool { return i.login.Authenticated }

// Screen implements network.Guests.
func (g serverGuests) Screen(addr netip.Addr) (refused bool, message string) {
	return g.s.bans.Screen(addr)
}

// Bans implements network.Guests.
func (g serverGuests) Bans(lg *network.Login) (refused bool, message string) {
	addr, ok := network.PlayerAddr(lg.RemoteAddr())
	return g.s.bans.Login(loginIdentity{lg}, addr, ok)
}

// newBans opens the ban lists of conf.
func newBans(conf Config) *banlist.Lists {
	log := conf.Log.With("part", "bans")
	b := conf.Bans
	return &banlist.Lists{
		Players:   banlist.NewPlayers(banlist.PlayersConfig{Config: banlist.Config{Path: b.PlayersFile, Log: log}, Trusted: conf.OnlineMode}),
		Addresses: banlist.NewAddresses(banlist.Config{Path: b.AddressesFile, Log: log}),
		VPN:       banlist.NewRanges(b.VPNFile, log), VPNAllowlisted: b.VPNAllowlisted, Messages: b.Messages,
		Downloaded: banlist.NewRanges(downloadedFile(b), log),
	}
}

// downloadedFile is the file of the downloaded VPN lists; empty without lists to fetch.
func downloadedFile(b BansConfig) string {
	if len(b.VPNURLs) == 0 {
		return ""
	}
	return b.VPNDownloadedFile
}

// newVPNDownload is the fetcher of conf's lists of VPN ranges into bans.Downloaded.
func newVPNDownload(conf Config, bans *banlist.Lists) (*banlist.Download, error) {
	b := conf.Bans
	d, err := banlist.NewDownload(banlist.DownloadConfig{
		URLs: b.VPNURLs, Every: b.VPNRefresh, MaxBytes: int64(b.VPNDownloadMB) << 20, Log: conf.Log.With("part", "bans"),
	}, bans.Downloaded)
	if err != nil {
		return nil, fmt.Errorf("helix: vpn-list-urls: %w", err)
	}
	return d, nil
}

// Refuses implements network.Guests.
func (g serverGuests) Refuses(lg *network.Login) (refused bool, message string) {
	host := g.s.players.Load()
	if host == nil {
		return false, ""
	}
	return host.Login(lg)
}

// updateStatus tells the server lists what the server is like now. Runs: anywhere.
func (s *Server) updateStatus() {
	st := network.Status{
		Name: s.conf.Name, LevelName: s.conf.LevelName, Players: s.PlayerCount(), MaxPlayers: s.shared.MaxPlayers(),
		ServerID: s.serverID, Port: network.PortOf(s.conf.NetherNet.Address), PortV6: network.PortOf(s.conf.NetherNet.Address),
		OnlineAuth: s.conf.OnlineMode, SelfSignedAuth: !s.conf.OnlineMode,
	}
	if h := s.Host(); h != nil {
		h.Apart(func() { st.GameMode = int32(h.DefaultGameMode()) }) //nolint:gosec // a game mode
	}
	s.listener.SetStatus(st)
}

// Scoreboard is the world's scoreboard: objectives, scores and display slots, as /scoreboard
// changes them. Plugins may read and change it from any goroutine; changes reach the players
// at once and are saved with the world. Nil until the world opens.
func (s *Server) Scoreboard() *scoreboard.Board { return s.world.Scoreboard }

// WorldStore is the store of the world's chunks and level keys. It is set
// while Run runs.
func (s *Server) WorldStore() mcdb.WorldStore { return s.world.Store }

// PlayerStore is the store of the players' saved data, with what the disk did not take yet. It
// is set while Run runs.
func (s *Server) PlayerStore() mcdb.PlayerStore { return s.world.PlayerSaves }

// Fire is the vanilla fire ticker: fire, soul fire and lava lighting fire. Nil when the
// server was given its own BlockTicker.
func (s *Server) Fire() *fire.Ticker { return s.world.Fire }

// Farm is the vanilla farming ticker: farmland, crops, stems, bone meal and tilling. Nil when
// the server was given its own BlockTicker.
func (s *Server) Farm() *farm.Ticker { return s.world.Farm }

// Weather returns the world's weather. Valid once the world is open. Safe from any goroutine.
func (s *Server) Weather() *weather.Weather { return s.world.Weather }

// ChunkWeather returns the overworld's lightning, ice and snow, nil before the overworld opens.
// Safe from any goroutine once the server runs.
func (s *Server) ChunkWeather() *weather.Ticker { return s.world.ChunkWeather }

// ExportBDS writes the world the server is running into a new BDS world in
// dst, which must not hold a database, while the server keeps running: it
// exports the newest save round when it begins. progress, if not nil, is
// called every few seconds. Call it from any goroutine while Run runs.
func (s *Server) ExportBDS(dst string, progress func(convert.Progress)) error {
	return s.world.Export(dst, progress)
}

// ExportBDSWorld writes the Helix world in dir into a new BDS world in dst,
// which must not hold a database. No server may have the world open.
// progress, if not nil, is called every few seconds.
func ExportBDSWorld(dir, dst string, progress func(convert.Progress)) error {
	return level.Export(dir, dst, progress)
}

// SetItemLifetime changes how many ticks old items vanish at, for every item
// without its own lifetime, also those already in the world. Vanilla's is 6000;
// player.ItemLifetimeForever keeps them. Does nothing until Run started: to set
// it from the start, use player.Systems' ItemLifetime in Config.Setup.
func (s *Server) SetItemLifetime(by *plugin.Owner, ticks int32) {
	if host := s.players.Load(); host != nil {
		host.SetItemLifetime(by, ticks)
	}
}

// SetTuning changes a player.Tune for every player without its own value, false if
// it could not. Does nothing until Run started: to set a default from the start, use
// player.Setup's SetTuning in Config.Setup.
func (s *Server) SetTuning(by *plugin.Owner, t player.Tune, v float32) bool {
	host := s.players.Load()
	return host != nil && host.SetTuning(by, t, v)
}

// EditEnchantment changes a registered enchantment while the server runs. fn gets a
// copy, and may run more than once.
func (s *Server) EditEnchantment(by *plugin.Owner, id int16, fn func(e *player.Enchantment)) bool {
	host := s.players.Load()
	return host != nil && host.EditEnchantment(by, id, fn)
}

// ClearTuning puts a player.Tune back to its default.
func (s *Server) ClearTuning(by *plugin.Owner, t player.Tune) {
	if host := s.players.Load(); host != nil {
		host.ClearTuning(by, t)
	}
}

// ClearAllTuning puts every player.Tune back to its default.
func (s *Server) ClearAllTuning(by *plugin.Owner) {
	if host := s.players.Load(); host != nil {
		host.ClearAllTuning(by)
	}
}
