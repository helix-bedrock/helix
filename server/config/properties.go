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
	"log/slog"
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/helix-bedrock/helix/server/ops"
)

// The limits of the distances around a player, in chunks, as BDS has them: a value outside is moved
// to the nearest one inside.
const (
	// MinViewDistance is the smallest KeyViewDistance.
	MinViewDistance int32 = 5
	// MinTickDistance is the smallest KeyTickDistance.
	MinTickDistance int32 = 4
	// MaxTickDistance is the largest KeyTickDistance.
	MaxTickDistance int32 = 12
)

// Properties are the settings the file can change, each a pointer to where the server keeps it.
// Every field is required.
type Properties struct {
	// Name is server-name, LevelName level-name.
	Name, LevelName *string
	// MaxPlayers is max-players.
	MaxPlayers *int
	// OnlineMode is online-mode, MobSpawning mob-spawning, Achievements achievements and
	// AllowCheats allow-cheats, Allowlist allow-list.
	OnlineMode, Allowlist, MobSpawning, Achievements, AllowCheats *bool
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
	// LevelSaveInterval is level-save-interval, SaveAllTimeout save-all-timeout, SprintTimeout
	// sprint-timeout and PluginStopWait plugin-stop-wait.
	LevelSaveInterval, SaveAllTimeout, SprintTimeout, PluginStopWait *time.Duration
	// ConnectTimeout is connect-timeout, SignInTimeout sign-in-timeout.
	ConnectTimeout, SignInTimeout *time.Duration
	// SubChunkRate is sub-chunk-requests-per-second.
	SubChunkRate *int
	// DisableCustomSkins is disable-custom-skins.
	DisableCustomSkins *bool
	// OverwriteOperatorBlocks is overwrite-operator-blocks.
	OverwriteOperatorBlocks *bool
	// VPNFile is vpn-ranges-file, VPNAllowlisted vpn-allowlisted.
	VPNFile        *string
	VPNAllowlisted *bool
	// VPNURLs is vpn-list-urls, VPNRefresh vpn-list-refresh and VPNDownloadMB vpn-list-max-mb.
	VPNURLs       *[]string
	VPNRefresh    *time.Duration
	VPNDownloadMB *int
	// BanMessage is ban-message, AddressBanMessage ip-ban-message and VPNMessage vpn-message.
	BanMessage, AddressBanMessage, VPNMessage *string
	// SkinKilobytes is skin-max-kilobytes, SkinRate skin-change-kilobytes-per-second and
	// SkinInterval skin-change-interval.
	SkinKilobytes, SkinRate *int
	SkinInterval            *time.Duration
	// OverrunLogInterval is log-overrun-interval, PacketLimitLogInterval log-packet-limit-interval.
	OverrunLogInterval, PacketLimitLogInterval *time.Duration
	// PlaybackLength, PlaybackDistance and PlaybackMemoryMB are playback-length, playback-copy-distance and
	// playback-memory; PlaybackSide and PlaybackSavedMB are playback-area and playback-save-size.
	PlaybackLength, PlaybackDistance *time.Duration
	PlaybackMemoryMB                 *int
	PlaybackSide, PlaybackSavedMB    *int
	// CommandBurst and CommandEvery are command-burst and command-interval.
	CommandBurst *int
	CommandEvery *time.Duration
	// Log is told of values the settings take otherwise than written, such as a number too
	// large brought into range. Nil is slog.Default().
	Log *slog.Logger
}

// log is where the settings warn.
func (p Properties) log() *slog.Logger {
	if p.Log == nil {
		return slog.Default()
	}
	return p.Log
}

// utf8BOM is the byte order mark an editor may write at the start of a UTF-8 file.
const utf8BOM = "\xef\xbb\xbf"

// Load reads the server settings file at path (server.properties) into the settings. A missing
// file is written with the values they have first, as BDS ships its own. Keys the file leaves
// out keep their values.
func (p Properties) Load(path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the operator's own setting
	if errors.Is(err, os.ErrNotExist) {
		data = p.file()
		if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // a settings file others may read
			return fmt.Errorf("helix: write %s: %w", path, err)
		}
	} else if err != nil {
		return fmt.Errorf("helix: read %s: %w", path, err)
	}
	// A file saved as UTF-8 with a byte order mark is read as the text it holds.
	data = bytes.TrimPrefix(data, []byte(utf8BOM))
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
		if err := p.Set(Key(strings.TrimSpace(key)), strings.TrimSpace(value)); err != nil {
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
func (p Properties) Set(key Key, value string) error {
	for _, s := range settings {
		if s.key != key {
			continue
		}
		if err := s.set(p, value); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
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
