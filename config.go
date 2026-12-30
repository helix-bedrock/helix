package helix

import (
	"log/slog"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/debug/playback"
	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/banlist"
	"github.com/helix-bedrock/helix/server/config"
	"github.com/helix-bedrock/helix/server/network"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/helix/server/plugin/manager"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/generator"
	"github.com/helix-bedrock/helix/world/open"
	"github.com/helix-bedrock/nethernet"
	"github.com/helix-bedrock/protocol/auth"
)

// Config configures a Server. Start from [DefaultConfig].
type Config struct {
	// Log receives the server's log. If nil, slog.Default().
	Log *slog.Logger
	// Name is the server name in the server list.
	Name string
	// LevelName is the world's name: its folder in WorldsDir, the name a
	// new world gets, and the name in the server list on LAN.
	LevelName string
	// WorldsDir is the folder worlds are kept in, as BDS's worlds folder.
	WorldsDir string
	// StructuresDir is a folder of .mcstructure files that structure blocks and /structure
	// load from, laid out as a behaviour pack's structures folder: <namespace>/<name>.mcstructure,
	// and for the mystructure namespace also <name>.mcstructure. It is looked in after
	// structures kept in memory and before the world. Helix's own addition (BDS reads them only
	// from behaviour packs); empty reads no folder.
	StructuresDir string
	// TracePackets names packet types logged whole, both ways, at info level (such as
	// "Interact", "ItemStackRequest"), for in-game testing. Empty logs none.
	TracePackets []string
	// Storage replaces where the world and players are kept.
	Storage StorageConfig
	// WorldType names how chunks the world has not saved are made: a name in
	// Generators, by default "vanilla" (BDS's terrain), "flat" or "void". Empty
	// means the type level.dat names, and vanilla for a new world. A type set
	// here is written to level.dat, so the world stays that type.
	WorldType string
	// WorldTypeOptions is the type's own setting: for vanilla the path of a
	// worldgen JSON file that changes the world (biomes, features,
	// structures, terrain), for flat the layers as FlatWorldLayers JSON.
	// Empty means the type's defaults.
	WorldTypeOptions string
	// Generators are the world types WorldType picks from. DefaultConfig
	// fills in vanilla, flat and void; add your own here. Nil means those
	// three.
	Generators generator.Types
	// Seed is a new world's seed, BDS's level-seed. Nil means a random one.
	// An existing world keeps its own.
	Seed *int64
	// Generator, when set, makes the overworld's chunks instead of the world
	// type: for a generator built outside the type table.
	Generator world.Generator
	// BlockTicker gives blocks their ticks and their reactions to changes
	// beside them. Nil means vanilla's, which so far is water and lava
	// (package liquid).
	BlockTicker world.BlockTicker
	// ViewDistance is the largest view radius in chunks a player gets,
	// BDS's view-distance: at least [config.MinViewDistance], less is raised to it.
	ViewDistance int32
	// TickDistance is the radius in chunks kept loaded and ticked around
	// each player, BDS's tick-distance: held between [config.MinTickDistance] and
	// [config.MaxTickDistance].
	TickDistance int32
	// EntityViewRadius2 is the square of the radius in chunks within which
	// players see other players and entities, whatever the view and tick
	// distances; see world.Config.EntityViewRadius2.
	EntityViewRadius2 int32
	// MobSpawning lets mobs spawn on their own (the natural spawner, structure mobs and
	// mineshaft carts) where level.dat's domobspawning allows it. Off by default: false keeps
	// every world's spawning off whatever its game rule says. server.properties' mob-spawning.
	// Monster spawners and spawn eggs still work.
	MobSpawning bool
	// Achievements lets players earn achievements, as BDS does in a world without cheats. Off by
	// default: the world is sent as one with achievements disabled. On, the world's cheats start
	// off whatever AllowCheats says, because a client earns nothing in a world with them: players,
	// operators too, can run only the commands BDS lets them run then. A world that was last saved
	// with cheats on, or whose default game mode is creative, loses its achievements for good; a new
	// world is made in survival instead of creative.
	// server.properties' achievements.
	Achievements bool
	// DefaultPermission is the permission level of players joining for the first time: visitor,
	// member or operator. Nil means member. The operator list and what a player was given since
	// win over it. Operators can change it until the server stops, in the permission screen.
	// server.properties' default-player-permission-level.
	DefaultPermission *ops.Level
	// AllowCheats lets players run cheat commands (/give, /time and most others) at the
	// permission each needs. server.properties' allow-cheats; /changesetting changes it while
	// the server runs. The console runs every command either way.
	AllowCheats bool
	// TickCores is how many goroutines tick the regions, shared by every world and
	// dimension. 0 means one per CPU; 1 ticks regions one after
	// another in a fixed order, for debugging and exact reproduction.
	TickCores int
	// LevelSaveInterval is how often level.dat (the world's time, rules and the like) is written
	// while the server runs: being killed loses at most this much of it. 0 means
	// DefaultLevelSaveInterval.
	LevelSaveInterval time.Duration
	// SaveAllTimeout is how long /save hold waits for the loaded chunks to be saved before it
	// fails. 0 means open.DefaultSaveAllTimeout.
	SaveAllTimeout time.Duration
	// SprintTimeout is how long /tick sprint may take before it is ended early. 0 means
	// world.DefaultSprintTimeout.
	SprintTimeout time.Duration
	// OverrunLogInterval is the least time between two warnings of one region that its ticks take
	// too long. 0 means world.DefaultOverrunLogInterval.
	OverrunLogInterval time.Duration
	// Playback limits what /playback records.
	Playback playback.Config
	// SubChunkRate is how many sub chunks a second a client may ask for; what it asks for beyond
	// that is not answered. 0 means world.DefaultSubChunkRate.
	SubChunkRate int
	// Commands is how fast players who are no operators may send commands; operators and the
	// console have no limit.
	Commands player.CommandBudget
	// Setup runs at boot after vanilla is registered, before everything is
	// frozen: plugins register, replace and delete blocks, items, biomes
	// and entity types, and replace or wrap packet handlers here. Nil means
	// vanilla only.
	Setup func(s *Setup) error
	// Plugins are the plugins compiled into the server. They are set up after Setup ran, each
	// after those it depends on, and enabled when Run starts. Later: [Server.Plugins].
	Plugins []AnyPlugin
	// PluginPanics is how often a plugin may panic before it is turned off; by default any
	// number of times.
	PluginPanics PanicLimit
	// PluginStopWait is how long a stopping server waits for the background tasks of each plugin;
	// 0 does not wait. DefaultConfig has manager.DefaultStopWait.
	PluginStopWait time.Duration
	// Redstone is every number redstone runs by: hopper timing, delays, signal reach and
	// the rest. Its zero value means [circuit.DefaultConfig], BDS's numbers. Change it
	// while running with [Server.SetRedstone].
	Redstone circuit.Config
	// OverwriteOperatorBlocks lets everything besides operators, commands and structures write
	// over the blocks only an operator may break (command, structure and world builder blocks),
	// as BDS does: pistons, growing trees and mushrooms, portals and their platforms, the End's
	// podium and gateways and the rest. Off, Helix's default, such a block stays and the rest
	// of what wrote goes on without it.
	OverwriteOperatorBlocks bool
	// MaxPlayers is how many players may be online at once.
	MaxPlayers int
	// OnlineMode requires every player to be signed in to Xbox Live. With it off, the
	// operator list grants nothing, since any client may claim any name or XUID.
	OnlineMode bool
	// OperatorsFile is the operator list, BDS's permissions.json: the players who join as
	// operators (or members or visitors), by XUID or by a name bound to the first
	// Xbox Live account that joins with it (package ops). It is read again when it changes
	// and on /permission reload. Empty keeps the list in memory only.
	OperatorsFile string
	// Allowlist lets only the players AllowlistFile names join. It needs OnlineMode.
	Allowlist bool
	// AllowlistFile is the allowlist, BDS's allowlist.json (package allowlist). It is read again on
	// /allowlist reload. Empty keeps the list in memory only.
	AllowlistFile string
	// Bans are Helix's own bans of players and addresses, and the owner's VPN list (package
	// banlist). BDS has none.
	Bans BansConfig
	// PacketLimitsFile is BDS's packetlimitconfig.json: limits shared by kinds of packets, in
	// place of the groups of Network.PacketLimits. It is read again on /reloadpacketlimitconfig.
	// Without the file, or with an empty name, those stay.
	PacketLimitsFile string
	// NetherNet configures the NetherNet transport, BDS's default.
	NetherNet NetherNetConfig
	// RakNet configures the RakNet transport.
	RakNet RakNetConfig
	// Transports are more transports to serve besides NetherNet and RakNet: a plugin's own,
	// or a network.Memory for bots in the same process (package sim).
	Transports []network.Transport
	// Network configures the login sequence.
	Network network.Config
	// Auth configures the Xbox Live token checks used in online mode.
	Auth auth.Config
}

