// Package config reads the server settings file, BDS's server.properties, and turns the text of
// its level-seed into a seed. The settings themselves are helix.Config; this package only fills
// in the ones the file has.
//
// API: internal; plugins and programs use helix.Config.LoadProperties and helix.SeedFromText.
package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/helix-bedrock/helix/server/ops"
)

// The server's settings file is BDS's server.properties: key=value lines,
// # comments. Keys BDS has mean what they mean in BDS; Helix adds level-type
// and level-type-options. Keys Helix does not use yet are kept in the file
// and ignored.

// propertiesTemplate is written when the file does not exist yet: the keys
// Helix reads, with the values the settings have then (helix.DefaultConfig's in cmd/helix).
const propertiesTemplate = `# Helix server settings, in BDS's server.properties format.

server-name=%s
# Used as the server name in the server list.

max-players=%d
# The most players that can be online at once.

online-mode=%t
# Players must be signed in to Xbox Live.

server-port=%d
# The port players join on (UDP), and the NetherNet signaling port (TCP). Each server on one
# machine needs its own.

view-distance=%d
# The largest view distance in chunks a player gets.

tick-distance=%d
# Chunks this far from a player, in chunks, are loaded and ticked.

mob-spawning=%t
# Mobs spawn on their own where the world's domobspawning game rule allows it. false keeps
# every world's spawning off; monster spawners and spawn eggs still work.

default-player-permission-level=member
# The permission level of players joining for the first time: visitor, member or operator.
# permissions.json and what a player was given since win over it.

allow-cheats=%t
# Players may run cheat commands (/give, /time and most others) at the permission each needs.
# With false they are left with the likes of /list, /tell and /kick; the console runs everything.

level-name=%s
# The world's folder in worlds/, and the name of a new world.

level-seed=
# The seed of a new world: a number, or text that is hashed into one. Empty means a random one. An existing world keeps its own.

level-type=
# How chunks the world has not saved are made: vanilla (Minecraft's own terrain), flat, void,
# or a type a plugin adds. Empty means what the world was made as; a new world is vanilla.
# Setting it on an existing world changes only chunks it has not saved yet.

level-type-options=
# The type's own setting. vanilla: the path of a worldgen JSON file that changes biomes,
# features, structures and terrain. flat: the layers, as level.dat's FlatWorldLayers JSON,
# such as {"biome_id":1,"block_layers":[{"block_name":"minecraft:bedrock","count":1},{"block_name":"minecraft:grass_block","count":3}],"world_version":"version.post_1_18"}
`

// Properties are the settings the file can change, each a pointer to where the server keeps it.
// Every field is required.
type Properties struct {
	// Name is server-name, LevelName level-name.
	Name, LevelName *string
	// MaxPlayers is max-players.
	MaxPlayers *int
	// OnlineMode is online-mode, MobSpawning mob-spawning, Achievements achievements and
	// AllowCheats allow-cheats.
	OnlineMode, MobSpawning, Achievements, AllowCheats *bool
	// ViewDistance is view-distance and TickDistance tick-distance, in chunks.
	ViewDistance, TickDistance *int32
	// DefaultPermission is default-player-permission-level; it points to nil until one is set.
	DefaultPermission **ops.Level
	// Seed is level-seed; it points to nil for a random seed.
	Seed **int64
	// WorldType is level-type, WorldTypeOptions level-type-options.
	WorldType, WorldTypeOptions *string
	// RakNetAddress and NetherNetAddress are the listen addresses; server-port sets the port of
	// both and keeps their hosts.
	RakNetAddress, NetherNetAddress *string
}

// Load reads the server settings file at path (server.properties) into the settings. A missing
// file is written with the values they have first, as BDS ships its own. Keys the file leaves
// out keep their values.
func (p Properties) Load(path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the operator's own setting
	if errors.Is(err, os.ErrNotExist) {
		data = fmt.Appendf(nil, propertiesTemplate, *p.Name, *p.MaxPlayers, *p.OnlineMode, p.ServerPort(), *p.ViewDistance, *p.TickDistance, *p.MobSpawning, *p.AllowCheats, *p.LevelName)
		if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // a settings file others may read
			return fmt.Errorf("helix: write %s: %w", path, err)
		}
	} else if err != nil {
		return fmt.Errorf("helix: read %s: %w", path, err)
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("helix: %s line %d: want key=value", path, n)
		}
		if err := p.Set(strings.TrimSpace(key), strings.TrimSpace(value)); err != nil {
			return fmt.Errorf("helix: %s line %d: %w", path, n, err)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("helix: read %s: %w", path, err)
	}
	return nil
}

