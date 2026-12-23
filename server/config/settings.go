package config

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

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
	{
		key: KeyServerPort,
		comment: `The port players join on (UDP), and the NetherNet signaling port (TCP). Each server on one
machine needs its own.`,
		text: func(p Properties) string { return strconv.Itoa(p.ServerPort()) },
		set:  Properties.setServerPort,
	},
	number(KeyViewDistance, "The largest view distance in chunks a player gets.", func(p Properties) *int32 { return p.ViewDistance }),
	number(KeyTickDistance, "Chunks this far from a player, in chunks, are loaded and ticked.", func(p Properties) *int32 { return p.TickDistance }),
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

// number is a setting that is a whole number.
func number[T int | int32](key Key, comment string, at func(Properties) *T) setting {
	return setting{
		key: key, comment: comment,
		text: func(p Properties) string { return strconv.FormatInt(int64(*at(p)), 10) },
		set: func(p Properties, value string) error {
			n, err := strconv.ParseInt(value, 10, 32)
			*at(p) = T(n)
			return err
		},
	}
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