// BansConfig configures the bans (package banlist). The files are read again when they change,
// and on /banlist reload.
type BansConfig struct {
	// PlayersFile is the list of banned players, banned-players.json. Empty keeps it in memory
	// only.
	PlayersFile string
	// AddressesFile is the list of banned addresses, banned-ips.json. Empty keeps it in memory
	// only.
	AddressesFile string
	// VPNFile is the owner's list of VPN and proxy address ranges: a text file, one address or
	// CIDR range a line. Connections from them are turned away. Empty, the default, is none.
	VPNFile string
	// VPNAllowlisted lets the players the allowlist names join through a VPN.
	VPNAllowlisted bool
	// VPNURLs are lists of VPN ranges on the web, https only, in the format of VPNFile. Empty, the
	// default, fetches nothing; else the server fetches them in the background every VPNRefresh
	// and keeps them in VPNDownloadedFile, which it reads at the next start without the network.
	VPNURLs []string
	// VPNRefresh is how often VPNURLs are fetched again.
	VPNRefresh time.Duration
	// VPNDownloadMB is the most MB the lists of VPNURLs may have together.
	VPNDownloadMB int
	// VPNDownloadedFile keeps the lists of VPNURLs.
	VPNDownloadedFile string
	// Messages are what players kept out are shown.
	Messages banlist.Messages
}