// Set applies one key of the settings file. A key Helix does not use is ignored; an error says
// what is wrong with the value.
func (p Properties) Set(key, value string) error {
	var err error
	switch key {
	case "server-name":
		*p.Name = value
	case "max-players":
		*p.MaxPlayers, err = strconv.Atoi(value)
	case "online-mode":
		*p.OnlineMode, err = strconv.ParseBool(value)
	case "server-port":
		err = p.setServerPort(value)
	case "view-distance":
		*p.ViewDistance, err = parseInt32(value)
	case "tick-distance":
		*p.TickDistance, err = parseInt32(value)
	case "mob-spawning":
		*p.MobSpawning, err = strconv.ParseBool(value)
	case "achievements":
		*p.Achievements, err = strconv.ParseBool(value)
	case "default-player-permission-level":
		err = p.setDefaultPermission(value)
	case "allow-cheats":
		*p.AllowCheats, err = strconv.ParseBool(value)
	case "level-name":
		*p.LevelName = value
	case "level-seed":
		*p.Seed = nil
		if seed, ok := SeedFromText(value); ok {
			*p.Seed = &seed
		}
	case "level-type":
		*p.WorldType = value
	case "level-type-options":
		*p.WorldTypeOptions = value
	}
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

// setDefaultPermission applies BDS's default-player-permission-level. A level that does not
// exist is refused, where BDS silently takes member.
func (p Properties) setDefaultPermission(value string) error {
	lv, ok := ops.ParseLevel(value)
	if !ok || lv == ops.Custom {
		return fmt.Errorf("%q is not visitor, member or operator", value)
	}
	*p.DefaultPermission = &lv
	return nil
}

// ServerPort is the port in the RakNet listen address, for the settings file BDS's
// server-port; DefaultServerPort when the address has none.
func (p Properties) ServerPort() int {
	_, port, err := net.SplitHostPort(*p.RakNetAddress)
	if err != nil {
		return DefaultServerPort
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return DefaultServerPort
	}
	return n
}

// DefaultServerPort is BDS's server-port default, the UDP port Bedrock clients join on.
const DefaultServerPort = 19132

// setServerPort applies BDS's server-port: the RakNet listen port and the NetherNet
// signaling port, keeping each address's host.
func (p Properties) setServerPort(value string) error {
	n, err := strconv.Atoi(value)
	if err != nil {
		return err
	}
	if n < 1 || n > 65535 {
		return fmt.Errorf("port %d is not between 1 and 65535", n)
	}
	*p.RakNetAddress = withPort(*p.RakNetAddress, value)
	*p.NetherNetAddress = withPort(*p.NetherNetAddress, value)
	return nil
}

// withPort returns addr with its port replaced by port; an address with no host listens
// on every interface.
func withPort(addr, port string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = ""
	}
	return net.JoinHostPort(host, port)
}

func parseInt32(s string) (int32, error) {
	v, err := strconv.ParseInt(s, 10, 32)
	return int32(v), err
}

// seedSpace is the whitespace BDS trims from both ends of level-seed.
const seedSpace = " \t\n\v\f\r"

// seedHashMultiplier is the multiplier of the text seed hash.
const seedHashMultiplier = 31

// SeedFromText turns a level-seed value into a world seed as BDS does. The value is
// trimmed; a whole base-10 number that fits in 64 bits is the seed; any other text is
// hashed by its code points (h = h*31 + c in 32 bits, stopping at bad UTF-8) and the
// 32-bit hash, sign-extended, is the seed. ok is false for an empty value, which means
// a random seed.
func SeedFromText(s string) (seed int64, ok bool) {
	s = strings.Trim(s, seedSpace)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, true
	}
	return int64(textSeedHash(s)), true
}

// textSeedHash hashes text by its code points, stopping at the first bad UTF-8.
func textSeedHash(s string) int32 {
	var h int32
	for s != "" {
		r, size := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && size <= 1 {
			break
		}
		h = h*seedHashMultiplier + r
		s = s[size:]
	}
	return h
}

// RandomSeed is a new world's seed when none is set: any 64-bit value, as BDS draws.
func RandomSeed() int64 {
	return int64(rand.Uint64()) //nolint:gosec // a seed, the bits as drawn
}
