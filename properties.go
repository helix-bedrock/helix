package helix

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/server/ops"
)

// The server's settings file is BDS's server.properties: key=value lines,
// # comments. Keys BDS has mean what they mean in BDS; Helix adds level-type
// and level-type-options. Keys Helix does not use yet are kept in the file
// and ignored.

// propertiesTemplate is written when the file does not exist yet: the keys
// Helix reads, with DefaultConfig's values.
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

// LoadProperties reads the server settings file at path (server.properties)
// into c. A missing file is written with c's values first, as BDS ships its
// own. Keys the file leaves out keep c's values.
func (c *Config) LoadProperties(path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the operator's own setting
	if errors.Is(err, os.ErrNotExist) {
		data = fmt.Appendf(nil, propertiesTemplate, c.Name, c.MaxPlayers, c.OnlineMode, c.serverPort(), c.ViewDistance, c.TickDistance, c.MobSpawning, c.AllowCheats, c.LevelName)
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
		if err := c.setProperty(strings.TrimSpace(key), strings.TrimSpace(value)); err != nil {
			return fmt.Errorf("helix: %s line %d: %w", path, n, err)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("helix: read %s: %w", path, err)
	}
	return nil
}

// setProperty applies one key of the settings file.
func (c *Config) setProperty(key, value string) error {
	var err error
	switch key {
	case "server-name":
		c.Name = value
	case "max-players":
		c.MaxPlayers, err = strconv.Atoi(value)
	case "online-mode":
		c.OnlineMode, err = strconv.ParseBool(value)
	case "server-port":
		err = c.setServerPort(value)
	case "view-distance":
		c.ViewDistance, err = parseInt32(value)
	case "tick-distance":
		c.TickDistance, err = parseInt32(value)
	case "mob-spawning":
		c.MobSpawning, err = strconv.ParseBool(value)
	case "achievements":
		c.Achievements, err = strconv.ParseBool(value)
	case "default-player-permission-level":
		err = c.setDefaultPermission(value)
	case "allow-cheats":
		c.AllowCheats, err = strconv.ParseBool(value)
	case "level-name":
		c.LevelName = value
	case "level-seed":
		c.Seed = nil
		if seed, ok := SeedFromText(value); ok {
			c.Seed = &seed
		}
	case "level-type":
		c.WorldType = value
	case "level-type-options":
		c.WorldTypeOptions = value
	}
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

// setDefaultPermission applies BDS's default-player-permission-level. A level that does not
// exist is refused, where BDS silently takes member.
func (c *Config) setDefaultPermission(value string) error {
	lv, ok := ops.ParseLevel(value)
	if !ok || lv == ops.Custom {
		return fmt.Errorf("%q is not visitor, member or operator", value)
	}
	c.DefaultPermission = &lv
	return nil
}

// serverPort is the port in the RakNet listen address, for the settings file BDS's
// server-port; DefaultConfig's 19132 when the address has none.
func (c *Config) serverPort() int {
	_, p, err := net.SplitHostPort(c.RakNet.Address)
	if err != nil {
		return defaultServerPort
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		return defaultServerPort
	}
	return n
}

// defaultServerPort is BDS's server-port default, the UDP port Bedrock clients join on.
const defaultServerPort = 19132

// setServerPort applies BDS's server-port: the RakNet listen port and the NetherNet
// signaling port, keeping each address's host.
func (c *Config) setServerPort(value string) error {
	n, err := strconv.Atoi(value)
	if err != nil {
		return err
	}
	if n < 1 || n > 65535 {
		return fmt.Errorf("port %d is not between 1 and 65535", n)
	}
	c.RakNet.Address = withPort(c.RakNet.Address, value)
	c.NetherNet.Address = withPort(c.NetherNet.Address, value)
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