// StorageConfig replaces where the world and its players are kept. Every
// field is optional: by default both live in the world folder, in Helix's
// own format (world/hx), which converts to and from BDS's without loss.
type StorageConfig = open.Storage

// NetherNetConfig configures the NetherNet transport.
type NetherNetConfig = network.NetherNetSettings

// RakNetConfig configures the RakNet transport.
type RakNetConfig = network.RakNetSettings

// DefaultLevelSaveInterval is Config.LevelSaveInterval when it is 0.
const DefaultLevelSaveInterval = 30 * time.Second

// DefaultConfig returns BDS 1.26.60's defaults where Helix has the same
// setting: the name, the world worlds/Bedrock level, 10 players, a view
// distance of 32 chunks, a tick distance of 4, entities seen within BDS's
// 57-chunk disc, online mode, NetherNet on port 19132 with the identity key in
// keys/server_identity_key.pem, each connection on its own UDP port, and LAN
// signaling on. Helix differs in one way: RakNet is off, as Minecraft is
// removing it. Turn it on with RakNet.Enabled. For one forwarded UDP port, which
// BDS cannot do, set NetherNet.UDPPort.
func DefaultConfig() Config {
	return Config{
		Name:              "Dedicated Server",
		LevelName:         "Bedrock level",
		WorldsDir:         "worlds",
		StructuresDir:     "structures",
		MaxPlayers:        10,
		AllowCheats:       true,
		ViewDistance:      32,
		TickDistance:      world.DefaultConfig().SimulationDistance,
		EntityViewRadius2: world.DefaultConfig().EntityViewRadius2,
		OnlineMode:        true,
		OperatorsFile:     ops.FileName,
		AllowlistFile:     allowlist.FileName,
		Bans: BansConfig{
			PlayersFile: banlist.PlayersFileName, AddressesFile: banlist.AddressesFileName, Messages: banlist.DefaultMessages(),
			VPNRefresh: banlist.DefaultDownloadEvery, VPNDownloadMB: banlist.DefaultDownloadMB, VPNDownloadedFile: banlist.DownloadedFileName,
		},
		PacketLimitsFile: network.PacketLimitsFileName,
		NetherNet: NetherNetConfig{
			Enabled:         true,
			Address:         ":19132",
			IdentityKeyPath: nethernet.DefaultIdentityKeyPath,
			LAN:             true,
			ConnectTimeout:  network.DefaultConnectTimeout,
			SignInTimeout:   network.DefaultSignInTimeout,
		},
		RakNet:     RakNetConfig{Address: ":19132"},
		Network:    network.DefaultConfig(),
		Redstone:   circuit.DefaultConfig(),
		Generators: generator.Default(),

		LevelSaveInterval:  DefaultLevelSaveInterval,
		SaveAllTimeout:     open.DefaultSaveAllTimeout,
		SprintTimeout:      world.DefaultSprintTimeout,
		OverrunLogInterval: world.DefaultOverrunLogInterval, Playback: playback.DefaultConfig(),
		SubChunkRate:   world.DefaultSubChunkRate,
		Commands:       player.CommandBudget{Burst: player.DefaultCommandBurst, Every: player.DefaultCommandEvery},
		PluginStopWait: manager.DefaultStopWait,
	}
}

