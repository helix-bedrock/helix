package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/helix-bedrock/helix/debug/playback/film"
	"github.com/helix-bedrock/helix/server/ops"
)

// The server's settings file is BDS's server.properties: key=value lines, # comments. Keys BDS has
// mean what they mean in BDS; the others are Helix's own. Keys Helix does not use yet are kept in
// the file and ignored.

// Key is a key of the settings file.
type Key string

// The keys of the settings file. What each means is its comment in settings.
const (
	// KeyServerName is the name in the server list.
	KeyServerName Key = "server-name"
	// KeyMaxPlayers is the most players online at once.
	KeyMaxPlayers Key = "max-players"
	// KeyOnlineMode is whether players must be signed in to Xbox Live.
	KeyOnlineMode Key = "online-mode"
	// KeyAllowList is whether only the players of allowlist.json may join.
	KeyAllowList Key = "allow-list"
	// KeyServerPort is the port players join on.
	KeyServerPort Key = "server-port"
	// KeyViewDistance is the largest view distance in chunks.
	KeyViewDistance Key = "view-distance"
	// KeyTickDistance is how far around a player chunks are ticked, in chunks.
	KeyTickDistance Key = "tick-distance"
	// KeyMobSpawning is whether mobs may spawn on their own. Helix's own key.
	KeyMobSpawning Key = "mob-spawning"
	// KeyAchievements is whether players earn achievements. Helix's own key.
	KeyAchievements Key = "achievements"
	// KeyDefaultPermission is the permission level of players joining for the first time.
	KeyDefaultPermission Key = "default-player-permission-level"
	// KeyAllowCheats is whether players may run cheat commands.
	KeyAllowCheats Key = "allow-cheats"
	// KeyLevelName is the world's folder.
	KeyLevelName Key = "level-name"
	// KeyLevelSeed is the seed of a new world.
	KeyLevelSeed Key = "level-seed"
	// KeyLevelType is how new chunks are made. Helix's own key.
	KeyLevelType Key = "level-type"
	// KeyLevelTypeOptions is the level type's own setting. Helix's own key.
	KeyLevelTypeOptions Key = "level-type-options"
	// KeyLevelSaveInterval is how often level.dat is written. Helix's own key, as all below.
	KeyLevelSaveInterval Key = "level-save-interval"
	// KeySaveAllTimeout is how long /save hold waits for the chunks.
	KeySaveAllTimeout Key = "save-all-timeout"
	// KeyConnectTimeout is how long a connection may take to open.
	KeyConnectTimeout Key = "connect-timeout"
	// KeySignInTimeout is how long signing in to the signaling service may take.
	KeySignInTimeout Key = "sign-in-timeout"
	// KeyOverwriteOperatorBlocks lets the game write over blocks only an operator may break.
	KeyOverwriteOperatorBlocks Key = "overwrite-operator-blocks"
	// KeyVPNFile is the owner's list of VPN ranges, KeyVPNAllowlisted whether allowlisted
	// players may use one.
	KeyVPNFile        Key = "vpn-ranges-file"
	KeyVPNAllowlisted Key = "vpn-allowlisted"
	// KeyVPNURLs are lists of VPN ranges on the web, KeyVPNRefresh how often they are fetched and
	// KeyVPNDownloadMB their largest size.
	KeyVPNURLs       Key = "vpn-list-urls"
	KeyVPNRefresh    Key = "vpn-list-refresh"
	KeyVPNDownloadMB Key = "vpn-list-max-mb"
	// KeyBanMessage, KeyAddressBanMessage and KeyVPNMessage are what players kept out are told.
	KeyBanMessage        Key = "ban-message"
	KeyAddressBanMessage Key = "ip-ban-message"
	KeyVPNMessage        Key = "vpn-message"
	// KeySubChunkRate is how many sub chunks a second a client may ask for.
	KeySubChunkRate Key = "sub-chunk-requests-per-second"
	// KeyDisableCustomSkins is a setting of BDS: only the game's own skins are let (skin.Policy.TrustedOnly).
	KeyDisableCustomSkins Key = "disable-custom-skins"
	// KeySkinKilobytes, KeySkinInterval and KeySkinRate limit players' skins (skin.Limits, skin.Pace).
	KeySkinKilobytes Key = "skin-max-kilobytes"
	KeySkinInterval  Key = "skin-change-interval"
	KeySkinRate      Key = "skin-change-kilobytes-per-second"
	// KeyPluginStopWait is how long a stopping server waits for plugins.
	KeyPluginStopWait Key = "plugin-stop-wait"
	// KeySprintTimeout is how long /tick sprint may take.
	KeySprintTimeout Key = "sprint-timeout"
	// KeyOverrunLogInterval is how often slow ticks are logged.
	KeyOverrunLogInterval Key = "log-overrun-interval"
	// KeyPacketLimitLogInterval is how often packets over the limits are logged.
	KeyPacketLimitLogInterval Key = "log-packet-limit-interval"
	// KeyPlaybackLength, KeyPlaybackDistance and KeyPlaybackMemory limit what /playback records, KeyPlaybackArea and
	// KeyPlaybackSaveSize what it saves.
	KeyPlaybackLength   Key = "playback-length"
	KeyPlaybackDistance Key = "playback-copy-distance"
	KeyPlaybackMemory   Key = "playback-memory"
	KeyPlaybackArea     Key = "playback-area"
	KeyPlaybackSaveSize Key = "playback-save-size"
	// KeyCommandBurst and KeyCommandEvery are how fast players who are no operators may send
	// commands.
	KeyCommandBurst Key = "command-burst"
	KeyCommandEvery Key = "command-interval"
)