// LoadProperties reads the server settings file at path (server.properties)
// into c. A missing file is written with c's values first, as BDS ships its
// own. Keys the file leaves out keep c's values.
func (c *Config) LoadProperties(path string) error {
	return config.Properties{
		Name: &c.Name, LevelName: &c.LevelName, MaxPlayers: &c.MaxPlayers,
		OnlineMode: &c.OnlineMode, Allowlist: &c.Allowlist, MobSpawning: &c.MobSpawning, Achievements: &c.Achievements, AllowCheats: &c.AllowCheats,
		ViewDistance: &c.ViewDistance, TickDistance: &c.TickDistance, DefaultPermission: &c.DefaultPermission,
		Seed: &c.Seed, WorldType: &c.WorldType, WorldTypeOptions: &c.WorldTypeOptions,
		RakNetAddress: &c.RakNet.Address, NetherNetAddress: &c.NetherNet.Address,
		LevelSaveInterval: &c.LevelSaveInterval, SaveAllTimeout: &c.SaveAllTimeout, SprintTimeout: &c.SprintTimeout, PluginStopWait: &c.PluginStopWait,
		ConnectTimeout: &c.NetherNet.ConnectTimeout, SignInTimeout: &c.NetherNet.SignInTimeout, SubChunkRate: &c.SubChunkRate,
		DisableCustomSkins: &c.Network.Skins.TrustedOnly,
		SkinKilobytes:      &c.Network.Skins.Limits.Kilobytes, SkinRate: &c.Network.Skins.Pace.KilobytesPerSecond, SkinInterval: &c.Network.Skins.Pace.Interval,
		PlaybackLength: &c.Playback.Length, PlaybackDistance: &c.Playback.Distance, PlaybackMemoryMB: &c.Playback.MemoryMB,
		PlaybackSide: &c.Playback.Side, PlaybackSavedMB: &c.Playback.SavedMB, OverrunLogInterval: &c.OverrunLogInterval, PacketLimitLogInterval: &c.Network.PacketLimits.LogInterval,
		OverwriteOperatorBlocks: &c.OverwriteOperatorBlocks,
		VPNFile:                 &c.Bans.VPNFile, VPNAllowlisted: &c.Bans.VPNAllowlisted, VPNURLs: &c.Bans.VPNURLs,
		VPNRefresh: &c.Bans.VPNRefresh, VPNDownloadMB: &c.Bans.VPNDownloadMB,
		BanMessage: &c.Bans.Messages.Player, AddressBanMessage: &c.Bans.Messages.Address, VPNMessage: &c.Bans.Messages.VPN,
		CommandBurst: &c.Commands.Burst, CommandEvery: &c.Commands.Every, Log: c.Log,
	}.Load(path)
}

// SeedFromText turns a level-seed value into a world seed as BDS does: a whole number is the
// seed, any other text is hashed ([config.SeedFromText]). ok is false for an empty value,
// which means a random seed.
func SeedFromText(s string) (seed int64, ok bool) { return config.SeedFromText(s) }

// Setup is the one boot builder (API_DESIGN.md, "Registry"): the registry
// (blocks, items, biomes, entity types) and the player part (packet
// handlers, movement, gameplay: player.Handle, player.OnBlockBreak, ...).
// Vanilla registers through it first, then Config.Setup: there is no back
// door. Everything is frozen before a transport opens.
type Setup struct {
	*registry.Setup
	// Player is the player part of the Setup.
	Player *player.Setup
}

// As returns the same Setup acting for owner, a plugin's name in the log.
func (s *Setup) As(owner string) *Setup {
	return &Setup{Setup: s.Setup.As(owner), Player: s.Player.As(owner)}
}