// setting is one key of the settings file: how it is read, written and explained.
type setting struct {
	// key is the key in the file.
	key Key
	// comment explains the key in a new file, a line for each of the file's.
	comment string
	// unwritten leaves the key out of a new file: Helix reads it, but only who looks for it should
	// turn it on.
	unwritten bool
	// text is the setting's value now, as the file has it.
	text func(Properties) string
	// set applies a value of the file; its error says what is wrong with the value.
	set func(p Properties, value string) error
}

// settings are the keys Helix reads, in the order a new file has them. Never changed.
var settings = []setting{
	words(KeyServerName, "Used as the server name in the server list.", func(p Properties) *string { return p.Name }),
	number(KeyMaxPlayers, "The most players that can be online at once.", func(p Properties) *int { return p.MaxPlayers }),
	toggle(KeyOnlineMode, "Players must be signed in to Xbox Live.", func(p Properties) *bool { return p.OnlineMode }),
	toggle(KeyAllowList, `Only the players allowlist.json names can join. It needs online-mode; /allowlist in the console
changes the list.`, func(p Properties) *bool { return p.Allowlist }),
	{
		key: KeyServerPort,
		comment: `The port players join on (UDP), and the NetherNet signaling port (TCP). Each server on one
machine needs its own.`,
		text: func(p Properties) string { return strconv.Itoa(p.ServerPort()) },
		set:  Properties.setServerPort,
	},
	number(KeyViewDistance, fmt.Sprintf(`The largest view distance in chunks a player gets.
At least %d; less is raised to it.`, MinViewDistance), func(p Properties) *int32 { return p.ViewDistance }),
	number(KeyTickDistance, fmt.Sprintf(`Chunks this far from a player, in chunks, are loaded and ticked.
From %d to %d; what is outside is moved to the nearer one.`, MinTickDistance, MaxTickDistance), func(p Properties) *int32 { return p.TickDistance }),
	toggle(KeyMobSpawning, `Mobs spawn on their own where the world's domobspawning game rule allows it. false keeps
every world's spawning off; monster spawners and spawn eggs still work.`, func(p Properties) *bool { return p.MobSpawning }),
	unwritten(toggle(KeyAchievements, `Players can earn achievements, as in a world without cheats: cheats then start off whatever
allow-cheats says. A world last saved with cheats on, or in creative, loses its achievements for good.`, func(p Properties) *bool { return p.Achievements })),
	{
		key: KeyDefaultPermission,
		comment: `The permission level of players joining for the first time: visitor, member or operator.
permissions.json and what a player was given since win over it.`,
		text: Properties.defaultPermission,
		set:  Properties.setDefaultPermission,
	},
	toggle(KeyAllowCheats, `Players may run cheat commands (/give, /time and most others) at the permission each needs.
With false they are left with the likes of /list, /tell and /kick; the console runs everything.`, func(p Properties) *bool { return p.AllowCheats }),
	words(KeyLevelName, "The world's folder in worlds/, and the name of a new world.", func(p Properties) *string { return p.LevelName }),
	{
		key:     KeyLevelSeed,
		comment: "The seed of a new world: a number, or text that is hashed into one. Empty means a random one. An existing world keeps its own.",
		text:    Properties.seed,
		set:     Properties.setSeed,
	},
	words(KeyLevelType, `How chunks the world has not saved are made: vanilla (Minecraft's own terrain), flat, void,
or a type a plugin adds. Empty means what the world was made as; a new world is vanilla.
Setting it on an existing world changes only chunks it has not saved yet.`, func(p Properties) *string { return p.WorldType }),
	words(KeyLevelTypeOptions, `The type's own setting. vanilla: the path of a worldgen JSON file that changes biomes,
features, structures and terrain. flat: the layers, as level.dat's FlatWorldLayers JSON,
such as {"biome_id":1,"block_layers":[{"block_name":"minecraft:bedrock","count":1},{"block_name":"minecraft:grass_block","count":3}],"world_version":"version.post_1_18"}`,
		func(p Properties) *string { return p.WorldTypeOptions }),
	span(KeyLevelSaveInterval, `How often level.dat, with the world's time and game rules, is written while the server runs.
A server that is killed loses at most this much of it.`,
		time.Second, time.Hour, func(p Properties) *time.Duration { return p.LevelSaveInterval }),
	span(KeySaveAllTimeout, "How long /save hold waits for the loaded chunks to be saved before it gives up.",
		time.Second, 10*time.Minute, func(p Properties) *time.Duration { return p.SaveAllTimeout }),
	span(KeyConnectTimeout, `How long a player's connection may take to open. Finding a way through the player's network
alone may take 30s, so shorter would turn players away.`,
		30*time.Second, 5*time.Minute, func(p Properties) *time.Duration { return p.ConnectTimeout }),
	span(KeySignInTimeout, `How long one try at signing in to Microsoft's signaling service may take, for a server
that does.`,
		5*time.Second, 10*time.Minute, func(p Properties) *time.Duration { return p.SignInTimeout }),
	between(KeySubChunkRate, `How many sub chunks (16x16x16 blocks) a second a player's game may ask for; more are not
answered. A whole view of 32 chunks is about 100000. Lower protects against floods, higher fills
large views faster.`,
		1<<10, 1<<20, func(p Properties) *int { return p.SubChunkRate }),
	toggle(KeyOverwriteOperatorBlocks, `Pistons, growing trees, portals, the End's podium and everything else besides operators,
commands and structures may write over command, structure, allow, deny and border blocks, as on BDS. With
false such a block stays where it is.`, func(p Properties) *bool { return p.OverwriteOperatorBlocks }),
	words(KeyBanMessage, `What a banned player is told; the reason of the ban and its end follow on lines of their
own. /ban, /unban and /banlist change and show banned-players.json.`, func(p Properties) *string { return p.BanMessage }),
	words(KeyAddressBanMessage, `What a player from a banned address is told. /ipban, /unbanip and /banlist ips change and
show banned-ips.json.`, func(p Properties) *string { return p.AddressBanMessage }),
	words(KeyVPNFile, `A text file of VPN and proxy address ranges, one address or CIDR range (203.0.113.0/24,
2001:db8::/32) a line, # a comment. Connections from them are turned away. Empty, the default, is
none. Helix asks no outside service: the list is the owner's own. No list is complete, and one may
hold the address of a player who uses no VPN.`, func(p Properties) *string { return p.VPNFile }),
	{
		key: KeyVPNURLs,
		comment: `Lists of VPN ranges on the web in the format of vpn-ranges-file, https only, separated by commas,
such as the vpn lists of github.com/X4BNet/lists_vpn (output/vpn/ipv4.txt and ipv6.txt; its datacenter
lists hold ordinary hosting too). Empty, the default, fetches nothing. Else the server fetches them in
the background, sends nothing about any player, and keeps them in vpn-ranges-downloaded.txt for the next
start. A list that does not come, or far shorter than the last, keeps the last good one. No list is
complete, and one may hold the address of a player who uses no VPN.`,
		text: func(p Properties) string { return strings.Join(*p.VPNURLs, listSeparator) },
		set:  func(p Properties, value string) error { *p.VPNURLs = splitList(value); return nil },
	},
	span(KeyVPNRefresh, "How often the lists of vpn-list-urls are fetched again.",
		time.Hour, 30*24*time.Hour, func(p Properties) *time.Duration { return p.VPNRefresh }),
	between(KeyVPNDownloadMB, "The most MB the lists of vpn-list-urls may have together; a larger download keeps the last good one.",
		1, 1<<10, func(p Properties) *int { return p.VPNDownloadMB }),
	toggle(KeyVPNAllowlisted, "Players allowlist.json names may join through an address of vpn-ranges-file.",
		func(p Properties) *bool { return p.VPNAllowlisted }),
	words(KeyVPNMessage, "What a player turned away for an address of vpn-ranges-file is told.",
		func(p Properties) *string { return p.VPNMessage }),
	toggle(KeyDisableCustomSkins, `Only skins made in the game's character creator or sold in its store are shown. A player with any
other gets a plain skin.`, func(p Properties) *bool { return p.DisableCustomSkins }),
	between(KeySkinKilobytes, `The largest skin in KiB a player may have, with its cape, model and animations. Everyone is sent
the skin of everyone, so large ones slow down joining. A player with a larger one gets a plain skin. One of more than
about 2300 may not reach players who connect over RakNet.`,
		128, 10<<10, func(p Properties) *int { return p.SkinKilobytes }),
	span(KeySkinInterval, `The least time between two skin changes of one player while playing. Of faster ones the last is
shown when the time is up.`,
		100*time.Millisecond, time.Hour, func(p Properties) *time.Duration { return p.SkinInterval }),
	between(KeySkinRate, `How many KiB a second of changed skins each player is sent at most. More changes wait for their
turn, so nobody can fill the others' connections by changing skins.`,
		32, 1<<20, func(p Properties) *int { return p.SkinRate }),
	span(KeyPluginStopWait, "How long a stopping server waits for the background tasks of each plugin. 0s does not wait.",
		0, 5*time.Minute, func(p Properties) *time.Duration { return p.PluginStopWait }),
	span(KeySprintTimeout, "How long /tick sprint may take before it is ended early.",
		time.Second, time.Hour, func(p Properties) *time.Duration { return p.SprintTimeout }),
	span(KeyOverrunLogInterval, `The least time between two log warnings that the ticks of one part of the world take too
long.`,
		time.Second, time.Hour, func(p Properties) *time.Duration { return p.OverrunLogInterval }),
	span(KeyPacketLimitLogInterval, "The least time between two log lines about one player sending too many packets.",
		time.Second, time.Hour, func(p Properties) *time.Duration { return p.PacketLimitLogInterval }),
	span(KeyPlaybackLength, "How long a recording of /playback (test commands only) may get before it stops, in world time.",
		time.Second, time.Hour, func(p Properties) *time.Duration { return p.PlaybackLength }),
	span(KeyPlaybackDistance, `The world time between two copies of the world in a recording. Closer copies go back faster and
take more memory, and each makes the world stand still for a moment.`,
		100*time.Millisecond, time.Minute, func(p Properties) *time.Duration { return p.PlaybackDistance }),
	number(KeyPlaybackMemory, "The most memory in MB a recording may take before it stops, and a saved one when it is played.", func(p Properties) *int { return p.PlaybackMemoryMB }),
	between(KeyPlaybackArea, `How many chunks wide the area is that /playback save keeps, round the player who saves. All of it
must be loaded, so a wider one needs a longer view distance.`,
		1, film.MaxSide, func(p Properties) *int { return p.PlaybackSide }),
	between(KeyPlaybackSaveSize, "How much room in MB the saved recordings of a world may take together, in its folder playback.",
		1, 1<<20, func(p Properties) *int { return p.PlaybackSavedMB }),
	between(KeyCommandBurst, `How many commands a player who is no operator may send at once; one more is refused with a
message until one is earned back. Operators and the console have no limit.`,
		1, 1<<16, func(p Properties) *int { return p.CommandBurst }),
	span(KeyCommandEvery, "How long a player who is no operator takes to earn back one command.",
		time.Millisecond, time.Minute, func(p Properties) *time.Duration { return p.CommandEvery }),
}

// file is a new settings file with the values the settings have now.
func (p Properties) file() []byte {
	var b bytes.Buffer
	b.WriteString("# Helix server settings, in BDS's server.properties format.\n")
	for _, s := range settings {
		if s.unwritten {
			continue
		}
		fmt.Fprintf(&b, "\n%s=%s\n", s.key, s.text(p))
		for line := range strings.Lines(s.comment) {
			b.WriteString("# " + line)
		}
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// words is a setting that takes any text.
func words(key Key, comment string, at func(Properties) *string) setting {
	return setting{
		key: key, comment: comment,
		text: func(p Properties) string { return *at(p) },
		set:  func(p Properties, value string) error { *at(p) = value; return nil },
	}
}

// toggle is a setting that is true or false.
func toggle(key Key, comment string, at func(Properties) *bool) setting {
	return setting{
		key: key, comment: comment,
		text: func(p Properties) string { return strconv.FormatBool(*at(p)) },
		set: func(p Properties, value string) (err error) {
			*at(p), err = strconv.ParseBool(value)
			return err
		},
	}
}

// number is a setting that is a whole number. As BDS, an empty value keeps the default, and a
// number past what 32 bits hold is taken as the nearest one they hold, with a warning.
func number[T int | int32](key Key, comment string, at func(Properties) *T) setting {
	return setting{
		key: key, comment: comment,
		text: func(p Properties) string { return strconv.FormatInt(int64(*at(p)), 10) },
		set: func(p Properties, value string) error {
			if value == "" {
				return nil
			}
			n, err := strconv.ParseInt(value, 10, 32)
			if errors.Is(err, strconv.ErrRange) {
				p.log().Warn("settings: number out of range, taking the nearest", "key", key, "value", value, "taken", n)
				err = nil
			}
			if err != nil {
				return fmt.Errorf("%q is not a whole number", value)
			}
			*at(p) = T(n)
			return nil
		},
	}
}

// between is a whole number from lo to hi.
func between(key Key, comment string, lo, hi int, at func(Properties) *int) setting {
	return limited(number(key, comment, at), lo, hi, at, strconv.Itoa)
}

// span is a time from lo to hi, written with its unit, such as 30s or 2m. An empty value keeps
// the default, as a number's does.
func span(key Key, comment string, lo, hi time.Duration, at func(Properties) *time.Duration) setting {
	return limited(setting{
		key: key, comment: comment,
		text: func(p Properties) string { return spanText(*at(p)) },
		set: func(p Properties, value string) error {
			if value == "" {
				return nil
			}
			d, err := time.ParseDuration(value)
			if err != nil {
				return fmt.Errorf("%q is not a time with its unit, such as 30s or 2m", value)
			}
			*at(p) = d
			return nil
		},
	}, lo, hi, at, spanText)
}

// limited is s refusing values below lo or above hi and saying so in its comment. text writes a
// value as the file has it. A refused value changes nothing.
func limited[T cmp.Ordered](s setting, lo, hi T, at func(Properties) *T, text func(T) string) setting {
	set := s.set
	s.comment += fmt.Sprintf("\nFrom %s to %s.", text(lo), text(hi))
	s.set = func(p Properties, value string) error {
		old := *at(p)
		if err := set(p, value); err != nil {
			*at(p) = old
			return err
		}
		if v := *at(p); v < lo || v > hi {
			*at(p) = old
			return fmt.Errorf("%s is not between %s and %s", value, text(lo), text(hi))
		}
		return nil
	}
	return s
}

// spanText is d as people write it: 1m, not 1m0s.
func spanText(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// unwritten is s left out of a new file.
func unwritten(s setting) setting {
	s.unwritten = true
	return s
}

// defaultPermission is default-player-permission-level as the file has it.
func (p Properties) defaultPermission() string {
	if lv := *p.DefaultPermission; lv != nil {
		return lv.String()
	}
	return ops.Member.String()
}

// seed is level-seed as the file has it: the number, or nothing for a random one.
func (p Properties) seed() string {
	if seed := *p.Seed; seed != nil {
		return strconv.FormatInt(*seed, 10)
	}
	return ""
}

// setSeed applies level-seed.
func (p Properties) setSeed(value string) error {
	*p.Seed = nil
	if seed, ok := SeedFromText(value); ok {
		*p.Seed = &seed
	}
	return nil
}

// listSeparator separates the values of a setting that is a list.
const listSeparator = ","

// splitList is the values of a list setting, spaces around them and empty ones left out.
func splitList(value string) []string {
	var out []string
	for _, v := range strings.Split(value, listSeparator) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
